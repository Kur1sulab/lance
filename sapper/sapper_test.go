package sapper

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mkState 造一张带一条 origin fact 的图，模拟「交战已拿到初始事实」。
func mkState(t *testing.T) *State {
	t.Helper()
	s := NewState("test-scope", "打穿测试目标")
	s.AddFact(Fact{Kind: KindHost, Data: map[string]string{"key": "host:10.0.0.5", "title": "10.0.0.5"}, Evidence: "nmap-out/10.0.0.5.txt"})
	return s
}

func originID(s *State) string {
	for id := range s.Facts {
		return id
	}
	return ""
}

func TestAdmitRequiresPreFacts(t *testing.T) {
	s := mkState(t)
	v, _ := s.Admit(Proposal{Desc: "扫 10.0.0.5 的 8080", Pre: []string{"f999"}, Family: FamilyRecon})
	if v.Allow || v.Code != DenyPreMissing {
		t.Fatalf("前置事实不存在却放行: %+v", v)
	}
	v, it := s.Admit(Proposal{Desc: "扫 10.0.0.5 的 8080", Pre: []string{originID(s)}, Family: FamilyRecon, Gain: 3})
	if !v.Allow || it == nil || it.State != StateFrontier {
		t.Fatalf("合法提案被拒: %+v", v)
	}
}

func TestAdmitRequiresCommitmentForAttack(t *testing.T) {
	s := mkState(t)
	v, _ := s.Admit(Proposal{Desc: "对 /login 做 SQLi", Pre: []string{originID(s)}, Family: FamilyInj})
	if v.Allow || v.Code != DenyCommitment {
		t.Fatalf("攻击类提案缺承诺却放行: %+v", v)
	}
	if !strings.Contains(v.Reason, "hypothesis") {
		t.Fatalf("拒绝理由应点名缺哪一件: %s", v.Reason)
	}
	v, _ = s.Admit(Proposal{Desc: "对 /login 做 SQLi", Pre: []string{originID(s)}, Family: FamilyInj,
		Hypothesis: "username 参数拼接进 SQL", Expected: "布尔差异导致登录绕过", AbandonIf: "连续 3 次同 payload 无差异"})
	if !v.Allow {
		t.Fatalf("承诺齐全仍被拒: %+v", v)
	}
}

func TestAdmitRejectsDuplicate(t *testing.T) {
	s := mkState(t)
	p := Proposal{Desc: "枚举目录", Pre: []string{originID(s)}, Family: FamilyRecon}
	if v, _ := s.Admit(p); !v.Allow {
		t.Fatalf("首次提案应放行: %+v", v)
	}
	v, _ := s.Admit(p)
	if v.Allow || v.Code != DenyDuplicate {
		t.Fatalf("重复提案未拦: %+v", v)
	}
}

func TestThreeStrikesBansFamily(t *testing.T) {
	s := mkState(t)
	_, it := s.Admit(Proposal{Desc: "爆破登录", Pre: []string{originID(s)}, Family: FamilyAuth,
		Hypothesis: "弱口令存在", Expected: "302 + Set-Cookie", AbandonIf: "字典跑完无命中"})
	for i := 0; i < 3; i++ {
		d := s.Observe(it.ID, Observation{Outcome: OutcomeFailure, Detail: "401"})
		if i < 2 && d.Abandoned {
			t.Fatalf("第 %d 振就放弃，过早", i+1)
		}
		if i == 2 {
			if !d.Abandoned || !d.FamilyBanned {
				t.Fatalf("三振后未放弃/未族禁用: %+v", d)
			}
			if d.Strikes != 3 {
				t.Fatalf("三振计数错误: %d", d.Strikes)
			}
		}
	}
	v, _ := s.Admit(Proposal{Desc: "换个字典再爆破登录", Pre: []string{originID(s)}, Family: FamilyAuth,
		Hypothesis: "弱口令存在", Expected: "302", AbandonIf: "字典跑完"})
	if v.Allow || v.Code != DenyFamilyBanned {
		t.Fatalf("族禁用后同族提案仍放行: %+v", v)
	}
	// 别的族不受影响 —— 这是族禁用相对全局熔断的价值。
	if v, _ := s.Admit(Proposal{Desc: "看 robots.txt", Pre: []string{originID(s)}, Family: FamilyRecon}); !v.Allow {
		t.Fatalf("其他族被误伤: %+v", v)
	}
}

func TestSuccessWithoutNovelFactIsNoProgress(t *testing.T) {
	s := mkState(t)
	_, it := s.Admit(Proposal{Desc: "读 /version", Pre: []string{originID(s)}, Family: FamilyRecon})
	d := s.Observe(it.ID, Observation{Outcome: OutcomeSuccess, Detail: "看起来成功了"})
	if d.Outcome != OutcomeNoProgress {
		t.Fatalf("无新事实的「成功」应判 no_progress，得到 %s", d.Outcome)
	}
	if d.Strikes != 1 {
		t.Fatalf("无推进应记一振: %d", d.Strikes)
	}
	if s.IntentByID(it.ID).State == StateDone {
		t.Fatalf("无推进的意图不该置 done")
	}
}

func TestVerifyLadderBlocksFalseClaim(t *testing.T) {
	s := mkState(t)
	_, it := s.Admit(Proposal{Desc: "SQLi 主张", Pre: []string{originID(s)}, Family: FamilyInj,
		Hypothesis: "参数注入", Expected: "报错回显", AbandonIf: "无差异"})
	// 自证：验证者=产出者、没有证据指针、没有复现片段。
	res := s.Verify(Claim{IntentID: it.ID, Kind: "sqli", Target: "10.0.0.5", Artifact: "我看到了", Reproduce: "same", Verifier: "planner", Producer: "planner"})
	if res.Pass {
		t.Fatalf("自证被当成通过: %+v", res)
	}
	if res.Score >= 1 {
		t.Fatalf("四关全挂却满分: %+v", res)
	}
	// 补全四关。
	f, _ := s.AddFact(Fact{Kind: KindVuln, Data: map[string]string{"key": "sqli:/login", "title": "登录框 SQLi"}})
	res = s.Verify(Claim{IntentID: it.ID, FactID: f.ID, Kind: "sqli", Target: "10.0.0.5",
		Artifact: "/evidence/10.0.0.5/sqli-2026.log", Reproduce: "curl -s 'http://10.0.0.5/login' --data-urlencode \"u=admin' or 1=1-- -\"",
		Verifier: "verifier-agent", Producer: "planner"})
	if !res.Pass {
		t.Fatalf("四关齐全仍未过: %+v", res)
	}
	if !s.FactByID(f.ID).Verified {
		t.Fatalf("通过验证的事实未被标记 verified")
	}
	if res.Coverage != 1 {
		t.Fatalf("覆盖轴未计数: %d", res.Coverage)
	}
}

func TestScopeGateRejectsOutOfScope(t *testing.T) {
	s := mkState(t)
	s.Hosts = []string{"10.0.0.5"}
	res := s.Verify(Claim{Kind: "sqli", Target: "10.9.9.9", Artifact: "/ev/x.log",
		Reproduce: "curl -s http://10.9.9.9/login?u='", Verifier: "v1", Producer: "planner"})
	if res.Pass {
		t.Fatalf("范围外目标竟通过: %+v", res)
	}
	if res.Gates[3].Name != "scope" || res.Gates[3].Pass {
		t.Fatalf("scope 关未拦: %+v", res.Gates)
	}
}

func TestRestartKeepsFactsClearsBans(t *testing.T) {
	s := mkState(t)
	_, it := s.Admit(Proposal{Desc: "爆破", Pre: []string{originID(s)}, Family: FamilyAuth,
		Hypothesis: "h", Expected: "e", AbandonIf: "a"})
	for i := 0; i < 3; i++ {
		s.Observe(it.ID, Observation{Outcome: OutcomeFailure})
	}
	if len(s.Bans) == 0 {
		t.Fatalf("前置条件：应先有族禁用")
	}
	before := len(s.Facts)
	r := s.Restart("测试重启")
	if r.Epoch != 1 || s.Epoch != 1 {
		t.Fatalf("代数未递增: %+v", r)
	}
	if len(s.Facts) != before {
		t.Fatalf("重启丢了事实: %d -> %d", before, len(s.Facts))
	}
	if len(s.Bans) != 0 {
		t.Fatalf("重启后族禁用未清: %+v", s.Bans)
	}
	if s.IntentByID(it.ID).State != StateAbandoned {
		t.Fatalf("三振的意图不该被重启复活")
	}
}

func TestConvergenceDistinguishesBudgetFromClean(t *testing.T) {
	s := NewState("conv", "g")
	// 前沿空 + 覆盖达标 → 收敛
	for i := 0; i < 4; i++ {
		s.MarkCoverage("sqli", "evidence-"+string(rune('a'+i)))
	}
	c := s.Converge([]string{"sqli"})
	if !c.Converged || len(c.Untested) != 0 {
		t.Fatalf("应判收敛: %+v", c)
	}
	// 覆盖不达标 → 未收敛，且未测项要列出来
	c = s.Converge([]string{"sqli", "rce"})
	if c.Converged {
		t.Fatalf("覆盖不足却判收敛: %+v", c)
	}
	if len(c.Untested) != 1 || !strings.Contains(c.Untested[0], "rce") {
		t.Fatalf("未测项未列出: %+v", c.Untested)
	}
	// 预算耗尽 → 理由必须点明「不得写成不存在」
	s.Policy.BudgetSteps = 2
	s.Step = 2
	c = s.Converge([]string{"sqli", "rce"})
	if c.Converged {
		t.Fatalf("预算耗尽不该判收敛")
	}
	if !strings.Contains(c.Reason, "预算耗尽") || !strings.Contains(c.Reason, "不得写成不存在") {
		t.Fatalf("预算耗尽的表述不合规: %s", c.Reason)
	}
}

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, "s/1:bad name")
	if err != nil {
		t.Fatal(err)
	}
	s := mkState(t)
	v, it := s.Admit(Proposal{Desc: "顶层侦察：指纹识别", Family: FamilyRecon})
	if !v.Allow || it == nil {
		t.Fatalf("无前置的侦察提案应放行: %+v", v)
	}
	if err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(st.Path()); err != nil {
		t.Fatalf("落盘文件不存在: %v", err)
	}
	got, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got.Facts) != len(s.Facts) {
		t.Fatalf("回读不一致: %+v", got)
	}
	if filepath.Base(st.Path()) != "s-1-bad-name.json" {
		t.Fatalf("scope 未净化: %s", st.Path())
	}
}

// 端到端：执行器连续失败 → 三振 → 族禁用 → 前沿抽干 → 重启。
func TestEngineTickEndToEnd(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir, "e2e")
	s := mkState(t)
	_, it := s.Admit(Proposal{Desc: "打 /admin", Pre: []string{originID(s)}, Family: FamilyWeb,
		Hypothesis: "后台无鉴权", Expected: "200 + 后台 HTML", AbandonIf: "三次 302 到登录页"})
	calls := 0
	eng := NewEngine(st, s, ExecutorFunc(func(ctx context.Context, i *Intent) (Observation, error) {
		calls++
		return Observation{Outcome: OutcomeFailure, Detail: "302 → /login"}, nil
	}))
	eng.Classes = []string{"authz"}
	for i := 0; i < 3; i++ {
		if _, err := eng.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 3 {
		t.Fatalf("执行次数应为 3，得到 %d", calls)
	}
	if s.IntentByID(it.ID).State != StateAbandoned {
		t.Fatalf("三振后未放弃: %s", s.IntentByID(it.ID).State)
	}
	if len(s.Bans) != 1 {
		t.Fatalf("族禁用未生效: %+v", s.Bans)
	}
	// 第四次 tick：前沿抽干 → 自动重启
	r, err := eng.Tick(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Restart == nil {
		t.Fatalf("停滞时未触发重启: %+v", r)
	}
	if s.Epoch != 1 || len(s.Bans) != 0 {
		t.Fatalf("重启后状态不对: epoch=%d bans=%+v", s.Epoch, s.Bans)
	}
	// 落盘可回读
	got, err := st.Load()
	if err != nil || got == nil || got.Epoch != 1 {
		t.Fatalf("重启后代数未落盘: %+v %v", got, err)
	}
}

func TestMarkdownNeverClaimsUntestedAsAbsent(t *testing.T) {
	s := mkState(t)
	md := s.Markdown()
	if !strings.Contains(md, "不得写成") {
		t.Fatalf("报告缺少未测声明段落")
	}
	if !strings.Contains(md, "## 未测") {
		t.Fatalf("报告缺少未测小节")
	}
}
