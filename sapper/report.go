package sapper

import (
	"fmt"
	"sort"
	"strings"
)

// Markdown 把一张事实图导成可提交的报告骨架。
//
// 交付红线在这里落成硬约束：没测的面进「未测」小节，绝不写成「不存在」；
// 数字全部来自 Counters，能逐条 grep 回 trace。
func (s *State) Markdown() string {
	var b strings.Builder
	m := s.Metrics()
	fmt.Fprintf(&b, "# 交战报告 · %s\n\n", s.Scope)
	if s.Goal != "" {
		fmt.Fprintf(&b, "**目标**：%s\n\n", s.Goal)
	}
	fmt.Fprintf(&b, "**代数**：第 %d 代（重启 %d 次） · **步数**：%d/%d · **事实**：%d · **意图**：%d\n\n",
		s.Epoch, s.Counters.Restarts, s.Step, s.Policy.BudgetSteps, m.Facts, m.Intents)

	b.WriteString("## 控制面指标\n\n")
	b.WriteString("| 指标 | 值 |\n|---|---|\n")
	fmt.Fprintf(&b, "| 新事实率 | %.0f%%（%d/%d 次观察） |\n", m.NoveltyRate*100, m.NovelFacts, s.Counters.Observations)
	fmt.Fprintf(&b, "| 重复率 | %.0f%% |\n", m.DuplicateRate*100)
	fmt.Fprintf(&b, "| 停滞率 | %.0f%% |\n", m.StallRate*100)
	fmt.Fprintf(&b, "| 误报率 | %.0f%%（%d/%d 次验证） |\n", m.FalseClaimRate*100, m.FalseClaims, m.VerifyCalls)
	fmt.Fprintf(&b, "| 承诺完整率 | %.0f%% |\n", m.CommitmentRate*100)
	fmt.Fprintf(&b, "| 每语义事实数 | %.2f |\n", m.FactsPerIntent)
	fmt.Fprintf(&b, "| 健康分 | %.0f/100 |\n\n", m.Health)

	b.WriteString("## 已确认事实\n\n")
	facts := make([]*Fact, 0, len(s.Facts))
	for _, f := range s.Facts {
		facts = append(facts, f)
	}
	sort.Slice(facts, func(i, j int) bool {
		if facts[i].Kind == facts[j].Kind {
			return facts[i].ID < facts[j].ID
		}
		return facts[i].Kind < facts[j].Kind
	})
	if len(facts) == 0 {
		b.WriteString("_暂无_\n\n")
	} else {
		b.WriteString("| ID | 种类 | 内容 | 证据 | 已验证 |\n|---|---|---|---|---|\n")
		for _, f := range facts {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", f.ID, f.Kind,
				escapeCell(factTitle(f)), escapeCell(truncate(f.Evidence, 60)), mark(f.Verified))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 意图与结局\n\n")
	if len(s.Order) == 0 {
		b.WriteString("_暂无_\n\n")
	} else {
		b.WriteString("| ID | 族 | 摘要 | 状态 | 三振 | 承诺 |\n|---|---|---|---|---|---|\n")
		for _, id := range s.Order {
			it := s.Intents[id]
			if it == nil {
				continue
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %d | %s |\n", it.ID, it.Family,
				escapeCell(truncate(it.Desc, 70)), it.State, it.Strikes, mark(hasCommitment(it)))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 族级战果（哪些面已榨干）\n\n")
	fams := s.FamilyReports()
	if len(fams) == 0 {
		b.WriteString("_暂无_\n\n")
	} else {
		b.WriteString("| 族 | 意图 | 完成 | 放弃 | 累计三振 | 状态 |\n|---|---|---|---|---|---|\n")
		for _, f := range fams {
			fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %s |\n", f.Family, f.Intents, f.Done, f.Abandoned, f.Strikes,
				pick(f.Banned, "已禁用", "可继续"))
		}
		b.WriteString("\n")
	}

	conv := s.Converge(s.CoverageClasses())
	b.WriteString("## 收敛判定\n\n")
	fmt.Fprintf(&b, "- 前沿：%s（在跑 %d）\n", pick(conv.FrontierEmpty, "已抽干", fmt.Sprintf("剩 %d 条可执行", len(s.Frontier(500).Ready))), conv.Running)
	fmt.Fprintf(&b, "- 预算：%d/%d\n", conv.BudgetSpent, conv.BudgetTotal)
	fmt.Fprintf(&b, "- 结论：%s\n", conv.Reason)
	if len(conv.Covered) > 0 {
		fmt.Fprintf(&b, "- 达标类别：%s\n", strings.Join(conv.Covered, ", "))
	}
	b.WriteString("\n")

	b.WriteString("## 未测（不得写成「不存在」）\n\n")
	if len(conv.Untested) == 0 {
		b.WriteString("_无未达标类别_\n\n")
	} else {
		for _, u := range conv.Untested {
			fmt.Fprintf(&b, "- %s\n", u)
		}
		b.WriteString("\n")
	}

	b.WriteString("## 控制面流水（尾部）\n\n```\n")
	tail := s.Trace
	if len(tail) > 40 {
		tail = tail[len(tail)-40:]
	}
	for _, t := range tail {
		fmt.Fprintf(&b, "%s [%s] step=%d intent=%s code=%s %s\n", t.TS, t.Event, t.Step, t.Intent, t.Code, t.Detail)
	}
	b.WriteString("```\n")
	return b.String()
}

// CoverageClasses 返回声明过的覆盖轴（没有显式声明时用已见轴）。
func (s *State) CoverageClasses() []string {
	seen := map[string]bool{}
	var out []string
	for k := range s.Counters.CoverageSeen {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for k := range s.Counters.Coverage {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func factTitle(f *Fact) string {
	if f.Title != "" {
		return f.Title
	}
	if f.Data != nil {
		if v, ok := f.Data["title"]; ok && v != "" {
			return v
		}
		if v, ok := f.Data["key"]; ok && v != "" {
			return v
		}
	}
	return f.Kind + " " + f.ID
}

func hasCommitment(i *Intent) bool {
	return strings.TrimSpace(i.Hypothesis) != "" && strings.TrimSpace(i.Expected) != "" && strings.TrimSpace(i.AbandonIf) != ""
}

func mark(b bool) string {
	if b {
		return "✓"
	}
	return "—"
}

func escapeCell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ")
}
