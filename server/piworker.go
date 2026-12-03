package server

// sapper-v2 的「军团」模型：没有固定角色。
//
// 旧结构（已删）：planner 负责想、worker 负责干——角色写死，人少了就堵、人多了就抢。
// 新结构：每个 peer 都是同一种「人」，自己看板子决定这一步是提案还是干活：
//
//	同侪（pi#1、pi#2…）
//	   ├─ 板子上有可就绪意图 → claim 一条，执行，写事实
//	   ├─ 没有就绪意图     → 试着提一批新方向（同侪间用 TryLock，一次只一个人提）
//	   └─ 既没活也提不出   → 自己退场（不留空转的进程）
//	招募者（piLegion，只扩员不干活）
//	   ├─ 就绪意图 > 在场同侪 → 按缺口腔数补人（LANCE_ENGINE_WORKERS 定上限，默认 3）
//	   └─ 全场无人且连续 3 轮无产出 → 收工
//
// 「语言」也按 sapper-v2 的来：同侪之间不直接对话，共享事实图就是共享语言——
// 提案、事实、拒绝理由全部落在同一张图上，后来者读图即读前人的话。

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kur1sulab/lance/db"
	"github.com/Kur1sulab/lance/sapper"
)

var (
	// piStateMu 串行化同一张图的「读-改-写」；pi 子进程本身不持锁，可以并行。
	piStateMu sync.Map // taskID -> *sync.Mutex
	// piProposalMu 保证同一时刻只有一个同侪在提案（否则三个人同时提案，闸门会互相去重掉）。
	piProposalMu sync.Map // taskID -> *sync.Mutex
)

func piLock(m *sync.Map, taskID string) func() {
	v, _ := m.LoadOrStore(taskID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func piTryLock(m *sync.Map, taskID string) (func(), bool) {
	v, _ := m.LoadOrStore(taskID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	if !mu.TryLock() {
		return func() {}, false
	}
	return mu.Unlock, true
}

// piWorkerCap 是同时在场的同侪上限。0/auto/缺省 = 3；负数 = 按板子深度全开（封顶 64）。
func piWorkerCap() int {
	v := strings.TrimSpace(os.Getenv("LANCE_ENGINE_WORKERS"))
	if v == "" || strings.EqualFold(v, "auto") {
		return 3
	}
	if n, err := strconv.Atoi(v); err == nil {
		if n < 0 {
			return 64
		}
		if n == 0 {
			return 3
		}
		return n
	}
	return 3
}

// piLegion 是招募者：只负责「该有几个同侪」，不提案、不执行。
func (e *Engine) piLegion(ctx context.Context, t *Task) {
	logPi(t.ID, "军团接管：无固定角色，同侪自组织（提案与执行由同一个人按板子决定）")
	e.emitActivity(t, db.Activity{Worker: "legion", Kind: "round",
		Summary: "SAPPER 军团接管：同侪自组织（看板→提案/执行→落图），角色不写死"})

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
			e.piPeer(ctx, t, fmt.Sprintf("pi#%d", id))
		}()
	}
	activeNow := func() int { mu.Lock(); defer mu.Unlock(); return active }

	dry := 0
	failStreak := 0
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
		// 扩员：板子上有活就补人；没活但一个人都没有时，也要留一个人去看看能不能提案。
		if (ready > activeNow() || (ready == 0 && activeNow() == 0)) && activeNow() < capN {
			spawn()
			dry = 0
		}
		// 失败退避：模型侧 429/网络错时，同侪会秒退。不退避的话招募者会以 3 秒一轮
		// 无限造人（实测 45 个 pi#N 全在 429 上打转）。
		if fails := int(e.piFailCount(t.ID)); fails > failStreak {
			failStreak = fails
			if failStreak >= 5 {
				logPi(t.ID, "连续 %d 次同侪失败（多为模型额度/网络），军团收工", failStreak)
				break
			}
			backoff := time.Duration(1<<uint(failStreak)) * 5 * time.Second
			if backoff > 2*time.Minute {
				backoff = 2 * time.Minute
			}
			logPi(t.ID, "同侪失败 %d 次，退避 %s 后再招人", failStreak, backoff)
			if sleepOrDone(ctx, backoff) {
				break
			}
			continue
		}

		// 收工判定：板子空 + 无人在场 + 连续 3 轮 —— 说明这批人也想不出新方向了。
		if ready == 0 && activeNow() == 0 {
			dry++
			if dry >= 3 {
				logPi(t.ID, "连续 3 轮无人有产出，军团收工")
				break
			}
		} else {
			dry = 0
		}
		if sleepOrDone(ctx, 3*time.Second) {
			break
		}
	}
	wg.Wait()
	logPi(t.ID, "军团退出（同侪已全部回收）")
}

// piReadyCount 只数「前置齐全」的意图，不写任何状态。
func (e *Engine) piReadyCount(t *Task) int {
	st, _, err := mergedState(t, t.ID)
	if err != nil {
		return 0
	}
	ensureScope(st, t)
	return len(st.Frontier(200).Ready)
}

// piPeer 是一个「人」：先看有没有活，有就干；没有就试着提案；两样都不成就退场。
func (e *Engine) piPeer(ctx context.Context, t *Task, name string) {
	for {
		if ctx.Err() != nil || e.IsPaused(t.ID) || e.IsDeleting(t.ID) {
			return
		}
		st, it, err := e.piClaim(t)
		if err != nil {
			logPi(t.ID, "%s claim 失败: %v", name, err)
			return
		}
		if it != nil {
			e.piRunIntent(ctx, t, st, it, name)
			continue
		}
		// 没有可执行的意图 → 换帽子：自己提案（同侪间互斥）
		admitted, perr := e.piPropose(ctx, t, name)
		if perr != nil {
			logPi(t.ID, "%s 提案失败: %v", name, perr)
		}
		if !admitted {
			return // 提不出新方向 → 这个人退场
		}
	}
}

// piPropose 是一次「提案」动作。TryLock 保证同一时刻只有一个同侪在提。
func (e *Engine) piPropose(ctx context.Context, t *Task, name string) (bool, error) {
	unlockP, ok := piTryLock(&piProposalMu, t.ID)
	if !ok {
		return false, nil // 别人正在提，我这次不抢
	}
	defer unlockP()

	unlock := piLock(&piStateMu, t.ID)
	st, _, err := mergedState(t, t.ID)
	if err != nil {
		unlock()
		return false, err
	}
	ensureScope(st, t)
	// 别人可能刚刚放行了意图，那就别重复提
	if len(st.Frontier(50).Ready) > 0 {
		unlock()
		return true, nil
	}
	unlock()

	return e.piPlan(ctx, t, st, name)
}

// piClaim 原子取一条意图并标 running。
func (e *Engine) piClaim(t *Task) (*sapper.State, *sapper.Intent, error) {
	unlock := piLock(&piStateMu, t.ID)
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

// piRunIntent 执行一条已 claim 的意图：跑引擎（不持锁）→ 加锁回写。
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
	intentNodeID, _ := strconv.ParseInt(strings.TrimPrefix(it.ID, "i"), 10, 64)
	if intentNodeID > 0 {
		_, _ = t.Store.ClaimIntent(intentNodeID, worker)
	}
	e.emitActivity(t, db.Activity{Worker: worker, Kind: "tool", Tool: "exec",
		Summary: fmt.Sprintf("执行 %s · %s", it.ID, trunc(it.Desc, 80)),
		NodeID:  nodeIDPtr(intentNodeID)})

	start := time.Now()
	out, err := e.runPi(ctx, t, prompt)

	if err != nil {
		piFailBump(t.ID)
	}
	unlock := piLock(&piStateMu, t.ID)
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
	if intentNodeID > 0 {
		final := "done"
		if d.Abandoned {
			final = "exhausted"
		}
		_ = t.Store.SetIntentState(intentNodeID, final)
	}
	e.emitActivity(t, db.Activity{Worker: worker, Kind: "result", Tool: "exec",
		Summary: fmt.Sprintf("%s %s · 新事实 %d · %s（%s）", it.ID, d.Outcome, d.NovelFacts,
			trunc(str(res["detail"]), 80), time.Since(start).Round(time.Second)),
		NodeID: nodeIDPtr(intentNodeID)})
	if d.Abandoned {
		e.emitActivity(t, db.Activity{Worker: worker, Kind: "round", IsError: true,
			Summary: fmt.Sprintf("三振出局 %s，族 %s 本轮禁用", it.ID, it.Family)})
	}
	e.touch(t.ID)
}

// piPlan 由「当前这个同侪」发起一次提案：pi 提一批 → 逐条过闸门 → 落盘。
func (e *Engine) piPlan(ctx context.Context, t *Task, st *sapper.State, worker string) (bool, error) {
	prompt := fmt.Sprintf("%s\n\n目标：%s\n授权范围：%s\n\n已确认事实（pre 只能引用这些 id）：\n%s\n\n现在提 1-3 条下一步方向。",
		pentestPlanSystem, firstNonEmpty(t.Goal, t.Description), scopeLine(st), piFactsDigest(st))
	e.emitActivity(t, db.Activity{Worker: worker, Kind: "tool", Tool: "plan",
		Summary: "提案：看板后决定新方向"})

	out, err := e.runPi(ctx, t, prompt)
	if err != nil {
		return false, err
	}
	plan, err := extractJSONObject(out)
	if err != nil {
		return false, fmt.Errorf("提案输出不是 JSON: %w", err)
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
			Origin:     worker,
		}
		// 每次放行都在锁内重读最新状态：pi 提案要跑几十秒，st 可能已经过期，
		// 直接写回会把别的同侪刚记的账覆盖掉。
		unlock := piLock(&piStateMu, t.ID)
		var v sapper.Verdict
		if fresh, _, ferr := mergedState(t, t.ID); ferr == nil && fresh != nil {
			ensureScope(fresh, t)
			v, _ = fresh.Admit(p)
			_ = e.saveSapper(t, fresh)
		}
		unlock()
		if v.Allow {
			admitted++
			// 在平台图里也落一个 intent 节点：任务详情的「会话」就是按 intent 节点列的，
			// 只在 sidecar 里放行的话，界面上什么都看不到。
			nodeID, aerr := t.Store.AddNode(db.KindIntent, map[string]any{
				"summary": p.Desc, "family": p.Family, "hypothesis": p.Hypothesis,
				"expected": p.Expected, "abandon_if": p.AbandonIf,
			}, int(p.Gain), "open", worker, nil)
			label := v.IntentID
			if aerr == nil && nodeID > 0 {
				// 前置事实 → 意图：平台图靠这条边表达「由谁派生」
				for _, pre := range p.Pre {
					if nid, perr := strconv.ParseInt(strings.TrimPrefix(pre, "f"), 10, 64); perr == nil && nid > 0 {
						_ = t.Store.Link(nid, db.RelDerivedFrom, nodeID)
					}
				}
				// 同一个人两个号：UI 用 i<nodeID>，控制面随之改号
				unlockR := piLock(&piStateMu, t.ID)
				if fresh, _, ferr := mergedState(t, t.ID); ferr == nil && fresh != nil {
					fresh.RenameIntent(v.IntentID, fmt.Sprintf("i%d", nodeID))
					_ = e.saveSapper(t, fresh)
				}
				unlockR()
				label = fmt.Sprintf("i%d", nodeID)
			}
			e.emitActivity(t, db.Activity{Worker: worker, Kind: "tool", Tool: "admit",
				Summary: fmt.Sprintf("放行 %s · %s", label, trunc(p.Desc, 80)),
				NodeID:  &nodeID})
		} else {
			e.emitActivity(t, db.Activity{Worker: worker, Kind: "tool", Tool: "deny", IsError: true,
				Summary: fmt.Sprintf("拒绝[%s] %s", v.Code, trunc(v.Reason, 90))})
		}
	}
	return admitted > 0, nil
}

var piFailMu sync.Map // taskID -> *int64 连续失败计数

func piFailBump(taskID string) {
	v, _ := piFailMu.LoadOrStore(taskID, new(int64))
	atomic.AddInt64(v.(*int64), 1)
}

func (e *Engine) piFailCount(taskID string) int64 {
	v, ok := piFailMu.Load(taskID)
	if !ok {
		return 0
	}
	return atomic.LoadInt64(v.(*int64))
}

// nodeIDPtr 把 0 值转成 nil，避免 activity 挂到不存在的节点上。
func nodeIDPtr(id int64) *int64 {
	if id <= 0 {
		return nil
	}
	return &id
}

func sleepOrDone(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return true
	case <-time.After(d):
		return false
	}
}
