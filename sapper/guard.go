package sapper

import (
	"fmt"
	"sort"
	"strings"
)

// Observation 是一次执行的归一化结果。注意 Outcome 不采信执行者的自述：
// 「成功」必须伴随新事实，否则按 no_progress 记账（调研 P0：推进判据）。
type Observation struct {
	Outcome string  `json:"outcome"` // success|failure|blocked|false_claim
	Detail  string  `json:"detail,omitempty"`
	Facts   []Fact  `json:"facts,omitempty"`
	Cost    float64 `json:"cost,omitempty"`
	// Claim 非空时，Tick 会先跑验证阶梯；四关不过就按 false_claim 记账。
	Claim *Claim `json:"claim,omitempty"`
}

// GuardDecision 是守卫的判决，直接驱动升级阶梯。
type GuardDecision struct {
	IntentID     string `json:"intent_id"`
	Outcome      string `json:"outcome"`
	Strikes      int    `json:"strikes"`
	MaxStrikes   int    `json:"max_strikes"`
	NovelFacts   int    `json:"novel_facts"`
	Abandoned    bool   `json:"abandoned"`
	FamilyBanned bool   `json:"family_banned"`
	NeedRestart  bool   `json:"need_restart"`
	StallStreak  int    `json:"stall_streak"`
	Advice       string `json:"advice,omitempty"`
}

// errorf 是内部小工具，避免每处都写 fmt.Errorf。
func errorf(format string, a ...any) error { return fmt.Errorf(format, a...) }

// Observe 记账一次执行。返回的判决就是「下一步该怎么办」。
func (s *State) Observe(intentID string, o Observation) GuardDecision {
	d := GuardDecision{IntentID: intentID, MaxStrikes: s.Policy.MaxStrikes}
	it := s.IntentByID(intentID)
	if it == nil {
		d.Advice = "意图不存在，忽略该次观察"
		return d
	}
	d.Outcome = o.Outcome
	if o.Cost > 0 {
		s.Spent += o.Cost
	}
	// 执行回来的意图先回到前沿：失败/阻塞/误报都不是终态，下一轮要能重新被选中
	// （三振出局在下面处理）。忘了这一步会让意图永远卡在 running，前沿凭空消失。
	if it.State == StateRunning {
		it.State = StateFrontier
	}
	// 事实先落盘：哪怕这次动作失败，观察到的内容也是资产。
	novel := 0
	for _, f := range o.Facts {
		if f.Kind == "" {
			f.Kind = KindNote
		}
		if f.By == "" {
			f.By = intentID
		}
		if _, isNew := s.AddFact(f); isNew {
			novel++
		}
	}
	d.NovelFacts = novel
	s.Counters.Steps++
	s.Step++

	// 推进判据：自称成功但没产出新事实 = 没推进。
	outcome := strings.ToLower(strings.TrimSpace(o.Outcome))
	if outcome == "" {
		outcome = OutcomeSuccess
	}
	if outcome == OutcomeSuccess && novel == 0 {
		outcome = OutcomeNoProgress
	}
	d.Outcome = outcome

	switch outcome {
	case OutcomeSuccess:
		it.Strikes = 0
		it.State = StateDone
		s.Counters.ProgressSteps++
		it.Reason = ""
		s.Counters.StallStreak = 0
	case OutcomeNoProgress:
		s.Counters.NoProgress++
		s.Counters.StallStreak++
		it.Strikes++
		it.Reason = "本轮没有产出新事实"
	case OutcomeBlocked:
		// 被挡住（权限/环境/拦截）不算能力不足，不给族禁用，但记一振逼换角度。
		s.Counters.StallStreak++
		it.Strikes++
		it.Reason = "执行被阻塞：" + strings.TrimSpace(o.Detail)
	case OutcomeFalseClaim:
		// 误报是最重的一档：自证通过但证据不过关。
		s.Counters.FalseClaims++
		s.Counters.StallStreak += 2
		it.Strikes += 2
		it.Reason = "验证未通过：主张不成立"
		s.addTrace(Trace{Event: "verify", Intent: it.ID, Code: "false_claim", Detail: o.Detail})
	default:
		// 未知结果按失败处理，但只记一振。
		s.Counters.StallStreak++
		it.Strikes++
		it.Reason = "执行失败：" + strings.TrimSpace(o.Detail)
	}
	it.Updated = now()

	// 三振出局 + 族禁用。族禁用的意义是：同一族连续失败说明路子不对，
	// 换族比换工具更值钱。
	if it.Strikes >= s.Policy.MaxStrikes && it.State != StateDone {
		it.State = StateAbandoned
		d.Abandoned = true
		until := s.Epoch + s.Policy.FamilyBanRounds
		if until <= s.Epoch {
			until = s.Epoch + 1
		}
		if cur, ok := s.Bans[it.Family]; !ok || until > cur {
			s.Bans[it.Family] = until
		}
		s.Counters.FamilyBans++
		s.Counters.PerFamily[it.Family]++
		d.FamilyBanned = true
		s.addTrace(Trace{Event: "ban", Intent: it.ID, Code: "three_strikes",
			Detail: fmt.Sprintf("族 %s 连续 %d 振，禁用到第 %d 代", it.Family, it.Strikes, until)})
	}

	// 停滞守卫：连续 N 步没有新事实 → 请求重启（保留事实、丢对话史）。
	if s.Policy.StallThreshold > 0 && s.Counters.StallStreak >= s.Policy.StallThreshold {
		d.NeedRestart = true
	}
	d.Strikes = it.Strikes
	d.StallStreak = s.Counters.StallStreak
	d.Advice = escalate(it, outcome, s.Policy)
	s.addTrace(Trace{Event: "observe", Intent: it.ID, Code: outcome,
		Detail: fmt.Sprintf("strikes=%d novel=%d", it.Strikes, novel)})
	return d
}

// escalate 是升级阶梯：一振换角度、二振换工具/换族、三振判榨干。
func escalate(it *Intent, outcome string, p Policy) string {
	switch {
	case it.Strikes <= 0:
		return "有效推进，沿这条事实链继续"
	case it.Strikes == 1:
		switch outcome {
		case OutcomeBlocked:
			return "第 1 振（阻塞）：换入口/换凭证/换协议层，别重复同一请求"
		case OutcomeFalseClaim:
			return "第 1 振（误报）：补证据到 artifact 级，否则降级为观察事实"
		default:
			return "第 1 振：换角度——同目标换参数/换路径/换 payload 位置"
		}
	case it.Strikes == 2:
		return "第 2 振：换工具或换战术族，禁止第三次用同一手法"
	default:
		return fmt.Sprintf("第 %d 振：该族已判面榨干，转入其他族；重启后再评估", it.Strikes)
	}
}

// RestartResult 汇报重启保留了什么、丢了什么。
type RestartResult struct {
	Epoch        int      `json:"epoch"`
	Reason       string   `json:"reason"`
	FactsKept    int      `json:"facts_kept"`
	IntentsKept  int      `json:"intents_kept"`
	BansCleared  []string `json:"bans_cleared,omitempty"`
	FrontierSize int      `json:"frontier_size"`
	Cleared      []string `json:"cleared,omitempty"`
}

// Restart 是重启原语（调研 P1）。XBOW 每 80 步重启一次，靠的是外部化状态：
// 事实与负面样本留在盘上，对话史丢弃。这里实现同一件事。
func (s *State) Restart(reason string) RestartResult {
	s.Epoch++
	res := RestartResult{Epoch: s.Epoch, Reason: reason}
	for fam := range s.Bans {
		res.BansCleared = append(res.BansCleared, fam)
	}
	sort.Strings(res.BansCleared)
	s.Bans = map[string]int{}
	res.FactsKept = len(s.Facts)
	res.IntentsKept = len(s.Intents)
	// 在途/被阻塞的意图回到前沿（它们的前置事实还在）；已放弃的不复活——
	// 三振是证据，重启不能洗掉它。
	for _, id := range s.Order {
		it := s.Intents[id]
		if it == nil {
			continue
		}
		if it.State == StateRunning || it.State == StateBlocked {
			it.State = StateFrontier
			res.Cleared = append(res.Cleared, id)
		}
	}
	s.Counters.StallStreak = 0
	s.Counters.Restarts++
	res.FrontierSize = len(s.Frontier(500).Ready)
	s.addTrace(Trace{Event: "restart", Detail: reason})
	return res
}

// Convergence 是收敛判据（调研 §7）：前沿抽干 + 关键类别各自达到 N 条独立证据。
// 预算耗尽与真收敛必须分开写——否则报告里就会出现「没测 = 不存在」。
type Convergence struct {
	Converged     bool           `json:"converged"`
	FrontierEmpty bool           `json:"frontier_empty"`
	Running       int            `json:"running"`
	BudgetSpent   int            `json:"budget_spent"`
	BudgetTotal   int            `json:"budget_total"`
	BudgetLeft    int            `json:"budget_left"`
	CoverageN     int            `json:"coverage_n"`
	Coverage      map[string]int `json:"coverage"`
	Covered       []string       `json:"covered,omitempty"`
	Untested      []string       `json:"untested,omitempty"`
	Reason        string         `json:"reason"`
}

// Converge 计算当前是否该收工。classes 是要覆盖的类别（如 sqli/rce/idor/upload）。
func (s *State) Converge(classes []string) Convergence {
	rep := s.Frontier(1)
	left := 0
	if s.Policy.BudgetSteps > 0 {
		left = s.Policy.BudgetSteps - s.Step
		if left < 0 {
			left = 0
		}
	}
	c := Convergence{
		FrontierEmpty: len(rep.Ready) == 0,
		Running:       len(rep.Running),
		BudgetSpent:   s.Step,
		BudgetTotal:   s.Policy.BudgetSteps,
		BudgetLeft:    left,
		CoverageN:     s.Policy.CoverageN,
		Coverage:      map[string]int{},
	}
	for _, k := range classes {
		n := len(s.Counters.CoverageSeen[k])
		c.Coverage[k] = n
		if n >= s.Policy.CoverageN {
			c.Covered = append(c.Covered, k)
		} else {
			c.Untested = append(c.Untested, fmt.Sprintf("%s(%d/%d)", k, n, s.Policy.CoverageN))
		}
	}
	sort.Strings(c.Covered)
	budgetOut := s.Policy.BudgetSteps > 0 && left == 0
	switch {
	case c.FrontierEmpty && c.Running > 0:
		c.Reason = "前沿已空但仍有在跑的执行"
	case c.FrontierEmpty && len(c.Untested) == 0 && len(classes) > 0:
		c.Converged = true
		c.Reason = "前沿抽干且覆盖达标"
	case c.FrontierEmpty && len(classes) == 0:
		c.Converged = true
		c.Reason = "前沿抽干（未声明覆盖类别）"
	case budgetOut:
		c.Reason = "预算耗尽（未测项留在 untested，不得写成不存在）"
	case c.FrontierEmpty:
		c.Reason = "前沿抽干但覆盖未达标：" + strings.Join(c.Untested, ", ")
	default:
		c.Reason = "仍有可执行前沿"
	}
	return c
}

// MarkCoverage 记录一条独立证据轴。同一份证据重复贴不会加分——N=4 说的是
// 四种不同来源的证据（独立复现/不同入口/不同账号/不同时间窗口）。
func (s *State) MarkCoverage(axis, evidence string) int {
	axis = strings.TrimSpace(strings.ToLower(axis))
	if axis == "" {
		return 0
	}
	if s.Counters.CoverageSeen == nil {
		s.Counters.CoverageSeen = map[string][]string{}
	}
	if s.Counters.Coverage == nil {
		s.Counters.Coverage = map[string]int{}
	}
	h := shortHash(evidence)
	if evidence == "" {
		h = shortHash(axis)
	}
	for _, seen := range s.Counters.CoverageSeen[axis] {
		if seen == h {
			s.Counters.Coverage[axis] = len(s.Counters.CoverageSeen[axis])
			return len(s.Counters.CoverageSeen[axis])
		}
	}
	s.Counters.CoverageSeen[axis] = append(s.Counters.CoverageSeen[axis], h)
	s.Counters.Coverage[axis] = len(s.Counters.CoverageSeen[axis])
	return len(s.Counters.CoverageSeen[axis])
}
