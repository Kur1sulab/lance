package exec

import (
	"context"
	"strings"
	"testing"

	"github.com/Kur1sulab/lance/internal/action"
)

// fake 是一个只用于测试的执行器，用来验证路由确实按 Kinds() 走。
type fake struct {
	name string
	kind action.Kind
	hit  *int
}

func (f fake) Name() string         { return f.name }
func (f fake) Kinds() []action.Kind { return []action.Kind{f.kind} }
func (f fake) Do(_ context.Context, a action.Action) Result {
	if f.hit != nil {
		*f.hit++
	}
	return Result{Kind: string(a.Kind), Verdict: VerdictUnverified, Detail: "fake " + f.name}
}

// noKinds 声明空动作表 —— 注册期就该被拒，否则它永远收不到调用却能占个名字。
type noKinds struct{}

func (noKinds) Name() string         { return "empty" }
func (noKinds) Kinds() []action.Kind { return nil }
func (noKinds) Do(context.Context, action.Action) Result {
	return Result{Verdict: VerdictError}
}

func testRegistry(t *testing.T) *Registry {
	t.Helper()
	r, err := NewRegistry(Builtins(Runner{LitmusPath: "litmus"})...)
	if err != nil {
		t.Fatalf("注册内置执行器失败: %v", err)
	}
	return r
}

// 内置三件套注册期必须无冲突 —— 冲突意味着两个执行器抢一个动作。
func TestRegistryBuiltins(t *testing.T) {
	r := testRegistry(t)
	names := r.Names()
	want := []string{"litmus", "manual", "meta"}
	if len(names) != len(want) {
		t.Fatalf("执行器数量 = %d，期望 %d（%v）", len(names), len(want), names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("执行器名 = %v，期望 %v", names, want)
		}
	}
	// 旧名与新名都要能路由到 litmus。
	for _, k := range []action.Kind{action.KindReplay, action.KindVerifyReplay, action.KindRunTpl, action.KindRerun} {
		e, ok := r.ExecutorFor(k)
		if !ok || e.Name() != "litmus" {
			t.Fatalf("动作 %s 没有路由到 litmus", k)
		}
	}
}

func TestRegistryRejectsBadSetup(t *testing.T) {
	cases := []struct {
		name string
		es   []Executor
		want string
	}{
		{"空名", []Executor{fake{name: "", kind: action.KindReconDNS}}, "没有名字"},
		{"重名", []Executor{
			fake{name: "a", kind: action.KindReconDNS},
			fake{name: "a", kind: action.KindReconPort},
		}, "重复注册"},
		{"抢同一个动作", []Executor{
			fake{name: "a", kind: action.KindReconDNS},
			fake{name: "b", kind: action.KindReconDNS},
		}, "路由不确定"},
		{"声明不存在的动作", []Executor{fake{name: "a", kind: "telnet_me"}}, "不存在的动作"},
		{"声明空动作名", []Executor{fake{name: "a", kind: ""}}, "不存在的动作"},
		{"不声明任何动作", []Executor{noKinds{}}, "没有声明任何动作"},
	}
	for _, c := range cases {
		_, err := NewRegistry(c.es...)
		if err == nil {
			t.Fatalf("%s：应该注册失败", c.name)
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s：错误信息 %q 不含 %q", c.name, err.Error(), c.want)
		}
	}
}

// 未接入的动作必须明确报错，绝不能返回一个「看起来成功」的结果。
//
// 这条用例原先只要求 Uncovered 非空 —— 在 4 条动作的年代那还算个数，
// 补完 meta（4 条）与 verify_manual（1 条）之后，「非空」已经是一句
// 任何时候都成立、也就任何时候都验不出问题的废话。现在钉住新事实：
// litmus 4 + meta 4 + manual 1 = 9/23 已接，14 条未接；
// 每一条未接动作跑到都必须报「尚未接入」。数字变了就跟着改这里，
// 让它继续是一条会红的用例。
func TestUncoveredKindFailsLoudly(t *testing.T) {
	r := testRegistry(t)
	uncovered := r.Uncovered()
	if len(uncovered) != 14 {
		t.Fatalf("未接入动作 = %d 条，期望 14（9/23 已接）: %v", len(uncovered), uncovered)
	}
	for _, k := range uncovered {
		if _, ok := r.ExecutorFor(k); ok {
			t.Fatalf("Uncovered 里不该出现已接入的动作 %s", k)
		}
	}
	// 元动作与转人工是这次补上的，必须已经离开未接清单。
	for _, k := range []action.Kind{
		action.KindMetaThink, action.KindMetaAsk,
		action.KindMetaStop, action.KindStop, action.KindVerifyManual,
	} {
		if _, ok := r.ExecutorFor(k); !ok {
			t.Fatalf("%s 应该已经接入执行器", k)
		}
	}

	// 每一条未接动作都要能构造合法参数、并且明确失败。
	for _, k := range uncovered {
		s, _ := action.SpecOf(k)
		args := map[string]string{}
		for _, req := range s.Required {
			args[req] = "x"
		}
		res := r.Do(context.Background(), action.Action{Kind: k, Args: args, Why: "测试", Conf: 0.5})
		if res.Verdict != VerdictError {
			t.Fatalf("未接入动作 %s 的判定 = %s，必须是 error", k, res.Verdict)
		}
		if !strings.Contains(res.Detail, "尚未接入") {
			t.Fatalf("未接入动作 %s 的说明 %q 没有说清原因", k, res.Detail)
		}
		if res.Kind != string(k) {
			t.Fatalf("结果没带上是哪条动作：%q", res.Kind)
		}
	}
}

// 覆盖度统计必须自洽，并且数字与动作表对得上。
func TestCoverageAddsUp(t *testing.T) {
	r := testRegistry(t)
	have, total := r.Coverage()
	if total != len(action.Kinds()) {
		t.Fatalf("总数 = %d，动作表 = %d", total, len(action.Kinds()))
	}
	if have+len(r.Uncovered()) != total {
		t.Fatalf("覆盖度不自洽：have=%d uncovered=%d total=%d", have, len(r.Uncovered()), total)
	}
	// litmus 4（replay/verify_replay/run_tpl/rerun）+ meta 4 + manual 1 = 9
	if have != 9 {
		t.Fatalf("已接动作 = %d，期望 9", have)
	}
	if total != 23 {
		t.Fatalf("动作总数 = %d，期望 23", total)
	}
}

// Do 必须自己再校验一次：调用方可能拿着没校验过的动作直接进来。
func TestDoSValidatesAgain(t *testing.T) {
	r := testRegistry(t)
	hits := 0
	r2, _ := NewRegistry(fake{name: "f", kind: action.KindReconDNS, hit: &hits})
	// 白名单外参数
	res := r2.Do(context.Background(), action.Action{
		Kind: action.KindReconDNS,
		Args: map[string]string{"target": "x", "cmd": "id"},
		Why:  "x", Conf: 0.5,
	})
	if res.Verdict != VerdictError {
		t.Fatal("白名单外参数应该被判非法")
	}
	if hits != 0 {
		t.Fatal("非法动作不该到达执行器")
	}
	_ = r
}

// 路由命中时，执行器必须真正被调用。
func TestDoDispatches(t *testing.T) {
	hits := 0
	r, err := NewRegistry(fake{name: "f", kind: action.KindReconDNS, hit: &hits})
	if err != nil {
		t.Fatal(err)
	}
	res := r.Do(context.Background(), action.Action{
		Kind: action.KindReconDNS, Args: map[string]string{"target": "x"},
		Why: "x", Conf: 0.5,
	})
	if hits != 1 {
		t.Fatalf("执行器被调用 %d 次，期望 1", hits)
	}
	if res.Detail != "fake f" {
		t.Fatalf("结果没透传：%q", res.Detail)
	}
	if res.Kind != "recon_dns" {
		t.Fatalf("结果 Kind = %q", res.Kind)
	}
}

// meta 执行器只登记，不动目标；stop 走成功态。
func TestMetaAndManual(t *testing.T) {
	r := testRegistry(t)

	stop := r.Do(context.Background(), action.Action{
		Kind: action.KindMetaStop, Why: "收工", Conf: 1,
	})
	if stop.Verdict != VerdictReproduced {
		t.Fatalf("meta_stop 判定 = %s", stop.Verdict)
	}

	ask := r.Do(context.Background(), action.Action{
		Kind: action.KindMetaAsk, Args: map[string]string{"question": "要不要继续"},
		Why: "缺条件", Conf: 0.5,
	})
	if ask.Verdict != VerdictUnverified {
		t.Fatalf("meta_ask 判定 = %s，必须是 unverified（没结论）", ask.Verdict)
	}

	man := r.Do(context.Background(), action.Action{
		Kind: action.KindVerifyManual, Args: map[string]string{"id": "LS-1", "note": "需要账号"},
		Why: "缺账号", Conf: 0.5,
	})
	if man.Verdict != VerdictUnverified || !strings.Contains(man.Detail, "LS-1") {
		t.Fatalf("verify_manual 结果不对: %+v", man)
	}
}

// Registry 只读，并发调用不该崩。
func TestRegistryConcurrentDo(t *testing.T) {
	r := testRegistry(t)
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			r.Do(context.Background(), action.Action{
				Kind: action.KindMetaThink, Why: "再想想", Conf: 0.5,
			})
			_ = r.Uncovered()
			_, _ = r.Coverage()
		}()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
}
