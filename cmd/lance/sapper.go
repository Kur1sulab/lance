// sapper 子命令：命令行侧的事实图控制面。
//
// 它与 HTTP 层（/api/sapper/*）读写同一批 JSON 图（默认 ./data/sapper/<scope>.json），
// 所以「CLI 建图 → UI 看板」与「UI 操作 → CLI 复盘」是同一份状态，没有第二套真相。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"strings"

	"github.com/Kur1sulab/lance/sapper"
)

func sapperUsage() {
	fmt.Print(`lance sapper —— 事实图控制面（sapper 造人逻辑 × ARTEX）

用法：
  lance sapper init      --scope <id> [--goal "..."] [--hosts a,b] [--root dir]
  lance sapper fact      --scope <id> --kind host --key <k> --title "..." --evidence <指针> [--verified]
  lance sapper intent    --scope <id> --desc "..." [--pre f001,f002] [--family web]
                         [--produces k1,k2] [--hypothesis .. --expected .. --abandon-if ..] [--gain 3]
  lance sapper status    --scope <id> [--json]
  lance sapper frontier  --scope <id> [--limit 20] [--json]
  lance sapper observe   --scope <id> --intent i001 --outcome failure|success|blocked|false_claim [--detail ...]
  lance sapper verify    --scope <id> --intent i001 --kind sqli --target <host>
                         --artifact <指针> --reproduce "<命令/报文>" --verifier <谁> [--fact f001]
  lance sapper metrics   --scope <id> [--json]
  lance sapper restart   --scope <id> [--reason "..."]
  lance sapper converge  --scope <id> [--classes sqli,rce,idor]
  lance sapper export    --scope <id> [--out report.md]
  lance sapper demo      --scope demo [--root dir]

模式（服务端读同一个开关）：LANCE_SAPPER_MODE=off|shadow|gate，默认 shadow。
`)
}

func cmdSapper(args []string) {
	if len(args) == 0 {
		sapperUsage()
		return
	}
	switch args[0] {
	case "init":
		sapperInit(args[1:])
	case "fact":
		sapperFact(args[1:])
	case "intent":
		sapperIntent(args[1:])
	case "status":
		sapperStatus(args[1:])
	case "frontier":
		sapperFrontier(args[1:])
	case "observe":
		sapperObserve(args[1:])
	case "verify":
		sapperVerify(args[1:])
	case "metrics":
		sapperMetrics(args[1:])
	case "restart":
		sapperRestart(args[1:])
	case "converge":
		sapperConverge(args[1:])
	case "export":
		sapperExport(args[1:])
	case "demo":
		sapperDemo(args[1:])
	case "-h", "--help", "help":
		sapperUsage()
	default:
		fmt.Fprintf(os.Stderr, "未知 sapper 子命令: %s\n\n", args[0])
		sapperUsage()
		os.Exit(2)
	}
}

// common 解析各子命令共用的 --scope/--root。
type common struct {
	scope string
	root  string
}

func parseCommon(fs *flag.FlagSet) *common {
	c := &common{}
	fs.StringVar(&c.scope, "scope", "default", "图的作用域（一次交战/一个任务一个 scope）")
	fs.StringVar(&c.root, "root", "", "图存储目录（默认 LANCE_SAPPER_DIR 或 data/sapper）")
	return c
}

func openStore(c *common) (*sapper.Store, *sapper.State) {
	st, err := sapper.Open(c.root, c.scope)
	if err != nil {
		fatal(err)
	}
	s, err := st.LoadOrInit("")
	if err != nil {
		fatal(err)
	}
	return st, s
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "错误: %v\n", err)
	os.Exit(1)
}

func printJSON(v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(b))
}

func splitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func sapperInit(args []string) {
	fs := flag.NewFlagSet("sapper init", flag.ExitOnError)
	c := parseCommon(fs)
	goal := fs.String("goal", "", "交战目标")
	hosts := fs.String("hosts", "", "授权主机，逗号分隔")
	classes := fs.String("classes", "", "要收敛的覆盖类别，逗号分隔")
	fs.Parse(args)

	st, err := sapper.Open(c.root, c.scope)
	if err != nil {
		fatal(err)
	}
	s, err := st.Load()
	if err != nil {
		fatal(err)
	}
	if s == nil {
		s = sapper.NewState(c.scope, *goal)
	} else if *goal != "" {
		s.Goal = *goal
	}
	if h := splitList(*hosts); len(h) > 0 {
		s.Hosts = h
	}
	for _, cl := range splitList(*classes) {
		s.MarkCoverage(cl, "")
		s.Counters.CoverageSeen[cl] = nil // 声明类别但不计证据
	}
	if err := st.Save(s); err != nil {
		fatal(err)
	}
	fmt.Printf("已初始化 %s\n  %s\n", st.Path(), s.StatusLine())
}

func sapperFact(args []string) {
	fs := flag.NewFlagSet("sapper fact", flag.ExitOnError)
	c := parseCommon(fs)
	kind := fs.String("kind", "note", "事实种类 host/service/vuln/cred/loot/flag/finding/note")
	key := fs.String("key", "", "事实键（如 host:10.0.0.5、svc:10.0.0.5:8080）")
	title := fs.String("title", "", "一句话标题")
	evidence := fs.String("evidence", "", "证据指针：文件/URL/md5")
	from := fs.String("by", "cli", "由哪个意图产出")
	verified := fs.Bool("verified", false, "是否已验证")
	fs.Parse(args)

	_, s := openStore(c)
	f, isNew := s.AddFact(sapper.Fact{
		Kind: *kind, Title: *title, Evidence: *evidence, By: *from, Verified: *verified,
		Data: map[string]string{"key": *key, "title": *title},
	})
	stat := "重复（未计新事实）"
	if isNew {
		stat = "新事实"
	}
	fmt.Printf("%s %s [%s] %s\n", f.ID, stat, f.Kind, f.Hash)
}

func sapperIntent(args []string) {
	fs := flag.NewFlagSet("sapper intent", flag.ExitOnError)
	c := parseCommon(fs)
	desc := fs.String("desc", "", "意图描述")
	pre := fs.String("pre", "", "前置事实 id，逗号分隔")
	produces := fs.String("produces", "", "预期产出键，逗号分隔")
	family := fs.String("family", "recon", "战术族 recon/auth/web/inject/post/cred/pivot")
	gain := fs.Float64("gain", 1, "信息增益")
	cost := fs.Float64("cost", 1, "执行成本")
	hyp := fs.String("hypothesis", "", "假设")
	exp := fs.String("expected", "", "期望观察")
	abandon := fs.String("abandon-if", "", "放弃条件")
	origin := fs.String("origin", "cli", "提案方")
	fs.Parse(args)

	st, s := openStore(c)
	v, it := s.Admit(sapper.Proposal{
		Desc: *desc, Pre: splitList(*pre), Produces: splitList(*produces), Family: *family,
		Gain: *gain, Cost: *cost, Hypothesis: *hyp, Expected: *exp, AbandonIf: *abandon, Origin: *origin,
	})
	if err := st.Save(s); err != nil {
		fatal(err)
	}
	if !v.Allow {
		fmt.Printf("拒绝 → 放行\n  code=%s\n  %s\n", v.Code, v.Reason)
		os.Exit(3)
	}
	fmt.Printf("放行 → %s  [%s] score=%.2f\n  %s\n", it.ID, it.Family, v.Score, it.Desc)
}

func sapperStatus(args []string) {
	fs := flag.NewFlagSet("sapper status", flag.ExitOnError)
	c := parseCommon(fs)
	asJSON := fs.Bool("json", false, "输出 JSON")
	fs.Parse(args)

	_, s := openStore(c)
	if *asJSON {
		printJSON(map[string]any{
			"scope": s.Scope, "goal": s.Goal, "epoch": s.Epoch, "step": s.Step,
			"metrics": s.Metrics(), "frontier": s.Frontier(50),
			"convergence": s.Converge(s.CoverageClasses()),
		})
		return
	}
	m := s.Metrics()
	fmt.Printf("scope=%s  goal=%s\n%s\n", s.Scope, s.Goal, s.StatusLine())
	fmt.Printf("converge: %s\n", s.Converge(s.CoverageClasses()).Reason)
	rep := s.Frontier(20)
	fmt.Printf("\n前沿（%d 就绪 / %d 被挡）\n", len(rep.Ready), len(rep.Blocked))
	for _, it := range rep.Ready {
		fmt.Printf("  %s %-7s %-6.1f %s\n", it.ID, it.Family, it.Score(), trunc(it.Desc, 60))
	}
	for _, b := range rep.Blocked {
		fmt.Printf("  %s BLOCKED %s (%s)\n", b.Intent.ID, trunc(b.Intent.Desc, 46), b.Reason)
	}
	if len(rep.BannedFamilies) > 0 {
		fmt.Printf("\n族禁用：%s\n", strings.Join(rep.BannedFamilies, ", "))
	}
	if m.Health < 60 {
		fmt.Printf("\n注意：健康分 %.0f —— 停滞或误报偏高，考虑重启或换族\n", m.Health)
	}
}

func sapperFrontier(args []string) {
	fs := flag.NewFlagSet("sapper frontier", flag.ExitOnError)
	c := parseCommon(fs)
	limit := fs.Int("limit", 20, "上限")
	asJSON := fs.Bool("json", false, "输出 JSON")
	fs.Parse(args)

	_, s := openStore(c)
	rep := s.Frontier(*limit)
	if *asJSON {
		printJSON(rep)
		return
	}
	for _, it := range rep.Ready {
		fmt.Printf("%s  %-7s gain/cost=%.2f pre=%v  %s\n", it.ID, it.Family, it.Score(), it.Pre, it.Desc)
	}
	for _, b := range rep.Blocked {
		fmt.Printf("%s  BLOCKED %s  missing=%v\n", b.Intent.ID, b.Reason, b.Missing)
	}
}

func sapperObserve(args []string) {
	fs := flag.NewFlagSet("sapper observe", flag.ExitOnError)
	c := parseCommon(fs)
	intent := fs.String("intent", "", "意图 id")
	outcome := fs.String("outcome", "failure", "success/failure/blocked/no_progress/false_claim")
	detail := fs.String("detail", "", "说明")
	fs.Parse(args)

	d, _, err := sapper.ObserveIntent(c.root, c.scope, *intent, sapper.Observation{Outcome: *outcome, Detail: *detail})
	if err != nil {
		fatal(err)
	}
	fmt.Printf("%s → %s  strikes=%d/%d", d.IntentID, d.Outcome, d.Strikes, d.MaxStrikes)
	if d.Abandoned {
		fmt.Print("  [放弃]")
	}
	if d.FamilyBanned {
		fmt.Print("  [族禁用]")
	}
	if d.NeedRestart {
		fmt.Print("  [建议重启]")
	}
	fmt.Printf("\n  %s\n", d.Advice)
}

func sapperVerify(args []string) {
	fs := flag.NewFlagSet("sapper verify", flag.ExitOnError)
	c := parseCommon(fs)
	intent := fs.String("intent", "", "意图 id")
	fact := fs.String("fact", "", "要通过验证的事实 id")
	kind := fs.String("kind", "web", "漏洞类别 sqli/rce/idor/upload/...")
	target := fs.String("target", "", "目标主机")
	artifact := fs.String("artifact", "", "证据指针")
	reproduce := fs.String("reproduce", "", "复现命令或原始报文")
	verifier := fs.String("verifier", "cli-verifier", "验证者")
	producer := fs.String("producer", "", "产出者（默认取意图 Origin）")
	fs.Parse(args)

	res, _, err := sapper.VerifyClaim(c.root, c.scope, sapper.Claim{
		IntentID: *intent, FactID: *fact, Kind: *kind, Target: *target,
		Artifact: *artifact, Reproduce: *reproduce, Verifier: *verifier, Producer: *producer,
	})
	if err != nil {
		fatal(err)
	}
	fmt.Printf("%s  通过率 %.0f%%  %s\n", pickStr(res.Pass, "PASS", "FAIL"), res.Score*100, res.Reason)
	for _, g := range res.Gates {
		fmt.Printf("  %-12s %s  %s\n", g.Name, pickStr(g.Pass, "✓", "✗"), g.Detail)
	}
	if !res.Pass {
		os.Exit(4)
	}
}

func pickStr(b bool, a, c string) string {
	if b {
		return a
	}
	return c
}

func sapperMetrics(args []string) {
	fs := flag.NewFlagSet("sapper metrics", flag.ExitOnError)
	c := parseCommon(fs)
	asJSON := fs.Bool("json", false, "输出 JSON")
	fs.Parse(args)

	_, s := openStore(c)
	m := s.Metrics()
	if *asJSON {
		printJSON(m)
		return
	}
	fmt.Printf(`steps=%d facts=%d intents=%d admitted=%d denied=%d
novelty=%.0f%% dup=%.0f%% stall=%.0f%% fp=%.0f%% verify_pass=%.0f%% commitment=%.0f%%
frontier ready=%d blocked=%d banned=%v health=%.0f
`,
		m.Steps, m.Facts, m.Intents, m.Admitted, m.Denied,
		m.NoveltyRate*100, m.DuplicateRate*100, m.StallRate*100, m.FalseClaimRate*100,
		m.VerifyPassRate*100, m.CommitmentRate*100, m.FrontierReady, m.FrontierBlocked,
		m.BannedFamilies, m.Health)
}

func sapperRestart(args []string) {
	fs := flag.NewFlagSet("sapper restart", flag.ExitOnError)
	c := parseCommon(fs)
	reason := fs.String("reason", "手动重启", "重启原因")
	fs.Parse(args)

	r, _, err := sapper.RestartGraph(c.root, c.scope, *reason)
	if err != nil {
		fatal(err)
	}
	fmt.Printf("第 %d 代：保留事实 %d 条 / 意图 %d 条，清空族禁用 %v，前沿 %d 条\n",
		r.Epoch, r.FactsKept, r.IntentsKept, r.BansCleared, r.FrontierSize)
}

func sapperConverge(args []string) {
	fs := flag.NewFlagSet("sapper converge", flag.ExitOnError)
	c := parseCommon(fs)
	classes := fs.String("classes", "", "覆盖类别，逗号分隔（空则取已见轴）")
	fs.Parse(args)

	_, s := openStore(c)
	cs := splitList(*classes)
	if len(cs) == 0 {
		cs = s.CoverageClasses()
	}
	cv := s.Converge(cs)
	b, _ := json.MarshalIndent(cv, "", "  ")
	fmt.Println(string(b))
}

func sapperExport(args []string) {
	fs := flag.NewFlagSet("sapper export", flag.ExitOnError)
	c := parseCommon(fs)
	out := fs.String("out", "", "输出文件（空则打印）")
	fs.Parse(args)

	_, s := openStore(c)
	md := s.Markdown()
	if *out == "" {
		fmt.Print(md)
		return
	}
	if err := os.WriteFile(*out, []byte(md), 0o644); err != nil {
		fatal(err)
	}
	abs, _ := filepath.Abs(*out)
	fmt.Printf("已写出 %s（%d 字节）\n", abs, len(md))
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// sapperDemo 造一张有内容的图，用于 UI 验收与新人演示。它走的是真实 API
// （Admit / Observe / Verify），不是手写 JSON —— 所以界面上看到的状态全都是
// 控制面真算出来的。
func sapperDemo(args []string) {
	fs := flag.NewFlagSet("sapper demo", flag.ExitOnError)
	c := parseCommon(fs)
	if c.scope == "default" {
		c.scope = "demo"
	}
	fs.Parse(args)

	st, err := sapper.Open(c.root, c.scope)
	if err != nil {
		fatal(err)
	}
	s := sapper.NewState(c.scope, "演示：内网 Web 应用授权测试")
	s.Hosts = []string{"app.demo.local", "10.10.20.15"}
	seed := func(kind, key, title, ev string) string {
		f, _ := s.AddFact(sapper.Fact{Kind: kind, Title: title, Evidence: ev, By: "f001",
			Data: map[string]string{"key": key, "title": title}})
		return f.ID
	}
	h1 := seed(sapper.KindHost, "host:10.10.20.15", "10.10.20.15（Web 前端）", "/evidence/demo/nmap-10.10.20.15.txt")
	seed(sapper.KindService, "svc:10.10.20.15:8080", "8080/tcp Apache Tomcat 9.0.31", "/evidence/demo/httpx.txt")
	c1 := seed(sapper.KindCred, "cred:svc-backup:P@ssw0rd", "备份服务弱口令 svc-backup", "/evidence/demo/smb-login.png")
	seed(sapper.KindVuln, "cve:CVE-2020-1938", "Tomcat AJP Ghostcat 可读文件", "/evidence/demo/ajp-probe.txt")

	add := func(p sapper.Proposal) string {
		v, it := s.Admit(p)
		if !v.Allow || it == nil {
			return ""
		}
		return it.ID
	}
	i1 := add(sapper.Proposal{Desc: "对 /api/v1/login 做认证绕过（JWT alg 混淆）", Pre: []string{h1}, Family: sapper.FamilyAuth,
		Hypothesis: "服务端接受 alg=none 的 JWT", Expected: "携伪造 token 访问 /api/v1/me 返回 200",
		AbandonIf: "三种 alg 变体均被 401 拒绝", Gain: 8, Origin: "planner"})
	i2 := add(sapper.Proposal{Desc: "用 svc-backup 凭据横向到 445/TCP 备份共享", Pre: []string{c1, h1}, Family: sapper.FamilyPivot,
		Hypothesis: "该账号可读备份目录", Expected: "可列出 *.bak 并下载", AbandonIf: "两次访问均被拒绝", Gain: 6, Origin: "planner"})
	i3 := add(sapper.Proposal{Desc: "对 /search 参数 q 做联合查询注入", Pre: []string{h1}, Family: sapper.FamilyInj,
		Hypothesis: "q 参数拼接进 SQL", Expected: "报错回显 + 布尔差异", AbandonIf: "无差异且 WAF 拦截 3 次",
		Gain: 9, Origin: "planner"})
	i4 := add(sapper.Proposal{Desc: "读取 Tomcat AJP 管理端口配置", Pre: []string{h1}, Family: sapper.FamilyRecon,
		Gain: 4, Origin: "planner"})
	// 一条被拒的提案：揭示 gate 的形态（UI 上会进「最近拒绝」）
	s.Admit(sapper.Proposal{Desc: "对 /admin 做 SQLi", Pre: []string{h1}, Family: sapper.FamilyInj, Origin: "planner"})
	s.Admit(sapper.Proposal{Desc: "再次枚举目录", Pre: []string{h1}, Family: sapper.FamilyRecon, Origin: "planner"})
	s.Admit(sapper.Proposal{Desc: "再次枚举目录", Pre: []string{h1}, Family: sapper.FamilyRecon, Origin: "planner"})

	// 真实推进：i1 成功（带一条新事实），i2 失败两次后放弃，i3 误报被阶梯拦下。
	if i1 != "" {
		s.Observe(i1, sapper.Observation{Outcome: sapper.OutcomeSuccess, Detail: "伪造 token 通过", Facts: []sapper.Fact{{
			Kind: sapper.KindVuln, Title: "JWT alg=none 认证绕过", Evidence: "/evidence/demo/jwt-none.txt",
			Data: map[string]string{"key": "vuln:jwt-alg-none", "family": "auth", "title": "JWT alg=none 认证绕过"},
		}}})
	}
	if i2 != "" {
		s.Observe(i2, sapper.Observation{Outcome: sapper.OutcomeBlocked, Detail: "SMB 445 filtered"})
		s.Observe(i2, sapper.Observation{Outcome: sapper.OutcomeFailure, Detail: "凭据被拒 STATUS_LOGON_FAILURE"})
		s.Observe(i2, sapper.Observation{Outcome: sapper.OutcomeFailure, Detail: "第二次仍被拒"})
	}
	if i3 != "" {
		v := s.Verify(sapper.Claim{IntentID: i3, Kind: "sqli", Target: "app.demo.local",
			Artifact: "我看到了报错", Reproduce: "same", Verifier: "planner", Producer: "planner"})
		outcome := sapper.OutcomeSuccess
		if !v.Pass {
			outcome = sapper.OutcomeFalseClaim
		}
		s.Observe(i3, sapper.Observation{Outcome: outcome, Detail: v.Reason})
	}
	if i4 != "" {
		s.Observe(i4, sapper.Observation{Outcome: sapper.OutcomeSuccess, Detail: "拿到 AJP 配置", Facts: []sapper.Fact{{
			Kind: sapper.KindService, Title: "AJP/8009 暴露", Evidence: "/evidence/demo/ajp.txt",
			Data: map[string]string{"key": "svc:10.10.20.15:8009", "title": "AJP/8009 暴露"},
		}}})
	}
	// 覆盖轴：sqli 只有 2 条独立证据（未达 N=4），auth 刚好 4 条。
	for _, ev := range []string{"ev-1", "ev-2"} {
		s.MarkCoverage("sqli", ev)
	}
	for _, ev := range []string{"ev-1", "ev-2", "ev-3", "ev-4"} {
		s.MarkCoverage("auth", ev)
	}
	if err := st.Save(s); err != nil {
		fatal(err)
	}
	abs, _ := filepath.Abs(st.Path())
	fmt.Printf("演示图已写入 %s\n%s\n", abs, s.StatusLine())
	fmt.Printf("收敛：%s\n", s.Converge([]string{"sqli", "auth"}).Reason)

}
