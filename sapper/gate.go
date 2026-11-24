package sapper

import (
	"fmt"
	"sort"
	"strings"
)

// Proposal 是「提案」——planner / 人 / 上层 agent 想做的事。它跟 Intent 的区别是
// 提案没有授权：只有通过 Admit 才变成可执行的 frontier 项。这是把 ARTEX 原有的
// 自由规划降级成提案方的那一刀。
type Proposal struct {
	Desc       string   `json:"desc"`
	Summary    string   `json:"summary,omitempty"` // 兼容 ARTEX 的叫法，优先级低于 Desc
	Pre        []string `json:"pre,omitempty"`
	Produces   []string `json:"produces,omitempty"`
	Family     string   `json:"family,omitempty"`
	Gain       float64  `json:"gain,omitempty"`
	Cost       float64  `json:"cost,omitempty"`
	Hypothesis string   `json:"hypothesis,omitempty"`
	Expected   string   `json:"expected,omitempty"`
	AbandonIf  string   `json:"abandon_if,omitempty"`
	Origin     string   `json:"origin,omitempty"`
	Priority   int      `json:"priority,omitempty"` // 兼容 ARTEX 的 0-10 优先级，映射进 gain
	// Facts 允许提案时顺手声明「这条提案已经掌握的事实」，用于跨系统接入
	// （ARTEX 的 parent_ids 只给 id，没有内容；sapper 要求 pre 是已存在事实）。
	Facts []Fact `json:"facts,omitempty"`
}

// Verdict 是准入判决。Code 是机器可读的拒绝原因，UI 与日志都靠它分类。
type Verdict struct {
	Allow     bool     `json:"allow"`
	Code      string   `json:"code,omitempty"`
	Reason    string   `json:"reason,omitempty"`
	Score     float64  `json:"score,omitempty"`
	IntentID  string   `json:"intent_id,omitempty"`
	Missing   []string `json:"missing,omitempty"` // 未满足的前置事实
	Duplicate string   `json:"duplicate_of,omitempty"`
}

// 拒绝码。UI 侧按码给不同的操作建议，不要靠解析中文。
const (
	DenyEmpty        = "empty"
	DenyFamilyBanned = "family_banned"
	DenyDuplicate    = "duplicate"
	DenyPreMissing   = "pre_unsatisfied"
	DenyCommitment   = "commitment_missing"
	DenyKnown        = "already_known"
	DenyBudget       = "budget_exhausted"
	DenyBannedScope  = "out_of_scope"
)

var knownFamilies = map[string]bool{
	FamilyRecon: true, FamilyAuth: true, FamilyWeb: true,
	FamilyInj: true, FamilyPost: true, FamilyCred: true, FamilyPivot: true,
}

func normFamily(f string) string {
	f = strings.ToLower(strings.TrimSpace(f))
	if knownFamilies[f] {
		return f
	}
	return FamilyRecon
}

// requiresCommitment 判断某族是否必须给承诺三件套。侦察是探索性的，允许先看再说；
// 攻击/利用类动作必须写清「假设-期望观察-放弃条件」——否则就是瞎打。
func requiresCommitment(family string, p Policy) bool {
	if !p.RequireCommitment {
		return false
	}
	switch family {
	case FamilyWeb, FamilyInj, FamilyPost, FamilyPivot, FamilyCred, FamilyAuth:
		return true
	}
	return false
}

// Admit 是唯一的授权入口。返回允许时会真的把 intent 写进状态并置为 frontier。
func (s *State) Admit(p Proposal) (Verdict, *Intent) {
	desc := strings.TrimSpace(p.Desc)
	if desc == "" {
		desc = strings.TrimSpace(p.Summary)
	}
	if desc == "" {
		s.Counters.Denied++
		v := Verdict{Allow: false, Code: DenyEmpty, Reason: "提案没有描述"}
		s.addTrace(Trace{Event: "deny", Code: v.Code, Detail: v.Reason})
		return v, nil
	}
	family := normFamily(p.Family)
	// 提案可携带事实（跨系统接入时 parent 只剩 id）。先落事实再判前置。
	for _, f := range p.Facts {
		if f.Kind == "" {
			f.Kind = KindNote
		}
		if f.By == "" {
			f.By = "proposal"
		}
		f.Verified = true
		s.AddFact(f)
	}
	// 预算闸：到点即停，不写「未测=不存在」。
	if s.Policy.BudgetSteps > 0 && s.Step >= s.Policy.BudgetSteps {
		s.Counters.Denied++
		v := Verdict{Allow: false, Code: DenyBudget, Reason: fmt.Sprintf("步数预算 %d 已耗尽", s.Policy.BudgetSteps)}
		s.addTrace(Trace{Event: "deny", Code: v.Code, Detail: v.Reason})
		return v, nil
	}
	if s.Policy.BudgetCost > 0 && s.Spent >= s.Policy.BudgetCost {
		s.Counters.Denied++
		v := Verdict{Allow: false, Code: DenyBudget, Reason: fmt.Sprintf("成本预算 %.1f 已耗尽", s.Policy.BudgetCost)}
		s.addTrace(Trace{Event: "deny", Code: v.Code, Detail: v.Reason})
		return v, nil
	}
	// 族禁用：同一族连续三振后，本轮不再接受该族的任何提案。
	if until, ok := s.Bans[family]; ok && until > s.Epoch {
		s.Counters.Denied++
		v := Verdict{Allow: false, Code: DenyFamilyBanned, Reason: fmt.Sprintf("族 %s 已连续三振，禁用到第 %d 代重启", family, until)}
		s.addTrace(Trace{Event: "deny", Code: v.Code, Detail: v.Reason})
		return v, nil
	}
	// 前置事实必须全部存在——这是「禁止语义相似就执行」的硬闸。
	var missing []string
	for _, pre := range p.Pre {
		if s.FactByID(pre) == nil {
			missing = append(missing, pre)
		}
	}
	if len(missing) > 0 {
		s.Counters.Denied++
		v := Verdict{Allow: false, Code: DenyPreMissing, Missing: missing,
			Reason: "前置事实不存在：" + strings.Join(missing, ", ")}
		s.addTrace(Trace{Event: "deny", Code: v.Code, Detail: v.Reason})
		return v, nil
	}
	// 承诺三件套。
	if requiresCommitment(family, s.Policy) {
		var lack []string
		if strings.TrimSpace(p.Hypothesis) == "" {
			lack = append(lack, "hypothesis")
		}
		if strings.TrimSpace(p.Expected) == "" {
			lack = append(lack, "expected_observation")
		}
		if strings.TrimSpace(p.AbandonIf) == "" {
			lack = append(lack, "abandon_if")
		}
		if len(lack) > 0 {
			s.Counters.Denied++
			v := Verdict{Allow: false, Code: DenyCommitment,
				Reason: "攻击类提案缺少承诺三件套：" + strings.Join(lack, ", ")}
			s.addTrace(Trace{Event: "deny", Code: v.Code, Detail: v.Reason})
			return v, nil
		}
	}
	// 重复提案：同描述 + 同前置，在途（proposed/frontier/running）都算重复。
	fp := Fingerprint(desc, p.Pre)
	for _, id := range s.Order {
		it := s.Intents[id]
		if it == nil || it.Fingerprint != fp {
			continue
		}
		switch it.State {
		case StateProposed, StateFrontier, StateRunning:
			s.Counters.Denied++
			v := Verdict{Allow: false, Code: DenyDuplicate, Duplicate: it.ID,
				Reason: fmt.Sprintf("与在途意图 %s 重复（同描述+同前置）", it.ID)}
			s.addTrace(Trace{Event: "deny", Code: v.Code, Intent: it.ID, Detail: v.Reason})
			return v, nil
		}
	}
	// 产出键已存在 = 这条意图没有信息增益。
	for _, key := range p.Produces {
		for _, f := range s.Facts {
			if f.Data != nil && f.Data["key"] == key {
				s.Counters.Denied++
				v := Verdict{Allow: false, Code: DenyKnown, Reason: fmt.Sprintf("产出键 %s 已经是已知事实", key)}
				s.addTrace(Trace{Event: "deny", Code: v.Code, Detail: v.Reason})
				return v, nil
			}
		}
	}
	gain := p.Gain
	if gain <= 0 && p.Priority > 0 {
		gain = float64(p.Priority)
	}
	it := s.AddIntent(Intent{
		Desc: desc, Pre: p.Pre, Produces: p.Produces, Family: family,
		Gain: gain, Cost: p.Cost, Hypothesis: p.Hypothesis, Expected: p.Expected,
		AbandonIf: p.AbandonIf, Origin: p.Origin, Fingerprint: fp,
	})
	s.IntentByID(it.ID).State = StateFrontier
	it.State = StateFrontier
	s.Counters.Admitted++
	score := it.score()
	s.addTrace(Trace{Event: "admit", Intent: it.ID, Detail: desc})
	return Verdict{Allow: true, IntentID: it.ID, Score: score}, it
}

// score 是排队优先级：单位成本的信息增益，再给「族多样性」一点加成（在 Pick 里加）。
func (i *Intent) score() float64 {
	g, c := i.Gain, i.Cost
	if g <= 0 {
		g = 1
	}
	if c <= 0 {
		c = 1
	}
	return g / c
}

// Score 是 score 的导出版本：UI 与 CLI 也要按这个值排序/展示，不能各算一套。
func (i *Intent) Score() float64 { return i.score() }

// BlockedIntent 是「被挡住但没死」的意图：前置暂时不满足，等事实补齐就自动进队。
type BlockedIntent struct {
	Intent  *Intent  `json:"intent"`
	Missing []string `json:"missing,omitempty"`
	Reason  string   `json:"reason,omitempty"`
}

// FrontierReport 是 UI 的主视图。
type FrontierReport struct {
	Ready          []*Intent       `json:"ready"`
	Blocked        []BlockedIntent `json:"blocked"`
	BannedFamilies []string        `json:"banned_families,omitempty"`
	Running        []*Intent       `json:"running,omitempty"`
	Limit          int             `json:"limit"`
}

// Frontier 现算前沿：只放「前置事实已满足、且没被禁」的意图。每次调用都重算，
// 不做缓存——事实是唯一真相，缓存只会让 UI 和实际授权漂移。
func (s *State) Frontier(limit int) FrontierReport {
	if limit <= 0 {
		limit = 50
	}
	rep := FrontierReport{Limit: limit}
	for fam, until := range s.Bans {
		if until > s.Epoch {
			rep.BannedFamilies = append(rep.BannedFamilies, fam)
		}
	}
	sort.Strings(rep.BannedFamilies)
	for _, id := range s.Order {
		it := s.Intents[id]
		if it == nil {
			continue
		}
		switch it.State {
		case StateRunning:
			rep.Running = append(rep.Running, it)
			continue
		case StateDone, StateFailed, StateAbandoned:
			continue
		}
		if until, ok := s.Bans[it.Family]; ok && until > s.Epoch {
			rep.Blocked = append(rep.Blocked, BlockedIntent{Intent: it, Reason: "族被禁用"})
			continue
		}
		var missing []string
		for _, pre := range it.Pre {
			if s.FactByID(pre) == nil {
				missing = append(missing, pre)
			}
		}
		if len(missing) > 0 {
			rep.Blocked = append(rep.Blocked, BlockedIntent{Intent: it, Missing: missing, Reason: "前置事实未满足"})
			continue
		}
		rep.Ready = append(rep.Ready, it)
	}
	sort.SliceStable(rep.Ready, func(i, j int) bool {
		if rep.Ready[i].score() == rep.Ready[j].score() {
			return rep.Ready[i].ID < rep.Ready[j].ID
		}
		return rep.Ready[i].score() > rep.Ready[j].score()
	})
	if len(rep.Ready) > limit {
		rep.Ready = rep.Ready[:limit]
	}
	return rep
}

// Pick 选下一批要执行的前沿项：按分数降序，但同族不连续超过 2 条（族多样性，
// 避免一头扎进同一种打法直到三振）。
func (s *State) Pick(n int) []*Intent {
	if n <= 0 {
		n = s.Policy.MaxIntentsPerRound
	}
	if n <= 0 {
		n = 1
	}
	rep := s.Frontier(200)
	var out []*Intent
	perFamily := map[string]int{}
	for _, it := range rep.Ready {
		if perFamily[it.Family] >= 2 {
			continue
		}
		perFamily[it.Family]++
		out = append(out, it)
		if len(out) >= n {
			break
		}
	}
	// 族多样性过滤太严时补位，保证不会因为只有一族可选而卡住。
	if len(out) == 0 && len(rep.Ready) > 0 {
		out = append(out, rep.Ready[0])
	}
	return out
}
