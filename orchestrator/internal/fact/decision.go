package fact

import "strings"

// Status 是一次运行对外的最终态。四态互斥，不压成一个分数。
type Status string

const (
	StatusDone    Status = "done"    // 拿到了可复核证据并已闭合
	StatusPartial Status = "partial" // 有进展，但关键结论还没闭合
	StatusBlocked Status = "blocked" // 缺通道/账号/窗口，再打也是白打
	StatusAborted Status = "aborted" // 被叫停（人工止损或超预算）
)

func (s Status) valid() bool {
	switch s {
	case StatusDone, StatusPartial, StatusBlocked, StatusAborted:
		return true
	}
	return false
}

// Verdict 是编排层「想宣称」的结果。
//
// 刻意没有 EvidenceVerified 字段：证据到底核没核过由闸门判定，
// 宣称方无权置位。想加这个字段的人先想清楚——一旦它能由调用方传进来，
// 整套证据纪律就退化成修辞。
type Verdict struct {
	Status     Status       `json:"status"`
	Text       string       `json:"text"`             // 给人看的最终正文
	Reason     string       `json:"reason,omitempty"` // 非 done 时说明卡在哪
	Assertions []Conclusion `json:"assertions"`       // 要闭合的结论，逐条过闸门
}

// Decision 是对外唯一的结论载体。一次运行只产出一个。
type Decision struct {
	Status           Status   `json:"status"`
	CompletionReason string   `json:"completion_reason"`
	FinalText        string   `json:"final_text"`
	EvidenceVerified bool     `json:"evidence_verified"`      // 只由闸门结果赋值
	EvidenceRefs     []string `json:"evidence_refs"`          // 引用的事实 ID
	ClosedFacts      []string `json:"closed_facts,omitempty"` // 本轮真正闭合的事实
	MissingChecks    []string `json:"missing_checks,omitempty"`
}

const (
	// CodeBadStatus 状态字面量不在四态里。
	CodeBadStatus = "bad_status"
	// CodeEmptyText 结论正文为空——没有正文就不算结论。
	CodeEmptyText = "empty_text"
)

// Finalize 把「想宣称的结果」变成对外结论。
//
// 三条不变量：
//  1. 两阶段：先把每条断言过一遍 Admit，全过再逐条 Close。任何一条不过就整体不落，
//     账本保持原样——半截闭合比不闭合更危险（下次运行会以为已经关过了）。
//  2. EvidenceVerified 只在这里赋值，且只有「done + 至少一条断言 + 全部闭合成功」才为 true。
//     其余状态一律 false，并把原因塞进 MissingChecks。
//  3. done 不带任何断言 = 空口宣称，直接按 no_evidence 拒。
func (g *Graph) Finalize(v Verdict) (Decision, error) {
	d := Decision{
		Status:           v.Status,
		CompletionReason: strings.TrimSpace(v.Reason),
		FinalText:        strings.TrimSpace(v.Text),
	}

	if !v.Status.valid() {
		return d, gateErr(CodeBadStatus, "未知状态 %q（只认 done/partial/blocked/aborted）", v.Status)
	}
	if d.FinalText == "" {
		return d, gateErr(CodeEmptyText, "结论正文为空")
	}
	if v.Status == StatusDone && len(v.Assertions) == 0 {
		return d, gateErr(CodeNoEvidence, "状态 done 但一条断言都没给——没有闭合事实就不算完成")
	}

	// 阶段一：全部预检，不落任何状态。
	for i, c := range v.Assertions {
		if c.Level == "" {
			c.Level = LevelL1
		}
		if err := g.Admit(c); err != nil {
			d.MissingChecks = append(d.MissingChecks, err.Error())
			return d, err
		}
		v.Assertions[i] = c
	}

	// 阶段二：预检全过，逐条闭合。
	for _, c := range v.Assertions {
		if !c.Closed {
			d.MissingChecks = append(d.MissingChecks, "断言 "+c.Intent+" 未主张闭合，跳过")
			continue
		}
		if err := g.Close(c); err != nil {
			// 预检通过后仍失败只可能是并发改动或证据在两次读之间被换掉。
			d.MissingChecks = append(d.MissingChecks, err.Error())
			return d, err
		}
		d.ClosedFacts = append(d.ClosedFacts, c.Intent)
		for _, id := range c.FactIDs {
			d.EvidenceRefs = appendUnique(d.EvidenceRefs, id)
		}
	}

	// EvidenceVerified 只在这里赋值。
	if v.Status == StatusDone && len(d.ClosedFacts) > 0 {
		d.EvidenceVerified = true
	} else {
		d.EvidenceVerified = false
		if v.Status == StatusDone {
			d.MissingChecks = append(d.MissingChecks, "done 但没有断言主张闭合")
		} else if d.CompletionReason == "" {
			d.MissingChecks = append(d.MissingChecks, "状态 "+string(v.Status)+" 未说明原因")
		}
	}
	return d, nil
}

func appendUnique(dst []string, s string) []string {
	if s == "" {
		return dst
	}
	for _, x := range dst {
		if x == s {
			return dst
		}
	}
	return append(dst, s)
}
