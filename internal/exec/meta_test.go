package exec

import (
	"context"
	"strings"
	"testing"

	"github.com/Kur1sulab/lance/internal/action"
)

// 这四个用例守的是「元动作/转人工只改编排层，不碰目标」这条边界。
//
// 断言里特意没有出现任何真实工具调用：结果必须是 Raw 为空、Duration 为 0
// —— 元动作一旦产出原始输出或耗时，就说明有人偷偷把命令塞进来了。

func doMeta(t *testing.T, a action.Action) Result {
	t.Helper()
	r := testRegistry(t)
	return r.Do(context.Background(), a)
}

// meta_think 是「重新规划」，不是「已核实」。
// 如果把 unverified 当成结论，loop 会把一次没跑的动作记成验证通过。
func TestMetaThinkSignalsReplanNotConclusion(t *testing.T) {
	res := doMeta(t, action.Action{
		Kind: action.KindMetaThink, Why: "目标面比预期大，先重排优先级", Conf: 0.6,
	})
	if res.Verdict != VerdictUnverified {
		t.Fatalf("meta_think 判定 = %s，必须是 unverified（不可当成功结论）", res.Verdict)
	}
	if res.Verdict == VerdictReproduced || res.Verdict == VerdictGone {
		t.Fatalf("meta_think 不该带有任何目标结论：%s", res.Verdict)
	}
	if res.Signal != SignalReplan {
		t.Fatalf("meta_think 的 signal = %q，期望 %q", res.Signal, SignalReplan)
	}
	if !res.Interrupts() {
		t.Fatal("meta_think 必须打断当前批次，交给下一轮重新决策")
	}
	if !strings.Contains(res.Detail, "重新规划") || !strings.Contains(res.Detail, "先重排优先级") {
		t.Fatalf("meta_think 的说明没带上来意：%q", res.Detail)
	}
	assertNoToolOutput(t, res)
}

// meta_ask 表示暂停自动执行，并且必须把要问的话带出来。
func TestMetaAskPausesAndCarriesQuestion(t *testing.T) {
	res := doMeta(t, action.Action{
		Kind: action.KindMetaAsk,
		Args: map[string]string{"question": "10.0.0.0/24 是否在授权范围内？"},
		Why:  "扫描范围与授权书不一致", Conf: 0.4,
	})
	if res.Signal != SignalAwaitHuman {
		t.Fatalf("meta_ask 的 signal = %q，期望 %q", res.Signal, SignalAwaitHuman)
	}
	if !res.Interrupts() {
		t.Fatal("meta_ask 必须打断自动执行，等人回答")
	}
	if res.Question == "" {
		t.Fatal("meta_ask 没有携带向人提问的内容")
	}
	if !strings.Contains(res.Question, "授权范围") {
		t.Fatalf("meta_ask 的提问内容不对：%q", res.Question)
	}
	if res.Verdict != VerdictUnverified {
		t.Fatalf("meta_ask 判定 = %s，等待答复期间没有结论，必须是 unverified", res.Verdict)
	}
	assertNoToolOutput(t, res)

	// 白名单里没有 question 时，退回 why —— 两者都在校验闸门内。
	direct := Meta{}.Do(context.Background(), action.Action{
		Kind: action.KindMetaAsk, Why: "需要人工确认凭据归属", Conf: 0.4,
	})
	if direct.Question != "需要人工确认凭据归属" {
		t.Fatalf("question 缺失时应退回 why，实际 %q", direct.Question)
	}

	// 走 Registry 时 meta_ask 缺 question 属于非法动作，不会被执行器兜底。
	bad := doMeta(t, action.Action{Kind: action.KindMetaAsk, Why: "缺问题", Conf: 0.4})
	if bad.Verdict != VerdictError || !strings.Contains(bad.Detail, "question") {
		t.Fatalf("缺 question 的 meta_ask 应被判非法，实际 %+v", bad)
	}
}

// meta_stop 与旧 stop 必须收敛到同一个 Result，不能两套收工语义。
func TestMetaStopAndLegacyStopAgree(t *testing.T) {
	newStop := doMeta(t, action.Action{Kind: action.KindMetaStop, Why: "目标已收敛", Conf: 1})
	oldStop := doMeta(t, action.Action{Kind: action.KindStop, Why: "目标已收敛", Conf: 1})
	if newStop.Verdict != oldStop.Verdict || newStop.Signal != oldStop.Signal || newStop.Detail != oldStop.Detail {
		t.Fatalf("meta_stop 与 stop 语义分裂：\n%+v\n%+v", newStop, oldStop)
	}
	if newStop.Signal != SignalDone {
		t.Fatalf("收工的 signal = %q，期望 %q", newStop.Signal, SignalDone)
	}
	if !newStop.Interrupts() {
		t.Fatal("收工必须打断当前批次")
	}
	assertNoToolOutput(t, newStop)
}

// verify_manual 只登记「转人工复核」，不排队、不落动作。
func TestVerifyManualRegistersHandoff(t *testing.T) {
	res := doMeta(t, action.Action{
		Kind: action.KindVerifyManual,
		Args: map[string]string{"id": "LS-42", "note": "需要业务账号才能复现"},
		Why:  "没有测试账号", Conf: 0.5,
	})
	if res.Verdict != VerdictUnverified {
		t.Fatalf("verify_manual 判定 = %s，未复核必须是 unverified", res.Verdict)
	}
	if res.Signal != SignalHandoff {
		t.Fatalf("verify_manual 的 signal = %q，期望 %q", res.Signal, SignalHandoff)
	}
	if res.Interrupts() {
		t.Fatal("handoff 只登记，不该冻结整轮")
	}
	if !strings.Contains(res.Detail, "LS-42") || !strings.Contains(res.Detail, "业务账号") {
		t.Fatalf("转人工结果没带上 id/备注：%q", res.Detail)
	}
	assertNoToolOutput(t, res)
}

// 元动作不触网、不调 shell 的结构性证据：结果里没有原始输出，也没有耗时。
// 普通执行器一定会带 Raw 与 Duration，这里两者都必须是零值。
func assertNoToolOutput(t *testing.T, res Result) {
	t.Helper()
	if res.Raw != "" {
		t.Fatalf("元动作不该产出原始输出（说明有外部调用）：%q", res.Raw)
	}
	if res.Duration != 0 {
		t.Fatalf("元动作不该有执行耗时（说明有外部调用）：%v", res.Duration)
	}
}
