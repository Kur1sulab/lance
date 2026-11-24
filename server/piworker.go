package server

// sapper 的「造娃」：按需要生成 worker，而不是固定人数。
//
//	调度者（piSupervise，一任务一个）
//	   ├─ 看前沿：ready 有几条 → 缺几个就 spawn 几个（上限 LANCE_ENGINE_WORKERS，默认 3）
//	   ├─ 前沿空且没有 worker 在跑 → 自己当一次规划者（pi 提案 → 闸门 → 落盘）
//	   └─ 连续 3 轮既没活干也提不出方向 → 收工（不空转烧 token）
//	worker（piWorker，按需生成、没活就自己退）
//	   ├─ claim 一条意图（加锁：读状态→标 running→落盘）
//	   ├─ 跑 pi（不持锁，多个 worker 并行）
//	   └─ 加锁回写：事实落图 + 记账（novel/三振）+ 主张四关
//
// 「调用引擎」这件事在这里体现：worker 执行时走的是平台自己的引擎路径
// （LANCE_ENGINE=pi 走 pi 子进程；改成 native 就是进程内 agent.Worker），
// sapper 只管派活与记账，不关心谁在干。

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kur1sulab/lance/db"
	"github.com/Kur1sulab/lance/sapper"
)

// piStateMu 串行化同一张图的「读-改-写」。pi 子进程本身不持锁，可以并行。
var piStateMu sync.Map // taskID -> *sync.Mutex

func piLock(taskID string) func() {
	v, _ := piStateMu.LoadOrStore(taskID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// piWorkerCap 是同时在跑的 worker 上限。0/缺省 = 3；负数 = 不设上限（按前沿长度全开）。
func piWorkerCap() int {
	v := strings.TrimSpace(os.Getenv("LANCE_ENGINE_WORKERS"))
	if v == "" || strings.EqualFold(v, "auto") {
		return 3
	}
	if n, err := strconv.Atoi(v); err == nil {
		if n < 0 {
			return 64 // 「不指定」也不能真的无限，给个物理上限
		}
		if n == 0 {
			return 3
		}
		return n
	}
	return 3
}

// piSupervise 是任务的调度者（Engine.Run 在 pi 模式下起的唯一协程）。
func (e *Engine) piSupervise(ctx context.Context, t *Task) {
	logPi(t.ID, "引擎接管（native planner/worker 已停用，worker 按需生成）")
	e.emitActivity(t, db.Activity{Worker: "pi", Kind: "round",
		Summary: "SAPPER 调度接管：提案→闸门→按需生成 worker→事实落图"})

	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		active int
		nextID int
	)
	spawn := func() {
		mu.Lock()
		nextID++
		id := nextID
		active++
		mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { mu.Lock(); active--; mu.Unlock() }()
			e.piWorker(ctx, t, fmt.Sprintf("pi#%d", id))
		}()
	}
	activeCount := func() int { mu.Lock(); defer mu.Unlock(); return active }

	idle := 0
	for {
		if ctx.Err() != nil || e.IsDeleting(t.ID) {
			break
		}
		if e.IsPaused(t.ID) {
			if sleepOrDone(ctx, 3*time.Second) {
				break
			}
			continue
		}

		ready := e.piReadyCount(t)
		capN := piWorkerCap()
		// 按需生成：缺几个补几个（不指定人数，跟随前沿）。
		for ready-activeCount() > 0 && activeCount() < capN {
			spawn()
		}

		if ready == 0 && activeCount() == 0 {
			acted, err := e.piPlanOnce(ctx, t)
			if err != nil {
				logPi(t.ID, "规划失败: %v", err)
			}
			if acted {
				idle = 0
			} else {
				idle++
				if idle >= 3 {
					logPi(t.ID, "连续 3 轮无前沿且提不出新方向，调度收工")
					break
				}
			}
		} else {
			idle = 0
		}
		if sleepOrDone(ctx, 4*time.Second) {
			break
		}
	}
	wg.Wait()
	logPi(t.ID, "调度退出（worker 已全部回收）")
}

// piReadyCount 只数「前置齐全」的意图，不触发任何写操作。
func (e *Engine) piReadyCount(t *Task) int {
	st, _, err := mergedState(t, t.ID)
	if err != nil {
		return 0
	}
	ensureScope(st, t)
	return len(st.Frontier(200).Ready)
}

// piPlanOnce 让 pi 提一批方向并过闸门。返回是否放行了至少一条。
func (e *Engine) piPlanOnce(ctx context.Context, t *Task) (bool, error) {
	unlock := piLock(t.ID)
	defer unlock()
	st, _, err := mergedState(t, t.ID)
	if err != nil {
		return false, err
	}
	ensureScope(st, t)
	return e.piPlan(ctx, t, st)
}

// piWorker 是一个「人」：有活就干，没活就退（自动减员）。
func (e *Engine) piWorker(ctx context.Context, t *Task, name string) {
	for {
		if ctx.Err() != nil || e.IsPaused(t.ID) || e.IsDeleting(t.ID) {
			return
		}
		st, it, err := e.piClaim(t)
		if err != nil {
			logPi(t.ID, "%s claim 失败: %v", name, err)
			return
		}
		if it == nil {
			return // 没有可执行意图 → 这个 worker 退休
		}
		e.piRunIntent(ctx, t, st, it, name)
	}
}

// piClaim 原子取一条意图并标 running（加锁段内完成，别两个 worker 抢同一条）。
func (e *Engine) piClaim(t *Task) (*sapper.State, *sapper.Intent, error) {
	unlock := piLock(t.ID)
	defer unlock()
	st, _, err := mergedState(t, t.ID)
	if err != nil {
		return nil, nil, err
	}
	ensureScope(st, t)
	rep := st.Frontier(50)
	if len(rep.Ready) == 0 {
		return st, nil, nil
	}
	it := rep.Ready[0]
	it.State = sapper.StateRunning
	if err := e.saveSapper(t, st); err != nil {
		return st, nil, err
	}
	return st, it, nil
}

// piRunIntent 执行一条已 claim 的意图：跑 pi（不持锁）→ 加锁回写。
func (e *Engine) piRunIntent(ctx context.Context, t *Task, snapshot *sapper.State, it *sapper.Intent, worker string) {
	var pre []string
	for _, fid := range it.Pre {
		if f := snapshot.FactByID(fid); f != nil {
			pre = append(pre, fmt.Sprintf("- %s [%s] %s\n  证据: %s", f.ID, f.Kind, f.Title, firstNonEmpty(f.Evidence, "—")))
		}
	}
	prompt := fmt.Sprintf("%s\n\n目标：%s\n授权范围：%s\n本次意图 [%s] family=%s：%s\n假设：%s\n期望观察：%s\n放弃条件：%s\n\n依赖事实：\n%s",
		pentestAgentSystem, firstNonEmpty(t.Goal, t.Description), scopeLine(snapshot), it.ID, it.Family, it.Desc,
		firstNonEmpty(it.Hypothesis, "—"), firstNonEmpty(it.Expected, "—"), firstNonEmpty(it.AbandonIf, "—"),
		firstNonEmpty(strings.Join(pre, "\n"), "（无）"))
	e.emitActivity(t, db.Activity{Worker: worker, Kind: "tool", Tool: "exec",
		Summary: fmt.Sprintf("执行 %s · %s", it.ID, trunc(it.Desc, 80))})

	start := time.Now()
	out, err := e.runPi(ctx, t, prompt)

	// ---- 回写：加锁，重新读一遍状态（别覆盖别的 worker 的账）----
	unlock := piLock(t.ID)
	st, _, lerr := mergedState(t, t.ID)
	if lerr != nil || st == nil {
		unlock()
		logPi(t.ID, "%s 回写读状态失败: %v", worker, lerr)
		return
	}
	ensureScope(st, t)

	if err != nil {
		d := st.Observe(it.ID, sapper.Observation{Outcome: sapper.OutcomeFailure, Detail: err.Error()})
		_ = e.saveSapper(t, st)
		unlock()
		e.emitActivity(t, db.Activity{Worker: worker, Kind: "result", Tool: "exec", IsError: true,
			Summary: fmt.Sprintf("%s 失败：%s（振 %d）", it.ID, trunc(err.Error(), 70), d.Strikes)})
		return
	}
	res, perr := extractJSONObject(out)
	if perr != nil {
		d := st.Observe(it.ID, sapper.Observation{Outcome: sapper.OutcomeFailure, Detail: "输出不是 JSON"})
		_ = e.saveSapper(t, st)
		unlock()
		e.emitActivity(t, db.Activity{Worker: worker, Kind: "result", Tool: "exec", IsError: true,
			Summary: fmt.Sprintf("%s 输出无法解析（振 %d）", it.ID, d.Strikes)})
		return
	}

	facts := mapList(res["facts"])
	obs := sapper.Observation{Outcome: str(res["outcome"]), Detail: trunc(str(res["detail"]), 300)}
	for _, f := range facts {
		summary := str(f["summary"])
		if strings.TrimSpace(summary) == "" {
			continue
		}
		obs.Facts = append(obs.Facts, sapper.Fact{
			Kind: firstNonEmpty(str(f["kind"]), sapper.KindNote), Title: summary,
			Evidence: str(f["evidence"]), By: worker,
			Data: map[string]string{"key": "pi:" + trunc(summary, 40)},
		})
	}
	if claim, ok := res["claim"].(map[string]any); ok && len(claim) > 0 {
		vr := st.Verify(sapper.Claim{
			IntentID: it.ID, Kind: firstNonEmpty(str(claim["kind"]), "web"), Target: str(claim["target"]),
			Artifact: str(claim["artifact"]), Reproduce: str(claim["reproduce"]),
			Verifier: "pi-verifier", Producer: worker,
		})
		if !vr.Pass {
			obs.Outcome = sapper.OutcomeFalseClaim
		}
		e.emitActivity(t, db.Activity{Worker: worker, Kind: "tool", Tool: "verify", IsError: !vr.Pass,
			Summary: fmt.Sprintf("验证%s：%s", map[bool]string{true: "通过", false: "未过"}[vr.Pass], vr.Reason)})
	}
	d := st.Observe(it.ID, obs)
	_ = e.saveSapper(t, st)
	unlock()

	// 事实写进探索图（DB 自带并发安全，放锁外面，不挡别的 worker 记账）
	intentNode, _ := strconv.ParseInt(strings.TrimPrefix(it.ID, "i"), 10, 64)
	for _, f := range facts {
		summary := str(f["summary"])
		if strings.TrimSpace(summary) == "" {
			continue
		}
		payload := map[string]any{"summary": summary, "detail": str(f["detail"]),
			"evidence": str(f["evidence"]), "confidence": "observed"}
		nodeID, aerr := t.Store.AddNode(db.KindFact, payload, 5, "confirmed", worker, nil)
		if aerr != nil {
			logPi(t.ID, "%s 写事实节点失败: %v", worker, aerr)
			continue
		}
		if intentNode > 0 {
			_ = t.Store.Link(intentNode, db.RelYields, nodeID)
		}
	}
	e.emitActivity(t, db.Activity{Worker: worker, Kind: "result", Tool: "exec",
		Summary: fmt.Sprintf("%s %s · 新事实 %d · %s（%s）", it.ID, d.Outcome, d.NovelFacts,
			trunc(str(res["detail"]), 80), time.Since(start).Round(time.Second))})
	if d.Abandoned {
		e.emitActivity(t, db.Activity{Worker: worker, Kind: "round", IsError: true,
			Summary: fmt.Sprintf("三振出局 %s，族 %s 本轮禁用", it.ID, it.Family)})
	}
	e.touch(t.ID)
}

func sleepOrDone(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return true
	case <-time.After(d):
		return false
	}
}

// piPlan 让 pi 依据「已确认事实 + 授权范围」提一批方向，逐条过闸门。
// 只有调度者在「前沿空且没有 worker 在跑」时调用它，所以不会和 worker 抢锁。
func (e *Engine) piPlan(ctx context.Context, t *Task, st *sapper.State) (bool, error) {
	prompt := fmt.Sprintf("%s\n\n目标：%s\n授权范围：%s\n\n已确认事实（pre 只能引用这些 id）：\n%s\n\n现在提 1-3 条下一步方向。",
		pentestPlanSystem, firstNonEmpty(t.Goal, t.Description), scopeLine(st), piFactsDigest(st))
	e.emitActivity(t, db.Activity{Worker: "pi", Kind: "tool", Tool: "plan", Summary: "规划：让 pi 提案"})

	out, err := e.runPi(ctx, t, prompt)
	if err != nil {
		return false, err
	}
	plan, err := extractJSONObject(out)
	if err != nil {
		return false, fmt.Errorf("pi 规划输出不是 JSON: %w", err)
	}
	admitted := 0
	for _, m := range mapList(plan["intents"]) {
		p := sapper.Proposal{
			Desc:       str(m["desc"]),
			Family:     str(m["family"]),
			Pre:        normPreIDs(m["pre"]),
			Hypothesis: str(m["hypothesis"]),
			Expected:   str(m["expected"]),
			AbandonIf:  str(m["abandon_if"]),
			Gain:       num(m["gain"]),
			Origin:     "pi",
		}
		v, _ := st.Admit(p)
		if v.Allow {
			admitted++
			e.emitActivity(t, db.Activity{Worker: "pi", Kind: "tool", Tool: "admit",
				Summary: fmt.Sprintf("放行 %s · %s", v.IntentID, trunc(p.Desc, 80))})
		} else {
			e.emitActivity(t, db.Activity{Worker: "pi", Kind: "tool", Tool: "deny", IsError: true,
				Summary: fmt.Sprintf("拒绝[%s] %s", v.Code, trunc(v.Reason, 90))})
		}
	}
	if err := e.saveSapper(t, st); err != nil {
		return admitted > 0, err
	}
	return admitted > 0, nil
}
