package action

import (
	"strings"
	"testing"
)

// 这组用例守的是「动作空间扩了，但边界没松」：
// 名字多了 19 条，参数白名单和字符闸门必须一条不少。

func TestSpecTableIsConsistent(t *testing.T) {
	seen := map[Kind]bool{}
	for _, s := range specs {
		if s.Kind == "" {
			t.Fatal("spec 的 Kind 不能为空")
		}
		if seen[s.Kind] {
			t.Fatalf("动作 %s 在 specs 里重复登记", s.Kind)
		}
		seen[s.Kind] = true
		if s.Executor == "" {
			t.Fatalf("动作 %s 没有指定执行器 —— 路由为空等于不可执行", s.Kind)
		}
		switch s.Group {
		case GroupRecon, GroupScan, GroupVerify, GroupExploit, GroupPost, GroupMeta:
		default:
			t.Fatalf("动作 %s 的分组 %q 不在六类之内", s.Kind, s.Group)
		}
		// 必填参数必须是白名单的子集，否则这条动作永远不可能通过校验。
		allowed := map[string]bool{}
		for _, a := range s.Args {
			allowed[a] = true
		}
		for _, r := range s.Required {
			if !allowed[r] {
				t.Fatalf("动作 %s 的必填参数 %s 不在白名单里", s.Kind, r)
			}
		}
	}
}

func TestKindCounts(t *testing.T) {
	// 新增 19 条 + 兼容 4 条 = 23。数字变化必须是有意的。
	if got := len(Kinds()); got != 23 {
		t.Fatalf("动作总数 = %d，期望 23（19 新增 + 4 兼容）", got)
	}
	want := map[Group]int{
		GroupRecon:   4,
		GroupScan:    5, // 3 新增 + run_tpl / rerun 兼容
		GroupVerify:  4, // 3 新增 + replay 兼容
		GroupExploit: 3,
		GroupPost:    3,
		GroupMeta:    4, // 3 新增 + stop 兼容
	}
	for g, n := range want {
		if got := len(KindsByGroup(g)); got != n {
			t.Fatalf("分组 %s 有 %d 条动作，期望 %d", g, got, n)
		}
	}
}

// 旧四个动作的字面值不能变 —— findings、历史 jsonl、bench 基线全靠它们。
func TestLegacyKindsKeepTheirValues(t *testing.T) {
	cases := map[Kind]string{
		KindReplay: "replay",
		KindRunTpl: "run_tpl",
		KindRerun:  "rerun",
		KindStop:   "stop",
	}
	for k, want := range cases {
		if string(k) != want {
			t.Fatalf("兼容动作字面值被改了：%q != %q", string(k), want)
		}
		if _, ok := SpecOf(k); !ok {
			t.Fatalf("兼容动作 %s 不在 specs 里，会被判成未知动作", k)
		}
	}
}

func TestRouteAndMutating(t *testing.T) {
	cases := []struct {
		kind     Kind
		executor string
		mutating bool
	}{
		{KindReconDNS, "recon-dns", false},
		{KindScanFuzz, "scan-fuzz", false},
		{KindVerifyReplay, "litmus", false},
		{KindExploitWeb, "exploit-web", true},
		{KindPostLateral, "post-lateral", true},
		{KindMetaStop, "meta", false},
		{KindReplay, "litmus", false},
	}
	for _, c := range cases {
		a := Action{Kind: c.kind}
		if got := a.Route(); got != c.executor {
			t.Fatalf("%s 路由到 %q，期望 %q", c.kind, got, c.executor)
		}
		if got := a.Mutating(); got != c.mutating {
			t.Fatalf("%s 的 Mutating = %v，期望 %v", c.kind, got, c.mutating)
		}
	}
	if got := (Action{Kind: "shell"}).Route(); got != "" {
		t.Fatalf("未知动作的路由必须是空串，实际 %q", got)
	}
}

// 每一个新增动作都要能通过一份最小合法参数，否则等于登记了却永远跑不了。
func TestAllNewKindsAcceptMinimalValidAction(t *testing.T) {
	minimal := map[Kind]map[string]string{
		KindReconDNS:      {"target": "example.test"},
		KindReconPort:     {"target": "10.0.0.1"},
		KindReconFinger:   {"target": "https://example.test"},
		KindReconCrawl:    {"target": "https://example.test"},
		KindScanTemplate:  {"target": "https://example.test", "tpl": "cves"},
		KindScanFuzz:      {"target": "https://example.test", "wordlist": "common.txt"},
		KindScanAuth:      {"target": "10.0.0.1:22", "service": "ssh"},
		KindVerifyReplay:  {"id": "L-1"},
		KindVerifyPOC:     {"id": "L-1", "poc": "pocs/l1.py"},
		KindVerifyManual:  {"id": "L-1"},
		KindExploitWeb:    {"id": "L-1"},
		KindExploitCred:   {"target": "10.0.0.1:22", "service": "ssh"},
		KindExploitFile:   {"target": "10.0.0.1", "op": "read"},
		KindPostEnum:      {"session": "s1"},
		KindPostPrivesc:   {"session": "s1", "technique": "sudo"},
		KindPostLateral:   {"session": "s1", "target": "10.0.0.2"},
		KindMetaThink:     {},
		KindMetaAsk:       {"question": "要不要继续"},
		KindMetaStop:      {},
	}
	for _, k := range Kinds() {
		args, ok := minimal[k]
		if !ok {
			continue // 兼容动作由原有测试覆盖
		}
		a := Action{Kind: k, Args: args, Why: "测试", Conf: 0.5}
		if err := a.Validate(); err != nil {
			t.Fatalf("最小合法动作 %s 被拒: %v", k, err)
		}
	}
}

// 参数值闸门：不经 shell 只是消除了 shell 解释，值本身还得干净。
func TestRejectsDirtyValues(t *testing.T) {
	cases := []struct {
		name string
		args map[string]string
	}{
		{"换行伪造日志", map[string]string{"target": "10.0.0.1\nfake finding"}},
		{"制表符", map[string]string{"target": "10.0.0.1\tx"}},
		{"NUL", map[string]string{"target": "10.0.0.1\x00"}},
		{"管道", map[string]string{"target": "10.0.0.1|whoami"}},
		{"命令替换", map[string]string{"target": "10.0.0.1$(id)"}},
		{"分号", map[string]string{"target": "10.0.0.1;id"}},
		{"反引号", map[string]string{"target": "10.0.0.1`id`"}},
		{"重定向", map[string]string{"target": "10.0.0.1>/tmp/x"}},
		{"反斜杠", map[string]string{"target": "10.0.0.1\\x"}},
		{"超长", map[string]string{"target": strings.Repeat("a", maxValueLen+1)}},
	}
	for _, c := range cases {
		a := Action{Kind: KindReconPort, Args: c.args, Why: "脏值", Conf: 0.5}
		if err := a.Validate(); err == nil {
			t.Fatalf("%s：含脏参数值应该被拒绝", c.name)
		}
	}
}

// 新增动作同样不许塞白名单外的参数。
func TestRejectsExtraArgsOnNewKinds(t *testing.T) {
	cases := []Action{
		{Kind: KindReconDNS, Args: map[string]string{"target": "a.test", "cmd": "id"}, Why: "x", Conf: 0.5},
		{Kind: KindExploitWeb, Args: map[string]string{"id": "L-1", "shell": "bash"}, Why: "x", Conf: 0.5},
		{Kind: KindMetaStop, Args: map[string]string{"x": "y"}, Why: "x", Conf: 0.5},
	}
	for i, a := range cases {
		if err := a.Validate(); err == nil {
			t.Fatalf("用例 %d：%s 的白名单外参数应该被拒绝", i, a.Kind)
		}
	}
}

// exploit/post 是 Mutating 的，编排层要靠这个标记加预算帽 —— 一条都不能漏。
func TestMutatingGroupsAreFullyFlagged(t *testing.T) {
	for _, k := range KindsByGroup(GroupExploit) {
		if s, _ := SpecOf(k); !s.Mutating {
			t.Fatalf("exploit 动作 %s 必须标 Mutating", k)
		}
	}
	for _, k := range KindsByGroup(GroupPost) {
		if s, _ := SpecOf(k); !s.Mutating {
			t.Fatalf("post 动作 %s 必须标 Mutating", k)
		}
	}
	for _, g := range []Group{GroupRecon, GroupScan, GroupVerify, GroupMeta} {
		for _, k := range KindsByGroup(g) {
			if s, _ := SpecOf(k); s.Mutating {
				t.Fatalf("%s 组的动作 %s 不该标 Mutating", g, k)
			}
		}
	}
}
