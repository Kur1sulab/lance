package server

// pi 内核引擎：把「谁来想、谁来干」整体换掉。
//
//	原生模式（默认）  planner(LLM) → intent → worker(LLM+工具) → fact
//	pi 模式           pi 提案 → sapper 闸门 → pi 执行（带自己的 read/bash/edit 工具）→ 事实落图
//
// 交付形态是「装进进程里」而不是外挂一个脚本：Engine.Run 在 pi 模式下不启
// plannerLoop / workerLoop，改起 piLoop；事实、意图、三振、重启全部走进程内的
// sapper 包与同一套 PG 图，UI 不需要知道执行器是谁。
//
// 开关：LANCE_ENGINE=pi（默认 native）。可选 LANCE_PI_MODEL / LANCE_PI_BIN / LANCE_PI_TIMEOUT。
import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Kur1sulab/lance/db"
	"github.com/Kur1sulab/lance/sapper"
)

// piEngineEnabled 读 LANCE_ENGINE。native / 空 = 原来的 planner+worker。
func piEngineEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("LANCE_ENGINE"))) {
	case "pi", "sapper-pi", "sapper+pi":
		return true
	}
	return false
}

func piBinary() string {
	if p := strings.TrimSpace(os.Getenv("LANCE_PI_BIN")); p != "" {
		return p
	}
	if p, err := exec.LookPath("pi"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "bin", "pi")
}

func piTimeout() time.Duration {
	if v := strings.TrimSpace(os.Getenv("LANCE_PI_TIMEOUT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return 5 * time.Minute
}

// ---------------------------------------------------------------- 提示词

const piPlanSystem = `你是渗透测试的规划者。你唯一的工作是【提案】，不是执行。
规则（违反任何一条都会被控制面拒绝）：
1. 只提「前置事实已经存在」的方向；facts 列表里没有的 id 不要写进 pre。
2. 攻击类方向（family=auth/web/inject/post/cred/pivot）必须给 hypothesis / expected / abandon_if。
3. 同一族连续三振会整族禁用，别把侦察方向标成 inject。
4. 只输出 JSON：{"intents":[{"desc":"...","family":"recon","pre":["f12"],"hypothesis":"...","expected":"...","abandon_if":"...","gain":5}]}
最多 3 条；没有新方向就 {"intents":[]}。`

const piExecSystem = `你是渗透测试的执行者。拿到一条【意图】和它依赖的【事实】，用你的工具真跑一遍。
规则：
1. 只做这一条意图，不自己扩展方向。
2. 事实必须来自工具真实输出；没跑通就如实报 failure，不许编。
3. 一条意图通常只产出一条事实（把多个观察汇总成一条）。
4. 只输出 JSON：
{"outcome":"success|failure|blocked","detail":"一句话结果",
 "facts":[{"kind":"host|service|vuln|cred|loot|finding","summary":"...","detail":"...","evidence":"命令+关键输出行"}],
 "claim":null}
claim 仅在确认拿到漏洞时给，四关证据要齐：{"kind":"sqli|rce|idor|upload|misconfig|auth","target":"...","artifact":"证据路径或 md5","reproduce":"可直接重放的命令或报文"}`

// ---------------------------------------------------------------- 主循环

// piLoop 是任务在 pi 模式下的唯一常驻协程。
func (e *Engine) piLoop(ctx context.Context, t *Task) {
	logPi(t.ID, "引擎接管（native planner/worker 已停用）")
	e.emitActivity(t, db.Activity{Worker: "pi", Kind: "round", Summary: "PI 引擎接管：提案→闸门→执行→事实落图"})

	idle := 0
	for {
		if ctx.Err() != nil {
			return
		}
		if e.IsDeleting(t.ID) {
			return
		}
		if e.IsPaused(t.ID) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			continue
		}
		acted, err := e.piStep(ctx, t)
		if err != nil {
			logPi(t.ID, "step 失败: %v", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		if acted {
			idle = 0
			continue
		}
		// 连续 3 次无事可做 = 这个任务在当前状态下没有下一步（没事实可派生、pi 也提不出），
		// 退出循环但不标任务完成——让用户/下一次唤醒决定。
		idle++
		if idle >= 3 {
			logPi(t.ID, "连续 3 次没有可执行意图，退出 pi 循环")
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

// piStep 走一步：有前沿就执行一条，没有就让 pi 提案。返回是否做了实事。
func (e *Engine) piStep(ctx context.Context, t *Task) (bool, error) {
	st, _, err := mergedState(t, t.ID)
	if err != nil {
		return false, err
	}
	ensureScope(st, t)
	rep := st.Frontier(5)
	if len(rep.Ready) == 0 {
		return e.piPlan(ctx, t, st)
	}
	return e.piExec(ctx, t, st, rep.Ready[0])
}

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
	raw, _ := plan["intents"].([]any)
	admitted := 0
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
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

func (e *Engine) piExec(ctx context.Context, t *Task, st *sapper.State, it *sapper.Intent) (bool, error) {
	it.State = sapper.StateRunning
	_ = e.saveSapper(t, st)

	var pre []string
	for _, fid := range it.Pre {
		if f := st.FactByID(fid); f != nil {
			pre = append(pre, fmt.Sprintf("- %s [%s] %s\n  证据: %s", f.ID, f.Kind, f.Title, firstNonEmpty(f.Evidence, "—")))
		}
	}
	prompt := fmt.Sprintf("%s\n\n目标：%s\n授权范围：%s\n本次意图 [%s] family=%s：%s\n假设：%s\n期望观察：%s\n放弃条件：%s\n\n依赖事实：\n%s",
		pentestAgentSystem, firstNonEmpty(t.Goal, t.Description), scopeLine(st), it.ID, it.Family, it.Desc,
		firstNonEmpty(it.Hypothesis, "—"), firstNonEmpty(it.Expected, "—"), firstNonEmpty(it.AbandonIf, "—"),
		firstNonEmpty(strings.Join(pre, "\n"), "（无）"))
	e.emitActivity(t, db.Activity{Worker: "pi", Kind: "tool", Tool: "exec",
		Summary: fmt.Sprintf("执行 %s · %s", it.ID, trunc(it.Desc, 80))})

	start := time.Now()
	out, err := e.runPi(ctx, t, prompt)
	if err != nil {
		d := st.Observe(it.ID, sapper.Observation{Outcome: sapper.OutcomeFailure, Detail: err.Error()})
		_ = e.saveSapper(t, st)
		e.emitActivity(t, db.Activity{Worker: "pi", Kind: "result", Tool: "exec", IsError: true,
			Summary: fmt.Sprintf("%s 失败：%s（振 %d）", it.ID, trunc(err.Error(), 80), d.Strikes)})
		return true, nil
	}
	res, perr := extractJSONObject(out)
	if perr != nil {
		d := st.Observe(it.ID, sapper.Observation{Outcome: sapper.OutcomeFailure, Detail: "输出不是 JSON"})
		_ = e.saveSapper(t, st)
		e.emitActivity(t, db.Activity{Worker: "pi", Kind: "result", Tool: "exec", IsError: true,
			Summary: fmt.Sprintf("%s 输出无法解析（振 %d）", it.ID, d.Strikes)})
		return true, nil
	}

	// 1) 事实先写进 ARTEX 探索图（UI 立刻可见），再记账。
	facts := mapList(res["facts"])
	intentNode, _ := strconv.ParseInt(strings.TrimPrefix(it.ID, "i"), 10, 64)
	for _, f := range facts {
		summary := str(f["summary"])
		if strings.TrimSpace(summary) == "" {
			continue
		}
		payload := map[string]any{"summary": summary, "detail": str(f["detail"]),
			"evidence": str(f["evidence"]), "confidence": "observed"}
		nodeID, err := t.Store.AddNode(db.KindFact, payload, 5, "confirmed", "pi", nil)
		if err != nil {
			logPi(t.ID, "写事实节点失败: %v", err)
			continue
		}
		if intentNode > 0 {
			_ = t.Store.Link(intentNode, db.RelYields, nodeID)
		}
	}
	// 2) 控制面记账（novel / 三振 / 停滞）
	obs := sapper.Observation{Outcome: str(res["outcome"]), Detail: trunc(str(res["detail"]), 300)}
	for _, f := range facts {
		obs.Facts = append(obs.Facts, sapper.Fact{
			Kind: firstNonEmpty(str(f["kind"]), sapper.KindNote), Title: str(f["summary"]),
			Evidence: str(f["evidence"]), By: "pi",
			Data: map[string]string{"key": "pi:" + trunc(str(f["summary"]), 40)},
		})
	}
	// 3) 主张走四关；不过关按误报记
	if claim, ok := res["claim"].(map[string]any); ok && len(claim) > 0 {
		vr := st.Verify(sapper.Claim{
			IntentID: it.ID, Kind: firstNonEmpty(str(claim["kind"]), "web"), Target: str(claim["target"]),
			Artifact: str(claim["artifact"]), Reproduce: str(claim["reproduce"]),
			Verifier: "pi-verifier", Producer: "pi",
		})
		if !vr.Pass {
			obs.Outcome = sapper.OutcomeFalseClaim
		}
		e.emitActivity(t, db.Activity{Worker: "pi", Kind: "tool", Tool: "verify", IsError: !vr.Pass,
			Summary: fmt.Sprintf("验证%s：%s", map[bool]string{true: "通过", false: "未过"}[vr.Pass], vr.Reason)})
	}
	d := st.Observe(it.ID, obs)
	if err := e.saveSapper(t, st); err != nil {
		return true, err
	}
	e.emitActivity(t, db.Activity{Worker: "pi", Kind: "result", Tool: "exec",
		Summary: fmt.Sprintf("%s %s · 新事实 %d · %s（%s）", it.ID, d.Outcome, d.NovelFacts,
			trunc(str(res["detail"]), 90), time.Since(start).Round(time.Second))})
	if d.Abandoned {
		e.emitActivity(t, db.Activity{Worker: "pi", Kind: "round", IsError: true,
			Summary: fmt.Sprintf("三振出局 %s，族 %s 本轮禁用", it.ID, it.Family)})
	}
	e.touch(t.ID)
	return true, nil
}

// ---------------------------------------------------------------- 工具

func (e *Engine) runPi(ctx context.Context, t *Task, prompt string) (string, error) {
	dir := filepath.Join(e.m.dir, "pi-runs", "task-"+t.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	runCtx, cancel := context.WithTimeout(ctx, piTimeout())
	defer cancel()
	args := []string{"-p", "--no-session"}
	// 专用渗透身份：覆盖 pi 默认的「AI coding assistant」系统提示。
	if sp := e.writePentestSystemPrompt(); sp != "" {
		args = append(args, "--system-prompt", sp)
	}
	if m := strings.TrimSpace(os.Getenv("LANCE_PI_MODEL")); m != "" {
		args = append(args, "--model", m)
	}
	args = append(args, prompt)
	cmd := exec.CommandContext(runCtx, piBinary(), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("pi 超时（%s）", piTimeout())
		}
		return "", fmt.Errorf("pi 退出: %v %s", err, trunc(stderr.String(), 200))
	}
	return string(out), nil
}

func (e *Engine) saveSapper(t *Task, st *sapper.State) error {
	store, err := sapper.Open("", t.ID)
	if err != nil {
		return err
	}
	return store.Save(st)
}

func logPi(taskID, format string, a ...any) {
	log.Printf("[pi-engine] task %s "+format, append([]any{taskID}, a...)...)
}

// piFactsDigest 给规划提示用的事实清单（只给 id + 标题，控制 token）。
func piFactsDigest(st *sapper.State) string {
	var b strings.Builder
	n := 0
	for _, f := range st.Facts {
		if n >= 40 {
			break
		}
		fmt.Fprintf(&b, "- %s [%s] %s\n", f.ID, f.Kind, trunc(f.Title, 90))
		n++
	}
	if b.Len() == 0 {
		return "（还没有任何事实）"
	}
	return b.String()
}

var jsonFenceRe = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")

// extractJSONObject 从 pi 的自由文本里挖出唯一那个 JSON 对象。
func extractJSONObject(text string) (map[string]any, error) {
	if m := jsonFenceRe.FindStringSubmatch(text); m != nil {
		var v map[string]any
		if err := json.Unmarshal([]byte(m[1]), &v); err == nil {
			return v, nil
		}
	}
	for start := 0; start < len(text); start++ {
		if text[start] != '{' {
			continue
		}
		depth := 0
		for i := start; i < len(text); i++ {
			switch text[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					var v map[string]any
					if err := json.Unmarshal([]byte(text[start:i+1]), &v); err == nil {
						return v, nil
					}
				}
			}
		}
	}
	return nil, fmt.Errorf("输出里没有可解析的 JSON")
}

// normPreIDs 把 pi 随手写的 f012 / 12 归一成投影里的 f12。
func normPreIDs(v any) []string {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		s := strings.TrimSpace(str(item))
		s = strings.TrimPrefix(strings.ToLower(s), "f")
		s = strings.TrimLeft(s, "0")
		if s == "" {
			continue
		}
		out = append(out, "f"+s)
	}
	return out
}

func mapList(v any) []map[string]any {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func str(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return f
		}
	}
	return 0
}
