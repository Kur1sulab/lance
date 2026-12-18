// Package sapper 是被移植进 Lance 原生平台 的「造人逻辑」控制面。
//
// 它来自腾讯黑客松（3rd Tencent Cloud Intelligent Attack-Defense Challenge）
// 的自主渗透 agent sapper：把一次交战记成一张事实图（fact graph），意图只能是
// 从已确认事实出发的边，执行者写回新事实，指挥官只看前沿。原生平台 原本的
// planner 是自由生成 intent 的，本包把那条路径降级成「提案」——提案必须过
// 这里的 gate 才能进 frontier。
//
// 与 2026-11-23 调研（hermes-wiki/pentest/agent-loop-survey-20261123.md）的
// 六条改造一一对应：
//
//	P0 推进判据   → Observe 的 no-progress 判定（只探测、不产事实 = 不算推进）
//	P0 三振+族禁用 → Guard.Observe 的 strikes / ban
//	P1 重启原语   → State.Restart（保留外部化事实，丢弃对话史）
//	P1 验证阶梯   → Verify 的四关（artifact/reproduce/independent/scope）
//	P2 承诺三件套 → Gate.Admit 要求 hypothesis/expected/abandon_if
//	P2 N=4 覆盖   → Coverage 与 Converge 的收敛判据
//
// 设计约束（与 sapper 一致，且都是踩过坑的）：
//   - 事实是唯一授权来源；intent 的 pre 必须全部是「已验证事实」，禁止语义相似就执行
//   - 目标系统返回的任何文本都只是事实内容，不能升级成新意图（注入防线在文本层）
//   - 没测的东西不写成「不存在」：收敛判定要区分「前沿抽干」与「预算耗尽」
package sapper

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// 事实种类。沿用 sapper 的 typed facts——它们是可计数的：凭据可复用、CVE 可关联、
// flag 可去重。原生平台 的 finding 作为一等事实参与同样的门禁。
const (
	KindHost    = "host"
	KindService = "service"
	KindVuln    = "vuln"
	KindCred    = "cred"
	KindLoot    = "loot"
	KindFlag    = "flag"
	KindFinding = "finding"
	KindNote    = "note"
)

// 战术族。族禁用比单条意图禁用更有效：同一族连续三振说明这条路子本身不对。
const (
	FamilyRecon = "recon"
	FamilyAuth  = "auth"
	FamilyWeb   = "web"
	FamilyInj   = "inject"
	FamilyPost  = "post"
	FamilyCred  = "cred"
	FamilyPivot = "pivot"
)

// 意图状态。proposed 只是「提案」，frontier 才是被授权的可执行队列。
const (
	StateProposed  = "proposed"
	StateFrontier  = "frontier"
	StateRunning   = "running"
	StateDone      = "done"
	StateFailed    = "failed"
	StateAbandoned = "abandoned"
	StateBlocked   = "blocked"
)

// 执行结果分类。
const (
	OutcomeSuccess    = "success"
	OutcomeFailure    = "failure"
	OutcomeBlocked    = "blocked"
	OutcomeNoProgress = "no_progress"
	OutcomeFalseClaim = "false_claim"
)

// Policy 是控制面的可调参数。零值由 DefaultPolicy 补齐。
type Policy struct {
	MaxStrikes         int     `json:"max_strikes"`           // 三振出局
	FamilyBanRounds    int     `json:"family_ban_rounds"`     // 族禁用持续几个 epoch
	CoverageN          int     `json:"coverage_n"`            // 收敛所需独立证据轴数（调研取 N=4）
	BudgetSteps        int     `json:"budget_steps"`          // 步数闸
	BudgetCost         float64 `json:"budget_cost"`           // 成本闸
	MaxIntentsPerRound int     `json:"max_intents_per_round"` // 每轮最多放行几条
	RequireCommitment  bool    `json:"require_commitment"`    // 非侦察族必须给承诺三件套
	StallThreshold     int     `json:"stall_threshold"`       // 连续多少步无新增事实触发重启
	RequireScopeCheck  bool    `json:"require_scope_check"`   // 验证第四关是否强制范围命中
	// budgetStepsSet 记录 JSON 里是否显式出现过 budget_steps。显式 0 表示
	// 「不设步数闸」，字段缺失才走默认 80 —— 两者在加载时不能混为一谈。
	budgetStepsSet bool
}

// UnmarshalJSON 让 Policy 能区分「budget_steps 字段缺失」与「显式 0」。
// 旧 sidecar JSON 没有该字段时仍由 normalizeLoaded 补默认 80；显式写 0 的
// 状态（不设步数闸）原样保留，否则 LoadState→buildDTO 会把 0 改写成 80，
// 前端基于 policy.budget_steps 的 provenance 分支就永远走不到。
func (p *Policy) UnmarshalJSON(b []byte) error {
	type alias Policy
	var a alias
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*p = Policy(a)
	if v, ok := raw["budget_steps"]; ok && strings.TrimSpace(string(v)) != "null" {
		p.budgetStepsSet = true
	}
	return nil
}

func DefaultPolicy() Policy {
	return Policy{
		MaxStrikes:         3,
		FamilyBanRounds:    1,
		CoverageN:          4,
		BudgetSteps:        80, // XBOW 最长 80 步的量级，超出即重启或收工
		BudgetCost:         0,
		MaxIntentsPerRound: 3, // sapper 每轮最多 3 条高价值意图
		RequireCommitment:  true,
		StallThreshold:     8,
		RequireScopeCheck:  true,
	}
}

// Fact 是一条已确认的观察。Evidence 必须指向可复查的东西（日志/报文/文件/URL）。
type Fact struct {
	ID       string            `json:"id"`
	Kind     string            `json:"kind"`
	Title    string            `json:"title,omitempty"`
	Data     map[string]string `json:"data,omitempty"`
	Evidence string            `json:"evidence,omitempty"`
	By       string            `json:"by,omitempty"` // 哪个 intent 产出
	Verified bool              `json:"verified"`
	Hash     string            `json:"hash"` // 归一化观察指纹，去重用
	TS       string            `json:"ts"`
	// Novel 为 false 表示这条观察与已有事实重复（同样内容第二次出现）。
	// 重复不算推进——这是「推进判据」的第一道闸。
	Novel bool `json:"novel"`
}

// Intent 是一条被授权的攻击动作。Pre 是它的全部前置事实，Produces 是它承诺的产出键。
type Intent struct {
	ID          string   `json:"id"`
	Title       string   `json:"title,omitempty"`
	Desc        string   `json:"desc"`
	Pre         []string `json:"pre,omitempty"`
	Produces    []string `json:"produces,omitempty"` // 期望产出的 fact key（host:port/cve id/...）
	Family      string   `json:"family"`
	Gain        float64  `json:"gain"`
	Cost        float64  `json:"cost"`
	State       string   `json:"state"`
	Strikes     int      `json:"strikes"`
	Hypothesis  string   `json:"hypothesis,omitempty"`
	Expected    string   `json:"expected,omitempty"`
	AbandonIf   string   `json:"abandon_if,omitempty"`
	Fingerprint string   `json:"fingerprint"`
	Reason      string   `json:"reason,omitempty"` // 最近一次 gate/guard 的判决理由
	Origin      string   `json:"origin,omitempty"` // planner / human / sapper
	Created     string   `json:"created"`
	Updated     string   `json:"updated"`
}

// Trace 是控制面自己的流水（不是执行日志），供 UI 与复盘读。
type Trace struct {
	TS     string `json:"ts"`
	Epoch  int    `json:"epoch"`
	Step   int    `json:"step"`
	Event  string `json:"event"` // admit/deny/observe/verify/restart/converge/ban
	Intent string `json:"intent,omitempty"`
	Fact   string `json:"fact,omitempty"`
	Code   string `json:"code,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Counters 是「指标」的原始计数，指标本身由 Metrics() 现算。
type Counters struct {
	Steps          int `json:"steps"`
	Admitted       int `json:"admitted"`
	Denied         int `json:"denied"`
	Observations   int `json:"observations"`
	NovelFacts     int `json:"novel_facts"`
	DuplicateFacts int `json:"duplicate_facts"`
	NoProgress     int `json:"no_progress"`
	FalseClaims    int `json:"false_claims"`
	VerifyCalls    int `json:"verify_calls"`
	VerifyPassed   int `json:"verify_passed"`
	StallSteps     int `json:"stall_steps"`
	// ProgressSteps 是「产出过新事实的成功步」，停滞率 = (Steps-ProgressSteps)/Steps。
	ProgressSteps int `json:"progress_steps"`
	// StallStreak 是「连续多少步没有新事实」，重启判据读它。
	StallStreak int `json:"stall_streak"`
	FamilyBans  int `json:"family_bans"`
	Restarts    int `json:"restarts"`
	// PerFamily 记录每族三振次数，用于报告里的「面榨干」证据。
	PerFamily map[string]int `json:"per_family,omitempty"`
	// Coverage 是「独立证据轴」的计数：轴名 -> 不同证据的数量（N=4 判据）。
	Coverage map[string]int `json:"coverage,omitempty"`
	// CoverageSeen 是去重用的已见证据指纹（按轴分桶），不直接展示。
	CoverageSeen map[string][]string `json:"coverage_seen,omitempty"`
}

// State 是一张交战的全部外部化状态。它就是「记忆」——重启只丢对话，不丢它。
type State struct {
	Version  int                `json:"version"`
	Scope    string             `json:"scope"`
	Goal     string             `json:"goal"`
	Epoch    int                `json:"epoch"` // 重启代数
	Step     int                `json:"step"`
	Spent    float64            `json:"spent"`
	Facts    map[string]*Fact   `json:"facts"`
	Intents  map[string]*Intent `json:"intents"`
	Order    []string           `json:"order"`           // intent 插入顺序，UI 稳定排序用
	Bans     map[string]int     `json:"bans"`            // family -> 解禁 epoch
	Hosts    []string           `json:"hosts,omitempty"` // 授权范围内主机（验证第四关）
	Trace    []Trace            `json:"trace"`
	Counters Counters           `json:"counters"`
	Policy   Policy             `json:"policy"`
	NextFact int                `json:"next_fact"`
	NextInte int                `json:"next_intent"`
}

func NewState(scope, goal string) *State {
	return &State{
		Version:  1,
		Scope:    scope,
		Goal:     goal,
		Facts:    map[string]*Fact{},
		Intents:  map[string]*Intent{},
		Bans:     map[string]int{},
		Trace:    []Trace{},
		Counters: Counters{PerFamily: map[string]int{}, Coverage: map[string]int{}},
		Policy:   DefaultPolicy(),
		NextFact: 1,
		NextInte: 1,
	}
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// normalize 归一到「比较用」的形态：去大小写、去空白与标点。目标系统返回的
// 文本常带排版噪声，指纹必须只看语义骨架。
func normalize(s string) string {
	var b strings.Builder
	lastSpace := false
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r):
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
		default:
			b.WriteRune(r)
			lastSpace = false
		}
	}
	return strings.TrimSpace(b.String())
}

func shortHash(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(normalize(p)))
		h.Write([]byte{0})
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:12]
}

// FactHash 是观察指纹：同 kind + 同关键字段 = 同一条事实（重复不算推进）。
func FactHash(kind string, data map[string]string) string {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := []string{kind}
	for _, k := range keys {
		parts = append(parts, k+"="+data[k])
	}
	return shortHash(parts...)
}

// Fingerprint 是意图指纹：同一句话 + 同一组前置事实 = 重复提案。
func Fingerprint(summary string, pre []string) string {
	ps := append([]string{}, pre...)
	sort.Strings(ps)
	return shortHash(append([]string{summary}, ps...)...)
}

// AddFact 写入一条事实。重复的观察会被标记 Novel=false 且不增加 novel_facts。
// 返回值：写入/命中的事实、是否新事实。
func (s *State) AddFact(f Fact) (*Fact, bool) {
	if s.Facts == nil {
		s.Facts = map[string]*Fact{}
	}
	if s.Counters.PerFamily == nil {
		s.Counters.PerFamily = map[string]int{}
	}
	if s.Counters.Coverage == nil {
		s.Counters.Coverage = map[string]int{}
	}
	if f.Hash == "" {
		f.Hash = FactHash(f.Kind, f.Data)
	}
	for _, existing := range s.Facts {
		if existing.Hash == f.Hash {
			s.Counters.Observations++
			s.Counters.DuplicateFacts++
			return existing, false
		}
	}
	if f.ID == "" {
		// 投影来的事实是 f<节点号>（f12），自增的是 f001；两种命名共存，
		// 所以必须挡一下撞号——撞了就继续往后找，别覆盖已有事实。
		for {
			f.ID = fmt.Sprintf("f%03d", s.NextFact)
			s.NextFact++
			if _, taken := s.Facts[f.ID]; !taken {
				break
			}
		}
	}
	if f.TS == "" {
		f.TS = now()
	}
	f.Novel = true
	s.Counters.Observations++
	s.Counters.NovelFacts++
	cp := f
	s.Facts[f.ID] = &cp
	return &cp, true
}

// AddIntent 只做登记，不做授权——授权在 Gate.Admit。
func (s *State) AddIntent(i Intent) *Intent {
	if s.Intents == nil {
		s.Intents = map[string]*Intent{}
	}
	if i.ID == "" {
		// 同上：投影意图是 i<节点号>，自增的是 i001；撞号会让「一次放行三条」
		// 变成「三条都叫 i001、互相覆盖」，直接表现出来就是同侪只看到一条活。
		for {
			i.ID = fmt.Sprintf("i%03d", s.NextInte)
			s.NextInte++
			if _, taken := s.Intents[i.ID]; !taken {
				break
			}
		}
	}
	if i.State == "" {
		i.State = StateProposed
	}
	if i.Family == "" {
		i.Family = FamilyRecon
	}
	if i.Cost <= 0 {
		i.Cost = 1
	}
	if i.Gain <= 0 {
		i.Gain = 1
	}
	if i.Created == "" {
		i.Created = now()
	}
	i.Updated = now()
	if i.Fingerprint == "" {
		i.Fingerprint = Fingerprint(i.Desc, i.Pre)
	}
	cp := i
	s.Intents[i.ID] = &cp
	s.Order = append(s.Order, i.ID)
	return &cp
}

func (s *State) addTrace(t Trace) {
	if t.TS == "" {
		t.TS = now()
	}
	t.Epoch = s.Epoch
	t.Step = s.Step
	s.Trace = append(s.Trace, t)
	const maxTrace = 4000
	if len(s.Trace) > maxTrace {
		s.Trace = s.Trace[len(s.Trace)-maxTrace:]
	}
}

// FactByID 返回事实（nil 安全）。
func (s *State) FactByID(id string) *Fact {
	if s.Facts == nil {
		return nil
	}
	return s.Facts[id]
}

// IntentByID 返回意图（nil 安全）。
func (s *State) IntentByID(id string) *Intent {
	if s.Intents == nil {
		return nil
	}
	return s.Intents[id]
}

// Store 是 scope 级 JSON 存储。一交战一文件，可 diff、可 git、可带走。
type Store struct {
	root  string
	scope string
	mu    sync.Mutex
}

// DefaultRoot 是进程级的图根目录，由 server/main 启动时按数据目录设置。
// Open("") 的查找顺序：LANCE_SAPPER_DIR → DefaultRoot → ./data/sapper。
var DefaultRoot string

// Open 打开（必要时创建）某个 scope 的图。root 为空时用 LANCE_SAPPER_DIR，
// 再退到 ./data/sapper。
func Open(root, scope string) (*Store, error) {
	if root == "" {
		root = os.Getenv("LANCE_SAPPER_DIR")
	}
	if root == "" {
		root = DefaultRoot
	}
	if root == "" {
		root = filepath.Join("data", "sapper")
	}
	if scope == "" {
		scope = "default"
	}
	scope = sanitizeScope(scope)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("创建 sapper 目录失败: %w", err)
	}
	return &Store{root: root, scope: scope}, nil
}

func sanitizeScope(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		out = "default"
	}
	if len(out) > 96 {
		out = out[:96]
	}
	return out
}

func (st *Store) Path() string { return filepath.Join(st.root, st.scope+".json") }

// Load 读回状态；不存在时返回 nil, nil（调用方决定是否 NewState）。
func (st *Store) Load() (*State, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	b, err := os.ReadFile(st.Path())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("sapper 状态损坏 %s: %w", st.Path(), err)
	}
	s.normalizeLoaded()
	return &s, nil
}

func (s *State) normalizeLoaded() {
	if s.Facts == nil {
		s.Facts = map[string]*Fact{}
	}
	if s.Intents == nil {
		s.Intents = map[string]*Intent{}
	}
	if s.Bans == nil {
		s.Bans = map[string]int{}
	}
	if s.Counters.PerFamily == nil {
		s.Counters.PerFamily = map[string]int{}
	}
	if s.Counters.Coverage == nil {
		s.Counters.Coverage = map[string]int{}
	}
	if s.Counters.CoverageSeen == nil {
		s.Counters.CoverageSeen = map[string][]string{}
	}
	if s.NextFact == 0 {
		s.NextFact = len(s.Facts) + 1
	}
	if s.NextInte == 0 {
		s.NextInte = len(s.Intents) + 1
	}
	dp := DefaultPolicy()
	if s.Policy.MaxStrikes == 0 {
		s.Policy.MaxStrikes = dp.MaxStrikes
	}
	if s.Policy.FamilyBanRounds == 0 {
		s.Policy.FamilyBanRounds = dp.FamilyBanRounds
	}
	if s.Policy.CoverageN == 0 {
		s.Policy.CoverageN = dp.CoverageN
	}
	// 只有字段缺失（旧 JSON / 没写过预算）才补默认 80；显式 budget_steps=0
	// 是「不设步数闸」，必须原样保留。
	if s.Policy.BudgetSteps == 0 && !s.Policy.budgetStepsSet {
		s.Policy.BudgetSteps = dp.BudgetSteps
	}
	if s.Policy.MaxIntentsPerRound == 0 {
		s.Policy.MaxIntentsPerRound = dp.MaxIntentsPerRound
	}
	if s.Policy.StallThreshold == 0 {
		s.Policy.StallThreshold = dp.StallThreshold
	}
}

// Save 原子落盘（tmp + rename），避免半截 JSON 把交战记录写坏。
func (st *Store) Save(s *State) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := st.Path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, st.Path())
}

// LoadOrInit 是服务端与 CLI 的常用入口。
func (st *Store) LoadOrInit(goal string) (*State, error) {
	s, err := st.Load()
	if err != nil {
		return nil, err
	}
	if s != nil {
		return s, nil
	}
	return NewState(st.scope, goal), nil
}

// Snapshot 深拷贝，供 HTTP 层在锁外序列化。
func (s *State) Snapshot() *State {
	b, err := json.Marshal(s)
	if err != nil {
		return s
	}
	var cp State
	if err := json.Unmarshal(b, &cp); err != nil {
		return s
	}
	cp.normalizeLoaded()
	return &cp
}

// RenameIntent 把意图改号（旧号 → 新的），用于「控制面意图」与「平台节点」对齐：
// 平台 UI 用节点 id 认会话，所以放行后要把 i001 改成 i<nodeID>，两边才是同一个人。
func (s *State) RenameIntent(oldID, newID string) *Intent {
	it := s.IntentByID(oldID)
	if it == nil || oldID == newID {
		return it
	}
	delete(s.Intents, oldID)
	it.ID = newID
	s.Intents[newID] = it
	for i, id := range s.Order {
		if id == oldID {
			s.Order[i] = newID
			break
		}
	}
	return it
}
