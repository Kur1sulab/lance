// lance —— 安全验证的编排层。
//
// 它与 litmus2 的分工是硬边界：
//
//	litmus2  = 确定性执行器（模板匹配、三态覆盖、证据链、replay），可交给客户
//	lance = 决策器（下一步验证哪个），只产出 action JSON，从不直接接触目标
//
// 三个子命令可以单独用，也可以串成闭环：
//
//	lance next  -f findings.json            只出计划，不执行
//	lance exec  -a actions.json             只执行，不决策
//	lance loop  -f findings.json -litmus X  决策-执行-记账，跑到收工
//	lance prompt -f findings.json [-check]  打印出站 prompt，供人工核查
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Kur1sulab/lance/internal/action"
	"github.com/Kur1sulab/lance/orchestrator/internal/bench"
	"github.com/Kur1sulab/lance/orchestrator/internal/brain"
	"github.com/Kur1sulab/lance/orchestrator/internal/exec"
	"github.com/Kur1sulab/lance/orchestrator/internal/fact"
	"github.com/Kur1sulab/lance/orchestrator/internal/state"
	"github.com/Kur1sulab/lance/orchestrator/internal/web"
)

// version 是产品版本号，与 README 同步维护。
const version = "1.4.0"

func usage() {
	fmt.Printf(`脉序 Maixu v%s —— 验证编排层（决策与执行分离；CLI 技术命令 lance）

用法：
  lance next  -f findings.json [-brain rules|llm] [-budget 8] [-out actions.json]
  lance exec  -a actions.json -litmus <litmus 路径> -findings <findings.json> [-out 目录]
  lance facts [-state .lance] [-v]                     看事实账本（open/closed/blocked + 证据）
  lance facts -state .lance -close <ID> -level L1|L2|L3 -evidence <ID,ID> -text <结论> [-confirm]
  lance facts -state .lance -block <ID> -reason <原因> 明确放弃（缺账号/缺窗口）
  lance loop  -f findings.json -litmus <litmus 路径> [-brain rules|llm] [-rounds 4]
  lance prompt -f findings.json [-budget 8] [-check]   打印出站 prompt 供核查
  lance serve [-f findings.json] [-litmus <litmus 路径>] [-port 8877] [-open]
  lance bench -f findings.json [-budget 8] [-brain rules,llm] [-out .lance/bench]
        对比 rules 与 llm 的动作差异（kind 分布/签名交集/重合率/耗时），落 JSON 产物。
        llm 未配置时标记 unavailable 继续，不中断对比。

设计约束：
  · 决策层只输出 action JSON，参数走白名单，执行层不经 shell
  · 每条动作的理由（why）都落进 lance-ledger.jsonl，可回放审计
  · 出站 prompt 过中性化词表（LANCE_LLM_SANITIZE=0 可关），本地账本保留原词
  · 没配 LANCE_LLM_BASE/MODEL 时自动回落纯规则 brain，断网也能用
  · 结论必须过证据闸门：引用的事实得存在、证据要 sha256 可复核、等级不许高于证据
  · 动作空间 23 条（19 新增六类 + 4 兼容），未接执行器的跑到会明确报错，不假装成功
`, version)
}

type findingsFile struct {
	Findings []brain.Finding  `json:"findings"`
	Coverage []brain.Coverage `json:"coverage"`
}

func loadFindings(p string) (findingsFile, error) {
	var ff findingsFile
	b, err := os.ReadFile(p)
	if err != nil {
		return ff, err
	}
	if err := json.Unmarshal(b, &ff); err != nil {
		return ff, fmt.Errorf("%s 不是合法的 findings.json: %w", p, err)
	}
	return ff, nil
}

func pickBrain(name string) (brain.Brain, string) {
	if name == "llm" {
		if l, ok := brain.EnvLLM(); ok {
			return l, "llm"
		}
		return brain.Rules{}, "rules（未配置 LANCE_LLM_BASE/LANCE_LLM_MODEL，已回落）"
	}
	return brain.Rules{}, "rules"
}

func main() {
	if len(os.Args) < 2 {
		usage()
		return
	}
	ctx := context.Background()
	switch os.Args[1] {
	case "next":
		cmdNext(ctx, os.Args[2:])
	case "decide":
		cmdDecide(os.Args[2:])
	case "facts":
		cmdFacts(os.Args[2:])
	case "exec":
		cmdExec(ctx, os.Args[2:])
	case "loop":
		cmdLoop(ctx, os.Args[2:])
	case "prompt":
		cmdPrompt(ctx, os.Args[2:])
	case "serve":
		cmdServe(ctx, os.Args[2:])
	case "bench":
		cmdBench(ctx, os.Args[2:])
	case "version", "-version", "--version", "-v":
		fmt.Printf("脉序 Maixu v%s\n", version)
	default:
		usage()
	}
}

// cmdPrompt 打印决策层真正会发给外部模型的文本。
//
// 存在的理由很具体：带内容审查的推理通道被拦时，出问题的往往不是代码而是
// prompt 措辞，而 prompt 是运行时拼的，看不见就只能猜。把它做成一条可
// diff、可进 CI 的命令，改词表后跑 -check 就能确认出站内容干净。
func cmdPrompt(ctx context.Context, argv []string) {
	fs := flag.NewFlagSet("prompt", flag.ExitOnError)
	fFindings := fs.String("f", "", "findings.json 路径")
	fBudget := fs.Int("budget", 8, "本轮最多动作数")
	fCheck := fs.Bool("check", false, "只做词表自检，不打印全文")
	fs.Parse(argv)

	if *fFindings == "" {
		fmt.Fprintln(os.Stderr, "缺 -f findings.json")
		os.Exit(2)
	}
	ff, err := loadFindings(*fFindings)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	in := brain.Input{Findings: ff.Findings, Coverage: ff.Coverage, Budget: *fBudget}
	p := brain.RenderPrompt(in)
	if *fCheck {
		if hits := brain.SensitiveHits(p); len(hits) > 0 {
			fmt.Printf("出站 prompt 仍命中 %d 个敏感词：%s\n", len(hits), strings.Join(hits, "、"))
			os.Exit(1)
		}
		fmt.Printf("出站 prompt 自检通过（%d 字节，未命中词表）\n", len(p))
		return
	}
	fmt.Print(p)
}

func cmdNext(ctx context.Context, argv []string) {
	fs := flag.NewFlagSet("next", flag.ExitOnError)
	fFindings := fs.String("f", "", "findings.json 路径")
	fBrain := fs.String("brain", "rules", "决策器：rules / llm")
	fBudget := fs.Int("budget", 8, "本轮最多动作数")
	fOut := fs.String("out", "", "把动作写到文件（默认打印到 stdout）")
	fState := fs.String("state", ".lance", "状态目录")
	fs.Parse(argv)

	if *fFindings == "" {
		fmt.Fprintln(os.Stderr, "缺 -f findings.json")
		os.Exit(2)
	}
	ff, err := loadFindings(*fFindings)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	st, err := state.Open(*fState)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	hist, _ := st.History()

	br, label := pickBrain(*fBrain)
	acts, err := br.Decide(ctx, brain.Input{
		Findings: ff.Findings, Coverage: ff.Coverage,
		History: hist, Budget: *fBudget,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "决策失败: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("决策器：%s  发现 %d 条 / 覆盖 %d 项 / 历史 %d 条 → 本轮 %d 个动作\n\n",
		label, len(ff.Findings), len(ff.Coverage), len(hist), len(acts))
	for i, a := range acts {
		fmt.Printf("  %d) %-8s %-34s conf=%.2f\n     %s\n", i+1, a.Kind, argBrief(a), a.Conf, a.Why)
	}

	out := struct {
		Actions []action.Action `json:"actions"`
		Brain   string          `json:"brain"`
	}{acts, label}
	b, _ := json.MarshalIndent(out, "", "  ")
	if *fOut != "" {
		os.WriteFile(*fOut, b, 0o644)
		fmt.Printf("\n已写 %s\n", *fOut)
	}
}

// buildRegistry 装配执行器路由表。
//
// 三件套：litmus（跑真实工具的 5 个动作）、meta（收工/提问/重规划）、
// manual（只登记待人工复核）。动作表里其余条目目前没有执行器认领，
// Registry 会明确报「未接入」，不会假装成功 —— 启动时把这份账本打出来，
// 免得看到一条动作跑完以为是绿的。
func buildRegistry(litmus, findings, out, templates string, timeout time.Duration) *exec.Registry {
	rn := exec.Runner{
		LitmusPath: litmus, Findings: findings, OutDir: out,
		Timeout: timeout, Templates: templates,
	}
	reg, err := exec.NewRegistry(exec.Builtins(rn)...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "执行器注册失败: %v\n", err)
		os.Exit(1)
	}
	return reg
}

// reportCoverage 打印「已接 / 未接」账本。未接的动作不是错误，
// 是待办；但必须让人看见，不然下次还会以为它跑过了。
func reportCoverage(reg *exec.Registry) {
	have, total := reg.Coverage()
	fmt.Printf("执行器：%v  已接动作 %d/%d\n", reg.Names(), have, total)
	if un := reg.Uncovered(); len(un) > 0 {
		names := make([]string, 0, len(un))
		for _, k := range un {
			names = append(names, string(k))
		}
		fmt.Printf("未接入（跑到会明确报错，不会假装成功）：%s\n", strings.Join(names, " "))
	}
}

// isStop 收工判定。meta_stop 是正式名，stop 是兼容名，两个都算。
func isStop(a action.Action) bool {
	return a.Kind == action.KindStop || a.Kind == action.KindMetaStop
}

// argBrief 给命令行输出带一句「这个动作在打什么」。
// 老动作有专门的展示口径，新动作统一按必填参数拼，避免每加一个动作都改一次。
func argBrief(a action.Action) string {
	switch a.Kind {
	case action.KindReplay, action.KindVerifyReplay:
		return a.Args["id"]
	case action.KindRunTpl:
		return a.Args["target"] + " " + a.Args["tpl"]
	case action.KindRerun:
		ts := a.Args["targets"]
		if ts == "" {
			ts = "(取自 findings)"
		}
		if len(ts) > 24 {
			ts = ts[:24] + "…"
		}
		return ts + " @" + a.Args["intensity"]
	}
	s, ok := action.SpecOf(a.Kind)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(s.Required))
	for _, k := range s.Required {
		parts = append(parts, a.Args[k])
	}
	brief := strings.Join(parts, " ")
	if len(brief) > 48 {
		brief = brief[:48] + "…"
	}
	return brief
}

// ---------------------------------------------------------------- 事实账本

// archiveEvidence 把动作的原始输出变成一条可复核证据。
//
// 短输出（<4KB）内联进事实本身，长输出落盘到 <state>/evidence/ 再记摘要。
// 两种都算得出 sha256，所以「证据被改过」是可检测的，而不是靠信任。
// 没有任何输出的动作（meta 类）返回 ok=false —— 不给它编一条空证据。
func archiveEvidence(stateDir string, a action.Action, res exec.Result) (fact.Evidence, bool, error) {
	raw := strings.TrimSpace(res.Raw)
	if raw == "" {
		return fact.Evidence{}, false, nil
	}
	level := fact.LevelL1 // 单次工具输出的默认强度就是「证明了某件事存在」
	note := fmt.Sprintf("%s → %s", a.Kind, res.Verdict)
	if res.Detail != "" {
		note += "：" + clip(res.Detail, 120)
	}
	if len(raw) < 4096 {
		return fact.Evidence{
			Kind: "tool-output", Raw: raw, SHA256: fact.Sum([]byte(raw)),
			Level: level, CapturedAt: time.Now(), Note: note,
		}, true, nil
	}
	dir := filepath.Join(stateDir, "evidence")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fact.Evidence{}, false, err
	}
	name := fmt.Sprintf("%s-%s.txt",
		strings.NewReplacer(":", "-", "/", "-").Replace(res.Signature),
		time.Now().Format("20060102-150405.000"))
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		return fact.Evidence{}, false, err
	}
	sum, err := fact.SumFile(path)
	if err != nil {
		return fact.Evidence{}, false, err
	}
	return fact.Evidence{
		Kind: "tool-output", Ref: path, SHA256: sum,
		Level: level, CapturedAt: time.Now(), Note: note,
	}, true, nil
}

func clip(s string, n int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// recordFact 把一次执行登记成事实节点。未接入的动作记成 blocked，
// 因为「没跑」和「跑了没结果」是两件事，混在一起会让覆盖表说谎。
func recordFact(g *fact.Graph, stateDir string, round, idx int, a action.Action, res exec.Result) {
	ev, ok, err := archiveEvidence(stateDir, a, res)
	if err != nil {
		fmt.Printf("     └ 证据落盘失败（本条不计入事实图）: %v\n", err)
		return
	}
	id := fmt.Sprintf("R%d-%02d", round, idx)
	f := fact.Fact{
		ID: id, Target: a.Args["target"],
		Claim:  fmt.Sprintf("%s → %s", a.Kind, clip(res.Detail, 160)),
		Source: string(a.Kind) + ":" + res.Signature,
	}
	if ok {
		f.Evidence = []fact.Evidence{ev}
	}
	if res.Verdict == exec.VerdictError && strings.Contains(res.Detail, "尚未接入") {
		f.State = fact.StateBlocked
		f.ClosedBy = "blocked: 执行器未接入"
	} else {
		f.State = fact.StateOpen
	}
	if err := g.Add(f); err != nil {
		fmt.Printf("     └ 事实登记失败: %v\n", err)
	}
}

func factsPath(stateDir string) string { return filepath.Join(stateDir, "facts.json") }

// cmdFacts 是事实账本的命令行入口：看账本、过闸门闭合、明确放弃。
//
// 闭合走 Graph.Close，也就是**必须**过证据闸门 —— 命令行不提供绕过开关。
// 这条是刻意的：只要留一个 --force，现场就一定会用它。
func cmdFacts(argv []string) {
	fs := flag.NewFlagSet("facts", flag.ExitOnError)
	fState := fs.String("state", ".lance", "状态目录")
	fV := fs.Bool("v", false, "列出每个节点的证据明细")
	fClose := fs.String("close", "", "要闭合的事实 ID")
	fLevel := fs.String("level", "", "结论等级 L1/L2/L3（闭合时必填）")
	fEv := fs.String("evidence", "", "引用的事实 ID，逗号分隔")
	fText := fs.String("text", "", "结论文本")
	fConfirm := fs.Bool("confirm", false, "已有人工确认（L3 结论必需）")
	fBlock := fs.String("block", "", "标记为 blocked 的事实 ID")
	fReason := fs.String("reason", "", "blocked 的原因")
	fs.Parse(argv)

	g, err := fact.Load(factsPath(*fState))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if *fClose != "" || *fBlock != "" {
		switch {
		case *fBlock != "":
			if err := g.Block(*fBlock, *fReason); err != nil {
				fmt.Fprintf(os.Stderr, "拒绝: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("%s 已标记 blocked：%s\n", *fBlock, *fReason)
		default:
			ids := []string{}
			for _, x := range strings.Split(*fEv, ",") {
				if x = strings.TrimSpace(x); x != "" {
					ids = append(ids, x)
				}
			}
			c := fact.Conclusion{
				Intent: *fClose, Closed: true, Level: fact.Level(*fLevel),
				FactIDs: ids, Text: *fText, Confirmed: *fConfirm,
			}
			if err := g.Close(c); err != nil {
				fmt.Fprintf(os.Stderr, "证据闸门拒绝: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("%s 已闭合（%s）：%s\n", *fClose, *fLevel, *fText)
		}
		if err := g.Save(factsPath(*fState)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	open, closed, blocked := g.Stats()
	fmt.Printf("事实账本 %s\n  共 %d 条：open %d / closed %d / blocked %d\n",
		factsPath(*fState), g.Len(), open, closed, blocked)
	for _, f := range g.Snapshot() {
		fmt.Printf("  %-8s %-8s %-4s %s\n", f.ID, f.State, f.Level, clip(f.Claim, 90))
		if *fV {
			for _, e := range f.Evidence {
				where := e.Ref
				if where == "" {
					where = "(内联 " + fmt.Sprint(len(e.Raw)) + "B)"
				}
				fmt.Printf("           · %s %s %s\n", e.Level, e.Kind, where)
			}
			if f.ClosedBy != "" {
				fmt.Printf("           · 关闭依据：%s\n", clip(f.ClosedBy, 80))
			}
		}
	}
}

func cmdExec(ctx context.Context, argv []string) {
	fs := flag.NewFlagSet("exec", flag.ExitOnError)
	fAct := fs.String("a", "", "actions.json 路径")
	fLitmus := fs.String("litmus", "litmus", "litmus 可执行文件")
	fFindings := fs.String("findings", "", "findings.json（replay 需要）")
	fOut := fs.String("out", "", "run_tpl 产物目录")
	fTpl := fs.String("templates", "", "nuclei 模板目录（rerun 用，可选）")
	fState := fs.String("state", ".lance", "状态目录")
	fs.Parse(argv)

	if *fAct == "" {
		fmt.Fprintln(os.Stderr, "缺 -a actions.json")
		os.Exit(2)
	}
	raw, err := os.ReadFile(*fAct)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var wrap struct {
		Actions []action.Action `json:"actions"`
		Brain   string          `json:"brain"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := action.ValidateAll(wrap.Actions); err != nil {
		fmt.Fprintf(os.Stderr, "动作校验失败，整批拒绝: %v\n", err)
		os.Exit(1)
	}

	st, err := state.Open(*fState)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	round := st.Round()
	reg := buildRegistry(*fLitmus, *fFindings, *fOut, *fTpl, 45*time.Second)
	reportCoverage(reg)

	g, err := fact.Load(factsPath(*fState))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Printf("执行 %d 个动作（脑=%s，第 %d 轮）\n\n", len(wrap.Actions), wrap.Brain, round)
	bad := 0
	halt := "" // 非空表示这一批被元动作打断，值是给操作员看的原因
	for i, a := range wrap.Actions {
		fmt.Printf("  %d) %-8s %-34s ... ", i+1, a.Kind, argBrief(a))
		res := reg.Do(ctx, a)
		fmt.Printf("%s  (%.1fs)\n", res.Verdict, res.Duration.Seconds())
		if res.Verdict == exec.VerdictError {
			fmt.Printf("     └ %s\n", res.Detail)
		}
		if res.Verdict == exec.VerdictError {
			bad++
		}
		st.Append(state.Record{
			Round: round, Brain: wrap.Brain, Kind: string(a.Kind),
			Signature: res.Signature, Why: a.Why,
			Verdict: string(res.Verdict), Detail: res.Detail,
		})
		recordFact(g, *fState, round, i+1, a, res)
		// 元动作打断当前批次：收工 / 等人工 / 重新规划都不该继续往下跑。
		if res.Interrupts() {
			if res.Question != "" {
				halt = fmt.Sprintf("动作 %d（%s）要求暂停：%s", i+1, a.Kind, res.Question)
			} else {
				halt = fmt.Sprintf("动作 %d（%s）要求重新规划，本批剩余动作作废", i+1, a.Kind)
			}
			if res.Signal == exec.SignalDone {
				halt = "收工：" + a.Why
			}
			break
		}
	}
	if err := g.Save(factsPath(*fState)); err != nil {
		fmt.Fprintf(os.Stderr, "事实账本落盘失败: %v\n", err)
	} else {
		open, closed, blocked := g.Stats()
		fmt.Printf("\n事实账本：%s（open %d / closed %d / blocked %d）\n",
			factsPath(*fState), open, closed, blocked)
	}
	if halt != "" {
		fmt.Printf("本批提前结束：%s\n", halt)
	}
	fmt.Printf("账本：%s\n", st.Path)
	if bad > 0 {
		fmt.Printf("其中 %d 个动作执行失败\n", bad)
	}
}

func cmdLoop(ctx context.Context, argv []string) {
	fs := flag.NewFlagSet("loop", flag.ExitOnError)
	fFindings := fs.String("f", "", "findings.json 路径")
	fLitmus := fs.String("litmus", "litmus", "litmus 可执行文件")
	fBrain := fs.String("brain", "rules", "决策器：rules / llm")
	fRounds := fs.Int("rounds", 4, "最多几轮")
	fTpl := fs.String("templates", "", "nuclei 模板目录（rerun 用，可选）")
	fState := fs.String("state", ".lance", "状态目录")
	fs.Parse(argv)

	if *fFindings == "" {
		fmt.Fprintln(os.Stderr, "缺 -f findings.json")
		os.Exit(2)
	}
	abs, _ := filepath.Abs(*fFindings)
	st, _ := state.Open(*fState)
	br, label := pickBrain(*fBrain)

	for r := 1; r <= *fRounds; r++ {
		ff, err := loadFindings(abs)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		hist, _ := st.History()
		acts, err := br.Decide(ctx, brain.Input{
			Findings: ff.Findings, Coverage: ff.Coverage, History: hist, Budget: 6,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "第 %d 轮决策失败: %v\n", r, err)
			return
		}
		fmt.Printf("\n═══ 第 %d 轮（脑=%s）═══\n", r, label)
		halt := false  // 收工
		pause := false // 等人工答复
		reg := buildRegistry(*fLitmus, abs, filepath.Join(*fState, "runs"), *fTpl, 45*time.Second)
		for _, a := range acts {
			if isStop(a) {
				fmt.Printf("  收工：%s\n", a.Why)
				halt = true
				break
			}
			fmt.Printf("  %-8s %-34s ... ", a.Kind, argBrief(a))
			res := reg.Do(ctx, a)
			fmt.Printf("%s\n", res.Verdict)
			if res.Verdict == exec.VerdictError {
				fmt.Printf("     └ %s\n", res.Detail)
			}
			st.Append(state.Record{
				Round: r, Brain: label, Kind: string(a.Kind),
				Signature: res.Signature, Why: a.Why,
				Verdict: string(res.Verdict), Detail: res.Detail,
			})
			// 元动作要真的改变控制流，否则 Signal 只是个装饰字段。
			if res.Interrupts() {
				switch res.Signal {
				case exec.SignalAwaitHuman:
					fmt.Printf("     └ 暂停：等人工答复「%s」\n", res.Question)
					pause = true
				case exec.SignalDone:
					halt = true
				default:
					fmt.Println("     └ 需要重新规划，本轮剩余动作作废")
				}
				break
			}
		}
		if halt {
			return
		}
		if pause {
			fmt.Println("\n已暂停自动执行，等人工答复后再继续。")
			return
		}
	}
	fmt.Println("\n达到轮次上限，停止。")
}

func cmdServe(ctx context.Context, argv []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	fFindings := fs.String("f", "", "findings.json 路径")
	fLitmus := fs.String("litmus", "litmus", "litmus 可执行文件")
	fState := fs.String("state", ".lance", "状态目录")
	fPort := fs.Int("port", 8877, "监听端口（只绑 127.0.0.1）")
	fOpen := fs.Bool("open", true, "启动后自动打开浏览器")
	fs.Parse(argv)

	cfg := web.Config{Findings: *fFindings, Litmus: *fLitmus, StateDir: *fState}
	// 状态目录里存过 serve.json 就以它为准，命令行显式给了就覆盖
	if st, err := state.Open(*fState); err == nil {
		saved := filepath.Join(filepath.Dir(st.Path), "serve.json")
		if b, err := os.ReadFile(saved); err == nil {
			var prev web.Config
			if json.Unmarshal(b, &prev) == nil {
				if cfg.Findings == "" {
					cfg.Findings = prev.Findings
				}
				if cfg.Litmus == "litmus" && prev.Litmus != "" {
					cfg.Litmus = prev.Litmus
				}
			}
		}
	}
	if cfg.Findings != "" {
		abs, err := filepath.Abs(cfg.Findings)
		if err == nil {
			cfg.Findings = abs
		}
	}

	srv := web.New(cfg, version)
	addr := fmt.Sprintf("127.0.0.1:%d", *fPort)
	if err := srv.Run(ctx, addr, *fOpen); err != nil {
		fmt.Fprintf(os.Stderr, "服务启动失败: %v\n", err)
		os.Exit(1)
	}
}

// cmdBench 对同一份 findings 跑多个决策脑，落对比产物。
// 与 next/loop 的回落策略刻意不同：bench 不悄悄换脑，llm 未配置就明说
// unavailable —— 否则「对比报告」里两档其实是同一个脑，重合率 1.00 全是假象。
func cmdBench(ctx context.Context, argv []string) {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	fFindings := fs.String("f", "", "findings.json 路径")
	fBudget := fs.Int("budget", 8, "本轮动作预算（两档共用）")
	fBrain := fs.String("brain", "rules,llm", "参与对比的决策脑，逗号分隔")
	fOut := fs.String("out", filepath.Join(".lance", "bench"), "产物目录")
	fs.Parse(argv)

	if *fFindings == "" {
		fmt.Fprintln(os.Stderr, "缺 -f findings.json")
		os.Exit(2)
	}
	names, err := bench.ParseBrains(*fBrain)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	rep, err := bench.Run(ctx, bench.Options{
		Findings: *fFindings,
		Budget:   *fBudget,
		Brains:   names,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	path, err := bench.Write(*fOut, rep)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(bench.Summary(rep))
	fmt.Printf("产物：%s\n", path)
}

// cmdDecide 是「单一 Decision 契约」的入口：调用方把想宣称的结果写成 verdict.json，
// 由事实闸门判定能不能这么宣称，产出唯一的 decision.json。
// 拒绝时退出码 2，且账本保持原样（Finalize 两阶段：先全预检再落）。
func cmdDecide(argv []string) {
	fs := flag.NewFlagSet("decide", flag.ExitOnError)
	fState := fs.String("state", ".lance", "状态目录")
	fVerdict := fs.String("v", "", "verdict.json 路径（status/text/reason/assertions）")
	fStatus := fs.String("status", "", "直接给状态：done|partial|blocked|aborted")
	fText := fs.String("text", "", "结论正文")
	fReason := fs.String("reason", "", "非 done 时说明卡在哪")
	fOut := fs.String("out", "", "decision.json 输出路径（默认 <state>/decision.json）")
	fs.Parse(argv)

	g, err := fact.Load(factsPath(*fState))
	if err != nil {
		fmt.Fprintln(os.Stderr, "读账本失败:", err)
		os.Exit(1)
	}

	var v fact.Verdict
	if *fVerdict != "" {
		raw, err := os.ReadFile(*fVerdict)
		if err != nil {
			fmt.Fprintln(os.Stderr, "读 verdict 失败:", err)
			os.Exit(1)
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			fmt.Fprintln(os.Stderr, "verdict.json 解析失败:", err)
			os.Exit(2)
		}
	}
	if *fStatus != "" {
		v.Status = fact.Status(*fStatus)
	}
	if *fText != "" {
		v.Text = *fText
	}
	if *fReason != "" {
		v.Reason = *fReason
	}
	if v.Status == "" && v.Text == "" {
		fs.Usage()
		os.Exit(2)
	}

	d, err := g.Finalize(v)
	if err != nil {
		fmt.Fprintf(os.Stderr, "决策被拒: %v\n", err)
		if len(d.MissingChecks) > 0 {
			fmt.Fprintf(os.Stderr, "缺项: %v\n", d.MissingChecks)
		}
		fmt.Fprintln(os.Stderr, "账本未改动。")
		os.Exit(2)
	}

	// 闭合成功才需要落账本；没闭合任何东西时也不必写盘。
	if len(d.ClosedFacts) > 0 {
		if err := g.Save(factsPath(*fState)); err != nil {
			fmt.Fprintln(os.Stderr, "写账本失败:", err)
			os.Exit(1)
		}
	}

	outPath := *fOut
	if outPath == "" {
		outPath = filepath.Join(*fState, "decision.json")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil && filepath.Dir(outPath) != "." {
		fmt.Fprintln(os.Stderr, "建目录失败:", err)
		os.Exit(1)
	}
	body, _ := json.MarshalIndent(d, "", "  ")
	body = append(body, '\n')
	if err := os.WriteFile(outPath, body, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "写 decision.json 失败:", err)
		os.Exit(1)
	}

	fmt.Printf("决策：%s  证据已核：%v\n", d.Status, d.EvidenceVerified)
	if len(d.ClosedFacts) > 0 {
		fmt.Printf("本轮闭合：%v\n", d.ClosedFacts)
	}
	if len(d.MissingChecks) > 0 {
		fmt.Printf("缺项：%v\n", d.MissingChecks)
	}
	if d.CompletionReason != "" {
		fmt.Printf("理由：%s\n", d.CompletionReason)
	}
	fmt.Printf("已写入 %s\n", outPath)
}
