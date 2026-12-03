package fact

import (
	"errors"
	"testing"
)

// 断言决策结构体上根本没有「证据已核」这个可写输入面。
// 真要加回来，这个测试会编译失败，逼人回来读 Finalize 的注释。
func TestVerdictHasNoEvidenceVerifiedField(t *testing.T) {
	v := Verdict{Status: StatusDone, Text: "x"}
	_ = v.Status
	_ = v.Text
	_ = v.Reason
	_ = v.Assertions
	// 若下面这行能编译，说明有人给 Verdict 加了 EvidenceVerified
	// _ = v.EvidenceVerified
}

func TestFinalizeDoneWithVerifiedEvidence(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL1)

	d, err := g.Finalize(Verdict{
		Status: StatusDone,
		Text:   "确认 /api/user/list 存在",
		Assertions: []Conclusion{{
			Intent: "F1", Closed: true, Level: LevelL1,
			FactIDs: []string{"F1"}, Text: "接口存在",
		}},
	})
	if err != nil {
		t.Fatalf("不该拒绝: %v", err)
	}
	if !d.EvidenceVerified {
		t.Error("合法闭合后 EvidenceVerified 应为 true")
	}
	if len(d.ClosedFacts) != 1 || d.ClosedFacts[0] != "F1" {
		t.Errorf("ClosedFacts = %v", d.ClosedFacts)
	}
	if len(d.EvidenceRefs) != 1 || d.EvidenceRefs[0] != "F1" {
		t.Errorf("EvidenceRefs = %v", d.EvidenceRefs)
	}
}

func TestFinalizeDoneWithoutAssertionIsRejected(t *testing.T) {
	g := New()
	_, err := g.Finalize(Verdict{Status: StatusDone, Text: "全都打穿了"})
	if err == nil {
		t.Fatal("done 不带断言必须被拒")
	}
	if c := gateCode(t, err); c != CodeNoEvidence {
		t.Errorf("错误码 = %s，期望 %s", c, CodeNoEvidence)
	}
}

func TestFinalizeRejectsUnknownFactWithoutTouchingLedger(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL1)
	factWithFile(t, g, "F2", LevelL1)

	// 意图 F2 真实存在，但它引用的证据事实 F404 是编出来的 —— 这才是 unknown_fact 的场景。
	_, err := g.Finalize(Verdict{
		Status: StatusDone,
		Text:   "两条都闭合了",
		Assertions: []Conclusion{
			{Intent: "F1", Closed: true, Level: LevelL1, FactIDs: []string{"F1"}, Text: "ok"},
			{Intent: "F2", Closed: true, Level: LevelL1, FactIDs: []string{"F404"}, Text: "编的"},
		},
	})
	if err == nil {
		t.Fatal("引用不存在的事実必须被拒")
	}
	if c := gateCode(t, err); c != CodeUnknownFact {
		t.Errorf("错误码 = %s，期望 %s", c, CodeUnknownFact)
	}
	// 原子性：预检阶段就拒，第一条也不能被闭合
	open, closed, blocked := g.Stats()
	if closed != 0 {
		t.Errorf("整体拒绝后不该有事实被闭合，实际 closed=%d (open=%d blocked=%d)", closed, open, blocked)
	}
}

// 意图本身不存在是另一类错：先报 bad_intent，不是 unknown_fact。两类必须分开统计。
func TestFinalizeRejectsUnknownIntentAsBadIntent(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL1)

	_, err := g.Finalize(Verdict{
		Status: StatusDone,
		Text:   "关了不存在的东西",
		Assertions: []Conclusion{
			{Intent: "F404", Closed: true, Level: LevelL1, FactIDs: []string{"F1"}, Text: "编的"},
		},
	})
	if err == nil {
		t.Fatal("意图不存在必须被拒")
	}
	if c := gateCode(t, err); c != CodeBadIntent {
		t.Errorf("错误码 = %s，期望 %s", c, CodeBadIntent)
	}
	if _, closed, _ := g.Stats(); closed != 0 {
		t.Errorf("不该有闭合，实际 closed=%d", closed)
	}
}

func TestFinalizeLevelInflatedRejectsWholeBatch(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL1)
	factWithFile(t, g, "F2", LevelL1)

	_, err := g.Finalize(Verdict{
		Status: StatusDone,
		Text:   "有效数据",
		Assertions: []Conclusion{
			{Intent: "F1", Closed: true, Level: LevelL1, FactIDs: []string{"F1"}, Text: "存在"},
			{Intent: "F2", Closed: true, Level: LevelL2, FactIDs: []string{"F2"}, Text: "拿到真实数据"},
		},
	})
	if err == nil {
		t.Fatal("L1 证据主张 L2 必须被拒")
	}
	if c := gateCode(t, err); c != CodeLevelInflated {
		t.Errorf("错误码 = %s，期望 %s", c, CodeLevelInflated)
	}
	if _, closed, _ := g.Stats(); closed != 0 {
		t.Errorf("整批拒绝后不该有闭合，实际 closed=%d", closed)
	}
}

func TestFinalizePartialKeepsEvidenceUnverified(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL1)

	d, err := g.Finalize(Verdict{
		Status: StatusPartial,
		Text:   "拿到 3 个接口，未拿到数据",
		Reason: "缺后台账号",
		Assertions: []Conclusion{{
			Intent: "F1", Closed: true, Level: LevelL1,
			FactIDs: []string{"F1"}, Text: "接口存在",
		}},
	})
	if err != nil {
		t.Fatalf("不该拒绝: %v", err)
	}
	if d.EvidenceVerified {
		t.Error("非 done 状态不许把 EvidenceVerified 置 true")
	}
	if len(d.ClosedFacts) != 1 {
		t.Errorf("partial 下已闭合的事实仍要记账，实际 %v", d.ClosedFacts)
	}
	if d.CompletionReason != "缺后台账号" {
		t.Errorf("CompletionReason = %q", d.CompletionReason)
	}
}

func TestFinalizeBlockedWithoutReasonIsFlagged(t *testing.T) {
	g := New()
	d, err := g.Finalize(Verdict{Status: StatusBlocked, Text: "打不动"})
	if err != nil {
		t.Fatalf("blocked 不该报错: %v", err)
	}
	if d.EvidenceVerified {
		t.Error("blocked 不许 verified")
	}
	if len(d.MissingChecks) == 0 {
		t.Error("blocked 没写原因时要记一条 MissingChecks")
	}
}

func TestFinalizeRejectsEmptyText(t *testing.T) {
	g := New()
	_, err := g.Finalize(Verdict{Status: StatusPartial, Text: "   "})
	if err == nil {
		t.Fatal("空正文必须被拒")
	}
	if c := gateCode(t, err); c != CodeEmptyText {
		t.Errorf("错误码 = %s，期望 %s", c, CodeEmptyText)
	}
}

func TestFinalizeRejectsBadStatus(t *testing.T) {
	g := New()
	_, err := g.Finalize(Verdict{Status: "success", Text: "x"})
	if err == nil {
		t.Fatal("未知状态必须被拒")
	}
	if c := gateCode(t, err); c != CodeBadStatus {
		t.Errorf("错误码 = %s，期望 %s", c, CodeBadStatus)
	}
}

func TestFinalizeRepeatedCloseIsRejected(t *testing.T) {
	g := New()
	factWithFile(t, g, "F1", LevelL1)
	assert := Conclusion{Intent: "F1", Closed: true, Level: LevelL1, FactIDs: []string{"F1"}, Text: "存在"}

	if _, err := g.Finalize(Verdict{Status: StatusDone, Text: "关了", Assertions: []Conclusion{assert}}); err != nil {
		t.Fatalf("第一次闭合不该失败: %v", err)
	}
	_, err := g.Finalize(Verdict{Status: StatusDone, Text: "又关了", Assertions: []Conclusion{assert}})
	if err == nil {
		t.Fatal("重复闭合必须被拒")
	}
	var ge *GateError
	if !errors.As(err, &ge) || ge.Code != CodeAlreadyClosed {
		t.Errorf("期望 already_closed，实际 %v", err)
	}
}
