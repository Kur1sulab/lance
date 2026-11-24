package sapper

import (
	"fmt"
	"sort"
	"strings"
)

// Metrics 是控制面的仪表盘。都是「对已发生事实的算术」，没有模型参与，
// 因此可以逐条 grep 回原始 trace —— 这是交付红线里「数字必可回源」的要求。
type Metrics struct {
	Steps          int `json:"steps"`
	Facts          int `json:"facts"`
	Intents        int `json:"intents"`
	Admitted       int `json:"admitted"`
	Denied         int `json:"denied"`
	NovelFacts     int `json:"novel_facts"`
	DuplicateFacts int `json:"duplicate_facts"`
	NoProgress     int `json:"no_progress"`
	ProgressSteps  int `json:"progress_steps"`
	FalseClaims    int `json:"false_claims"`
	VerifyCalls    int `json:"verify_calls"`
	VerifyPassed   int `json:"verify_passed"`
	Restarts       int `json:"restarts"`
	FamilyBans     int `json:"family_bans"`

	// 比率（0..1）。分母为 0 时给 0，不给 NaN。
	NoveltyRate    float64 `json:"novelty_rate"`
	DuplicateRate  float64 `json:"duplicate_rate"`
	StallRate      float64 `json:"stall_rate"`
	FalseClaimRate float64 `json:"false_claim_rate"`
	VerifyPassRate float64 `json:"verify_pass_rate"`
	CommitmentRate float64 `json:"commitment_rate"`
	FactsPerIntent float64 `json:"facts_per_intent"`

	// 健康分：0..100。它不是能力指标，只是给 UI 一个一眼可读的体检结果。
	Health float64 `json:"health"`

	FrontierReady   int            `json:"frontier_ready"`
	FrontierBlocked int            `json:"frontier_blocked"`
	BannedFamilies  []string       `json:"banned_families,omitempty"`
	PerFamily       map[string]int `json:"per_family,omitempty"`
	Coverage        map[string]int `json:"coverage,omitempty"`
	CoverageN       int            `json:"coverage_n"`
}

func ratio(a, b int) float64 {
	if b <= 0 {
		return 0
	}
	return float64(a) / float64(b)
}

// Metrics 现算全部指标。
func (s *State) Metrics() Metrics {
	c := s.Counters
	m := Metrics{
		Steps: s.Step, Facts: len(s.Facts), Intents: len(s.Intents),
		Admitted: c.Admitted, Denied: c.Denied,
		NovelFacts: c.NovelFacts, DuplicateFacts: c.DuplicateFacts,
		NoProgress: c.NoProgress, ProgressSteps: c.ProgressSteps, FalseClaims: c.FalseClaims,
		VerifyCalls: c.VerifyCalls, VerifyPassed: c.VerifyPassed,
		Restarts: c.Restarts, FamilyBans: c.FamilyBans,
		NoveltyRate:    ratio(c.NovelFacts, c.Observations),
		DuplicateRate:  ratio(c.DuplicateFacts, c.Observations),
		StallRate:      ratio(c.Steps-c.ProgressSteps, c.Steps),
		FalseClaimRate: ratio(c.FalseClaims, c.VerifyCalls),
		VerifyPassRate: ratio(c.VerifyPassed, c.VerifyCalls),
		FactsPerIntent: ratio(len(s.Facts), len(s.Intents)),
		CoverageN:      s.Policy.CoverageN,
	}
	commit := 0
	for _, it := range s.Intents {
		if strings.TrimSpace(it.Hypothesis) != "" && strings.TrimSpace(it.Expected) != "" && strings.TrimSpace(it.AbandonIf) != "" {
			commit++
		}
	}
	m.CommitmentRate = ratio(commit, len(s.Intents))
	rep := s.Frontier(500)
	m.FrontierReady = len(rep.Ready)
	m.FrontierBlocked = len(rep.Blocked)
	m.BannedFamilies = rep.BannedFamilies
	m.PerFamily = c.PerFamily
	m.Coverage = s.coverageSnapshot()

	// 健康分：新事实与验证通过是加分，停滞与误报是减分。
	score := 100.0
	score -= 45 * m.StallRate
	score -= 55 * m.FalseClaimRate
	score -= 20 * m.DuplicateRate
	if m.FrontierReady == 0 && m.Intents > 0 {
		score -= 10
	}
	if score < 0 {
		score = 0
	}
	m.Health = score
	return m
}

func (s *State) coverageSnapshot() map[string]int {
	out := map[string]int{}
	for k, v := range s.Counters.CoverageSeen {
		out[k] = len(v)
	}
	for k, v := range s.Counters.Coverage {
		if _, ok := out[k]; !ok {
			out[k] = v
		}
	}
	return out
}

// StatusLine 给 CLI 一行摘要，方便 `lance sapper status` 直接看。
func (s *State) StatusLine() string {
	m := s.Metrics()
	return fmt.Sprintf("epoch=%d step=%d facts=%d intents=%d ready=%d blocked=%d novel=%.0f%% stall=%.0f%% fp=%.0f%% health=%.0f",
		s.Epoch, s.Step, m.Facts, m.Intents, m.FrontierReady, m.FrontierBlocked,
		m.NoveltyRate*100, m.StallRate*100, m.FalseClaimRate*100, m.Health)
}

// FamilyReport 按族汇总战果与三振，用于报告里的「哪些面已榨干、哪些没测」。
type FamilyReport struct {
	Family    string   `json:"family"`
	Intents   int      `json:"intents"`
	Done      int      `json:"done"`
	Abandoned int      `json:"abandoned"`
	Strikes   int      `json:"strikes"`
	Banned    bool     `json:"banned"`
	Facts     int      `json:"facts"`
	SampleITs []string `json:"sample,omitempty"`
}

// FamilyReports 返回按族分组的证据表。
func (s *State) FamilyReports() []FamilyReport {
	byFam := map[string]*FamilyReport{}
	for _, id := range s.Order {
		it := s.Intents[id]
		if it == nil {
			continue
		}
		r := byFam[it.Family]
		if r == nil {
			r = &FamilyReport{Family: it.Family}
			byFam[it.Family] = r
		}
		r.Intents++
		r.Strikes += it.Strikes
		switch it.State {
		case StateDone:
			r.Done++
		case StateAbandoned:
			r.Abandoned++
		}
		if len(r.SampleITs) < 3 {
			r.SampleITs = append(r.SampleITs, it.ID)
		}
	}
	for _, f := range s.Facts {
		if fam := familyOfFact(f); fam != "" {
			if r := byFam[fam]; r != nil {
				r.Facts++
			}
		}
	}
	out := make([]FamilyReport, 0, len(byFam))
	for fam, r := range byFam {
		if until, ok := s.Bans[fam]; ok && until > s.Epoch {
			r.Banned = true
		}
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Family < out[j].Family })
	return out
}

// familyOfFact 从事实数据里推族（按 kind 粗分），只用于报告的归类。
func familyOfFact(f *Fact) string {
	switch f.Kind {
	case KindCred:
		return FamilyCred
	case KindVuln, KindFinding:
		if f.Data != nil {
			switch strings.ToLower(f.Data["family"]) {
			case FamilyInj:
				return FamilyInj
			case FamilyAuth:
				return FamilyAuth
			case FamilyPost:
				return FamilyPost
			}
		}
		return FamilyWeb
	}
	return ""
}
