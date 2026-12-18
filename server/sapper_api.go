package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/Kur1sulab/lance/db"
	"github.com/Kur1sulab/lance/internal/action"
	"github.com/Kur1sulab/lance/internal/exec"
	"github.com/Kur1sulab/lance/sapper"
)

// InstallSapper 在进程启动时装配事实图控制面：
//   - 把图根目录钉到数据目录下（与 SQLite/PG 同处一地，备份就是拷目录）
//   - 安装准入钩子（agent 的 add_intent 会经过它）
//
// LANCE_SAPPER_MODE=off 时不装钩子，行为与融合前完全一致（紧急回退路径）。
func InstallSapper(root string) {
	if strings.TrimSpace(root) != "" {
		sapper.DefaultRoot = root
	}
	if sapper.Mode() == sapper.ModeOff {
		sapper.SetAdmissionHook(nil)
		return
	}
	sapper.SetAdmissionHook(func(req sapper.AdmissionRequest) sapper.AdmissionDecision {
		mode := sapper.Mode()
		scope := strings.TrimSpace(req.Scope)
		if scope == "" {
			scope = "default"
		}
		v, _, err := sapper.Admit("", scope, req.Proposal)
		d := sapper.AdmissionDecision{
			Allow: v.Allow, Code: v.Code, Reason: v.Reason,
			IntentID: v.IntentID, Missing: v.Missing, Mode: mode,
		}
		if err != nil {
			// 控制面自己坏了不能把整条产线拖死：放行并留下痕迹。
			d.Allow = true
			d.Reason = "sapper 不可用，已放行：" + err.Error()
			return d
		}
		if mode == sapper.ModeShadow {
			d.Shadow = true
			d.Allow = true // shadow 只记账不拦
		}
		return d
	})
}

// sapperScope 把「任务」映射到一张图的 scope。空任务落到 default。
func sapperScope(taskParam string) string {
	if strings.TrimSpace(taskParam) == "" || taskParam == "active" {
		return "default"
	}
	return taskParam
}

// SapperNode / SapperEdge 是给 UI 直接渲染的图数据。前端不该再推一遍语义。
type SapperNode struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"`  // fact / finding / intent
	State string `json:"state"` // frontier / running / done / blocked / abandoned / proposed
	Note  string `json:"note,omitempty"`
}

type SapperEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Rel  string `json:"rel"` // derived_from / yields
}

// SapperStateDTO 是 /api/sapper/state 的载荷。
type SapperStateDTO struct {
	Scope          string                `json:"scope"`
	Mode           string                `json:"mode"`
	Paused         bool                  `json:"paused"`
	TaskID         string                `json:"task_id,omitempty"`
	TaskName       string                `json:"task_name,omitempty"`
	Goal           string                `json:"goal,omitempty"`
	Graph          sapperGraphDTO        `json:"graph"`
	Frontier       sapper.FrontierReport `json:"frontier"`
	Metrics        sapper.Metrics        `json:"metrics"`
	Convergence    sapper.Convergence    `json:"convergence"`
	Guard          sapperGuardDTO        `json:"guard"`
	Trace          []sapper.Trace        `json:"trace"`
	TraceTotal     int                   `json:"trace_total"`
	TraceTruncated bool                  `json:"trace_truncated"`
	HasSidecar     bool                  `json:"has_sidecar"`
	Denied         []sapper.Trace        `json:"denied"`
	Families       []sapper.FamilyReport `json:"families"`
	Policy         sapper.Policy         `json:"policy"`
}

type sapperGraphDTO struct {
	Facts   []*sapper.Fact   `json:"facts"`
	Intents []*sapper.Intent `json:"intents"`
	Nodes   []SapperNode     `json:"nodes"`
	Edges   []SapperEdge     `json:"edges"`
}

type sapperGuardDTO struct {
	Bans        map[string]int  `json:"bans"`
	BannedList  []string        `json:"banned_list"`
	Stalled     []sapper.Intent `json:"stalled"`
	Restarts    int             `json:"restarts"`
	StallStreak int             `json:"stall_streak"`
}

// projectTask 把 原生平台 探索图投影成 sapper 事实图。
//
// 这是「融合」的读方向：原生平台 的 node/edge 语义（intent 由 fact 派生、intent yields fact）
// 与 sapper 的 pre/produces 是一回事，只是存法不同。投影不写库，纯读。
func projectTask(t *Task) *sapper.State {
	scope := "default"
	goal := ""
	if t != nil {
		scope = t.ID
		goal = t.Goal
		if goal == "" {
			goal = t.Name
		}
	}
	s := sapper.NewState(scope, goal)
	if t == nil {
		return s
	}
	nodes, err := t.Store.Nodes(4000)
	if err != nil {
		return s
	}
	edges, err := t.Store.Edges(12000)
	if err != nil {
		return s
	}
	parentsOf := map[int64][]int64{}
	yieldOf := map[int64][]int64{}
	for _, e := range edges {
		switch e.Rel {
		case db.RelDerivedFrom:
			parentsOf[e.To] = append(parentsOf[e.To], e.From)
		case db.RelYields:
			yieldOf[e.From] = append(yieldOf[e.From], e.To)
		}
	}
	// 先事实，后意图：意图的 pre 要能查到事实。
	for _, n := range nodes {
		if n.Kind != db.KindFact && n.Kind != db.KindFinding {
			continue
		}
		var pl struct {
			Summary    string `json:"summary"`
			Evidence   string `json:"evidence"`
			Confidence string `json:"confidence"`
		}
		_ = json.Unmarshal(n.Payload, &pl)
		kind := sapper.KindNote
		if n.Kind == db.KindFinding {
			kind = sapper.KindFinding
		} else {
			kind = kindOfFact(pl.Summary)
		}
		id := "f" + strconv.FormatInt(n.ID, 10)
		s.AddFact(sapper.Fact{
			ID: id, Kind: kind, Title: pl.Summary, Evidence: pl.Evidence,
			// confirmed 是 原生平台 里「事实/发现已落定」的标记；findings 天然算已确认。
			Verified: n.State == "confirmed" || n.Kind == db.KindFinding,
			By:       "graph",
			TS:       n.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
			Data: map[string]string{
				"key": "node:" + strconv.FormatInt(n.ID, 10), "node": strconv.FormatInt(n.ID, 10),
				"summary": pl.Summary, "confidence": pl.Confidence,
			},
		})
	}
	for _, n := range nodes {
		if n.Kind != db.KindIntent {
			continue
		}
		var pl struct {
			Summary    string `json:"summary"`
			Family     string `json:"family"`
			Hypothesis string `json:"hypothesis"`
			Expected   string `json:"expected"`
			AbandonIf  string `json:"abandon_if"`
		}
		_ = json.Unmarshal(n.Payload, &pl)
		var pre []string
		for _, p := range parentsOf[n.ID] {
			if _, ok := s.Facts["f"+strconv.FormatInt(p, 10)]; ok {
				pre = append(pre, "f"+strconv.FormatInt(p, 10))
			}
		}
		it := s.AddIntent(sapper.Intent{
			ID: "i" + strconv.FormatInt(n.ID, 10), Desc: pl.Summary, Pre: pre,
			Family: inferFamily(pl.Family, pl.Summary), Gain: float64(maxInt(n.Priority, 1)), Cost: 1,
			Hypothesis: pl.Hypothesis, Expected: pl.Expected, AbandonIf: pl.AbandonIf,
			Origin: firstNonEmpty(n.Origin, "planner"), Reason: n.BlockedReason,
			Created: n.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		})
		it.State = mapNodeState(n.State)
		// 产出事实用于 DAG 连线（sapper 侧 produces 是键，这里直接指事实 id）。
		for _, fid := range yieldOf[n.ID] {
			if _, ok := s.Facts["f"+strconv.FormatInt(fid, 10)]; ok {
				it.Produces = append(it.Produces, "f"+strconv.FormatInt(fid, 10))
			}
		}
	}
	return s
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// mapNodeState 把 原生平台 的意图状态映射成控制面的意图状态。
func mapNodeState(state string) string {
	switch state {
	case "open":
		return sapper.StateFrontier
	case "running":
		return sapper.StateRunning
	case "done", "met", "completed":
		return sapper.StateDone
	case "blocked":
		return sapper.StateBlocked
	case "exhausted", "abandoned", "deleted", "cancelled":
		return sapper.StateAbandoned
	default:
		return sapper.StateProposed
	}
}

// inferFamily 在 payload 没写 family 时按摘要猜族。猜错不致命（只影响三振归组），
// 但比把所有历史意图都当 recon 准确得多。
func inferFamily(explicit, summary string) string {
	if e := strings.ToLower(strings.TrimSpace(explicit)); e != "" {
		return e
	}
	s := strings.ToLower(summary)
	switch {
	case containsAny(s, "注入", "sqli", "sql", "xss", "ssrf", "ssti", "rce", "命令执行", "反序列化", "xxe"):
		return sapper.FamilyInj
	case containsAny(s, "登录", "认证", "鉴权", "jwt", "token", "oauth", "sso", "口令", "密码", "auth"):
		return sapper.FamilyAuth
	case containsAny(s, "上传", "文件读取", "路径穿越", "lfi", "目录", "backup", "备份"):
		return sapper.FamilyWeb
	case containsAny(s, "横向", "pivot", "内网", "smb", "ldap", "rdp", "代理"):
		return sapper.FamilyPivot
	case containsAny(s, "凭据", "cred", "hash", "密钥", "key"):
		return sapper.FamilyCred
	case containsAny(s, "后渗透", "提权", "shell", "持久化", "驻留"):
		return sapper.FamilyPost
	default:
		return sapper.FamilyRecon
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// kindOfFact 从事实摘要猜一个展示用的种类（只影响图谱配色与归类，
// 不影响任何判定——判定只看事实是否存在与是否已验证）。
func kindOfFact(summary string) string {
	s := strings.ToLower(summary)
	switch {
	case containsAny(s, "cve-", "漏洞", "注入", "xss", "ssrf", "rce", "越权", "反序列化", "泄露"):
		return sapper.KindVuln
	case containsAny(s, "弱口令", "密码", "凭据", "hash", "token", "密钥"):
		return sapper.KindCred
	case containsAny(s, "tcp", "udp", "端口", ":80", ":443", ":8080", "服务"):
		return sapper.KindService
	case containsAny(s, "主机", "存活", "host", "ip"):
		return sapper.KindHost
	default:
		return sapper.KindNote
	}
}

// mergedState 是「投影 + 控制面记账」的合并视图：事实/意图来自 原生平台 真图，
// 三振/族禁用/指标/流水来自 sapper 的 sidecar。两边同 ID 时以 sidecar 的判决为准。
func mergedState(t *Task, taskParam string) (*sapper.State, string, error) {
	scope := sapperScope(taskParam)
	proj := projectTask(t)
	s, err := sapper.LoadState("", scope)
	if err != nil {
		return proj, scope, err
	}
	if s == nil {
		return proj, scope, nil
	}
	// 把 sidecar 的判决回贴到投影意图上。
	for _, it := range proj.Intents {
		if sc := s.IntentByID(it.ID); sc != nil {
			it.Strikes = sc.Strikes
			if strings.TrimSpace(sc.Hypothesis) != "" {
				it.Hypothesis = sc.Hypothesis
			}
			if strings.TrimSpace(sc.Expected) != "" {
				it.Expected = sc.Expected
			}
			if strings.TrimSpace(sc.AbandonIf) != "" {
				it.AbandonIf = sc.AbandonIf
			}
			// 控制面的终局判决优先于 原生平台 节点状态：原生平台 里 intent 还是 open，
			// 但控制面已经判了 done/abandoned，UI 必须显示后者。
			switch sc.State {
			case sapper.StateDone, sapper.StateAbandoned, sapper.StateBlocked:
				if it.State != sapper.StateDone || sc.State == sapper.StateDone {
					it.State = sc.State
				}
			}
			if strings.TrimSpace(sc.Reason) != "" && it.Reason == "" {
				it.Reason = sc.Reason
			}
		}
	}
	// sidecar 独有的意图（CLI/API 直接建的）也要出现。
	for _, id := range s.Order {
		if _, exists := proj.Intents[id]; exists {
			continue
		}
		proj.Intents[id] = s.Intents[id]
		proj.Order = append(proj.Order, id)
	}
	// sidecar 独有的 CLI 事实同样并入（比如 CLI 手工补的凭据）。
	for id, f := range s.Facts {
		if _, exists := proj.Facts[id]; !exists {
			proj.Facts[id] = f
		}
	}
	proj.Counters = s.Counters
	proj.Bans = s.Bans
	proj.Epoch = s.Epoch
	proj.Step = maxInt(proj.Step, s.Step)
	proj.Spent = s.Spent
	proj.Trace = s.Trace
	proj.Hosts = s.Hosts
	if s.Policy.MaxStrikes > 0 {
		proj.Policy = s.Policy
	}
	return proj, scope, nil
}

// buildDTO 把合并态包装成 HTTP 载荷（含 UI 直接可渲染的 DAG）。
func buildDTO(t *Task, taskParam string) SapperStateDTO {
	st, scope, err := mergedState(t, taskParam)
	dto := SapperStateDTO{Scope: scope, Mode: sapper.Mode()}
	dto.HasSidecar = sidecarExists(scope)
	if t != nil {
		dto.TaskID = t.ID
		dto.TaskName = firstNonEmpty(t.Name, t.Description)
		dto.Goal = t.Goal
		dto.Paused = t.Paused
	}
	if err != nil {
		dto.Graph = sapperGraphDTO{Facts: []*sapper.Fact{}, Intents: []*sapper.Intent{}}
		dto.Metrics = sapper.Metrics{}
		return dto
	}
	dto.Policy = st.Policy
	dto.Frontier = st.Frontier(100)
	dto.Metrics = st.Metrics()
	dto.Convergence = st.Converge(st.CoverageClasses())
	dto.TraceTotal = len(st.Trace)
	dto.TraceTruncated = len(st.Trace) > traceTailLimit
	dto.Trace = tailTrace(st.Trace, traceTailLimit)
	dto.Families = st.FamilyReports()

	// 拒绝流水单独挑出来：planner 被 gate 拦下的提案是这套机制最直观的证据。
	for _, tr := range st.Trace {
		if tr.Event == "deny" {
			dto.Denied = append(dto.Denied, tr)
		}
	}
	if len(dto.Denied) > 40 {
		dto.Denied = dto.Denied[len(dto.Denied)-40:]
	}
	// 守卫面板：禁用族 + 高振意图
	dto.Guard.Bans = st.Bans
	dto.Guard.Restarts = st.Counters.Restarts
	dto.Guard.StallStreak = st.Counters.StallStreak
	for fam, until := range st.Bans {
		if until > st.Epoch {
			dto.Guard.BannedList = append(dto.Guard.BannedList, fam)
		}
	}
	sort.Strings(dto.Guard.BannedList)
	for _, it := range st.Intents {
		if it.Strikes > 0 {
			dto.Guard.Stalled = append(dto.Guard.Stalled, *it)
		}
	}
	sort.Slice(dto.Guard.Stalled, func(i, j int) bool {
		if dto.Guard.Stalled[i].Strikes == dto.Guard.Stalled[j].Strikes {
			return dto.Guard.Stalled[i].ID < dto.Guard.Stalled[j].ID
		}
		return dto.Guard.Stalled[i].Strikes > dto.Guard.Stalled[j].Strikes
	})

	// DAG：事实 + 意图节点，derived_from（事实→意图）与 yields（意图→事实）边。
	facts := make([]*sapper.Fact, 0, len(st.Facts))
	for _, f := range st.Facts {
		facts = append(facts, f)
	}
	sort.Slice(facts, func(i, j int) bool { return facts[i].ID < facts[j].ID })
	intents := make([]*sapper.Intent, 0, len(st.Intents))
	for _, id := range st.Order {
		if it := st.Intents[id]; it != nil {
			intents = append(intents, it)
		}
	}
	dto.Graph = sapperGraphDTO{Facts: facts, Intents: intents}
	for _, f := range facts {
		dto.Graph.Nodes = append(dto.Graph.Nodes, SapperNode{
			ID: f.ID, Label: firstNonEmpty(f.Title, f.Kind+" "+f.ID), Kind: f.Kind, State: markState(f.Verified),
			Note: f.Evidence,
		})
	}
	for _, it := range intents {
		dto.Graph.Nodes = append(dto.Graph.Nodes, SapperNode{
			ID: it.ID, Label: it.Desc, Kind: "intent", State: it.State, Note: it.Reason,
		})
		for _, pre := range it.Pre {
			dto.Graph.Edges = append(dto.Graph.Edges, SapperEdge{From: pre, To: it.ID, Rel: "derived_from"})
		}
		for _, prod := range it.Produces {
			if strings.HasPrefix(prod, "f") {
				dto.Graph.Edges = append(dto.Graph.Edges, SapperEdge{From: it.ID, To: prod, Rel: "yields"})
			}
		}
	}
	if len(dto.Graph.Nodes) == 0 {
		dto.Graph.Nodes = []SapperNode{}
	}
	if len(dto.Graph.Edges) == 0 {
		dto.Graph.Edges = []SapperEdge{}
	}
	if dto.Frontier.Ready == nil {
		dto.Frontier.Ready = []*sapper.Intent{}
	}
	if dto.Frontier.Blocked == nil {
		dto.Frontier.Blocked = []sapper.BlockedIntent{}
	}
	if dto.Trace == nil {
		dto.Trace = []sapper.Trace{}
	}
	if dto.Denied == nil {
		dto.Denied = []sapper.Trace{}
	}
	if dto.Families == nil {
		dto.Families = []sapper.FamilyReport{}
	}
	if dto.Guard.BannedList == nil {
		dto.Guard.BannedList = []string{}
	}
	if dto.Guard.Stalled == nil {
		dto.Guard.Stalled = []sapper.Intent{}
	}
	if dto.Guard.Bans == nil {
		dto.Guard.Bans = map[string]int{}
	}
	return dto
}

func markState(verified bool) string {
	if verified {
		return "verified"
	}
	return "observed"
}

// traceTailLimit 是 /api/sapper/state 的 trace 窗口；trace_total 与
// trace_truncated 负责把「被截断」这件事显式告诉前端，避免把尾窗误读成全量流水。
const traceTailLimit = 60

func tailTrace(tr []sapper.Trace, n int) []sapper.Trace {
	if len(tr) <= n {
		return tr
	}
	return tr[len(tr)-n:]
}

// sidecarExists 区分「真的有控制面 sidecar」与「仅从平台图投影的新任务」。
// 后者会拿到 NewState 的默认策略，但并没有已跟踪的预算流水。
func sidecarExists(scope string) bool {
	store, err := sapper.Open("", scope)
	if err != nil {
		return false
	}
	_, err = os.Stat(store.Path())
	return err == nil
}

// ---- handlers ----

// SapperTarget 是「指定目标」页要的一张卡片：一个任务就是一次交战。
type SapperTarget struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Goal      string  `json:"goal"`
	Status    string  `json:"status"`
	Paused    bool    `json:"paused"`
	CreatedAt int64   `json:"created_at"`
	Facts     int     `json:"facts"`
	Intents   int     `json:"intents"`
	Ready     int     `json:"ready"`
	Blocked   int     `json:"blocked"`
	Banned    int     `json:"banned"`
	Health    float64 `json:"health"`
	Epoch     int     `json:"epoch"`
	Converged bool    `json:"converged"`
}

// sapperTargets GET /api/sapper/targets?limit=
//
// 目标页一次拿全：任务列表 + 每条交战的规模与健康度。逐个任务投影一次，
// 默认只取最近 20 个（投影要读 nodes/edges，任务多了会拖慢首屏）。
func (s *Server) sapperTargets(w http.ResponseWriter, r *http.Request) {
	if s.m == nil {
		writeJSON(w, 200, []SapperTarget{})
		return
	}
	limit := atoiDefault(r.URL.Query().Get("limit"), 20)
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	tasks := s.m.List()
	out := make([]SapperTarget, 0, limit)
	for i, t := range tasks {
		if i >= limit {
			break
		}
		st, _, err := mergedState(t, t.ID)
		if err != nil || st == nil {
			continue
		}
		m := st.Metrics()
		fr := st.Frontier(500)
		conv := st.Converge(st.CoverageClasses())
		out = append(out, SapperTarget{
			ID: t.ID, Name: firstNonEmpty(t.Name, t.Description), Goal: t.Goal,
			Status: t.Status, Paused: t.Paused, CreatedAt: t.CreatedAt,
			Facts: m.Facts, Intents: m.Intents,
			Ready: len(fr.Ready), Blocked: len(fr.Blocked), Banned: len(fr.BannedFamilies),
			Health: m.Health, Epoch: st.Epoch, Converged: conv.Converged,
		})
	}
	writeJSON(w, 200, out)
}

// sapperPolicy POST /api/sapper/policy —— 调控制面策略（预算/停滞阈值/覆盖 N/最大振数）。
// 只改 sidecar，不碰 原生平台 的 PG；缺省字段保持原值。
func (s *Server) sapperPolicy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Task            string   `json:"task"`
		BudgetSteps     *int     `json:"budget_steps"`
		BudgetCost      *float64 `json:"budget_cost"`
		MaxStrikes      *int     `json:"max_strikes"`
		StallThreshold  *int     `json:"stall_threshold"`
		CoverageN       *int     `json:"coverage_n"`
		FamilyBanRounds *int     `json:"family_ban_rounds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "bad json")
		return
	}
	scope := sapperScope(req.Task)
	st, err := sapper.Open("", scope)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	g, err := st.LoadOrInit("")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// 显式 0 是合法值（不设步数闸），只有缺省字段才保持原值。
	if req.BudgetSteps != nil && *req.BudgetSteps >= 0 {
		g.Policy.BudgetSteps = *req.BudgetSteps
	}
	if req.BudgetCost != nil && *req.BudgetCost >= 0 {
		g.Policy.BudgetCost = *req.BudgetCost
	}
	if req.MaxStrikes != nil && *req.MaxStrikes > 0 {
		g.Policy.MaxStrikes = *req.MaxStrikes
	}
	if req.StallThreshold != nil && *req.StallThreshold > 0 {
		g.Policy.StallThreshold = *req.StallThreshold
	}
	if req.CoverageN != nil && *req.CoverageN > 0 {
		g.Policy.CoverageN = *req.CoverageN
	}
	if req.FamilyBanRounds != nil && *req.FamilyBanRounds >= 0 {
		g.Policy.FamilyBanRounds = *req.FamilyBanRounds
	}
	if err := st.Save(g); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"policy": g.Policy})
}

// sapperState GET /api/sapper/state?task=
func (s *Server) sapperState(w http.ResponseWriter, r *http.Request) {
	taskParam := r.URL.Query().Get("task")
	var t *Task
	if s.m != nil {
		t = s.m.ResolveTask(taskParam)
	}
	writeJSON(w, 200, buildDTO(t, taskParam))
}

// sapperMetrics GET /api/sapper/metrics?task=
func (s *Server) sapperMetrics(w http.ResponseWriter, r *http.Request) {
	dto := buildDTO(s.m.ResolveTask(r.URL.Query().Get("task")), r.URL.Query().Get("task"))
	writeJSON(w, 200, map[string]any{"metrics": dto.Metrics, "convergence": dto.Convergence, "mode": dto.Mode})
}

// actionRegistry 是控制台侧的只读执行器账本。
//
// 它与编排进程共用 exec.Builtins 装配，所以面板上的「已接 N/M」与
// `lance orchestrator exec` 启动时打印的账本是同一个数 —— 覆盖率只有一份
// 算法（Registry.Coverage/Uncovered），不是这里另算一遍。
//
// 注册期错误属于编码 bug（Kind 拼错、两个执行器抢同一动作），启动即炸比
// 上线后某条动作静默失效要好。
var actionRegistry = func() *exec.Registry {
	reg, err := exec.NewRegistry(exec.Builtins(exec.Runner{LitmusPath: "litmus"})...)
	if err != nil {
		panic("动作执行器装配失败: " + err.Error())
	}
	return reg
}()

// actionCoverageDTO 是 GET /api/sapper/actions 的覆盖度字段。
// uncovered 永远给空数组而不是 null，前端可以无脑 map。
type actionCoverageDTO struct {
	Have      int      `json:"have"`
	Total     int      `json:"total"`
	Uncovered []string `json:"uncovered"`
}

// sapperActions GET /api/sapper/actions
// 动作字典的唯一真源是 internal/action 的 specs 表；
// 控制台只渲染这份清单，不另存 kind 副本，避免前后端漂移。
// coverage 由 Registry 实算：哪些 Kind 有人认领、哪些跑到会明确报错，
// 面板照实展示，不做「看起来都接好了」的美化。
func (s *Server) sapperActions(w http.ResponseWriter, r *http.Request) {
	have, total := actionRegistry.Coverage()
	uncovered := actionRegistry.Uncovered()
	names := make([]string, 0, len(uncovered))
	for _, k := range uncovered {
		names = append(names, string(k))
	}
	writeJSON(w, 200, map[string]any{
		"actions": action.Specs(),
		"coverage": actionCoverageDTO{
			Have: have, Total: total, Uncovered: names,
		},
	})
}

// sapperFact POST /api/sapper/fact
func (s *Server) sapperFact(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Task     string `json:"task"`
		Kind     string `json:"kind"`
		Key      string `json:"key"`
		Title    string `json:"title"`
		Evidence string `json:"evidence"`
		Verified bool   `json:"verified"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "bad json")
		return
	}
	scope := sapperScope(req.Task)
	st, err := sapper.Open("", scope)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	g, err := st.LoadOrInit("")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	f, isNew := g.AddFact(sapper.Fact{
		Kind: firstNonEmpty(req.Kind, sapper.KindNote), Title: req.Title, Evidence: req.Evidence,
		Verified: req.Verified, By: "api",
		Data: map[string]string{"key": req.Key, "title": req.Title},
	})
	if err := st.Save(g); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"fact": f, "novel": isNew})
}

// sapperIntent POST /api/sapper/intent —— 提案走的就是这条闸。
func (s *Server) sapperIntent(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Task       string   `json:"task"`
		Desc       string   `json:"desc"`
		Pre        []string `json:"pre"`
		Produces   []string `json:"produces"`
		Family     string   `json:"family"`
		Gain       float64  `json:"gain"`
		Cost       float64  `json:"cost"`
		Hypothesis string   `json:"hypothesis"`
		Expected   string   `json:"expected"`
		AbandonIf  string   `json:"abandon_if"`
		Origin     string   `json:"origin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "bad json")
		return
	}
	scope := sapperScope(req.Task)
	// 先把 原生平台 图投影进 sidecar：planner/pi 拿到的事实 id 是 f<节点号>，
	// 不同步的话闸门会以为「前置事实不存在」，把合法提案全拒掉。
	if _, err := syncProjection(s.m.ResolveTask(req.Task), scope); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	v, st, err := sapper.Admit("", scope, sapper.Proposal{
		Desc: req.Desc, Pre: req.Pre, Produces: req.Produces, Family: req.Family,
		Gain: req.Gain, Cost: req.Cost, Hypothesis: req.Hypothesis, Expected: req.Expected,
		AbandonIf: req.AbandonIf, Origin: firstNonEmpty(req.Origin, "api"),
	})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	code := 200
	// 准入拒绝是「业务判决」不是服务端错误：始终 200，前端读 verdict.allow 分支。
	writeJSON(w, code, map[string]any{"verdict": v, "metrics": st.Metrics()})
}

// syncProjection 把 原生平台 真图合并进 sidecar：缺失的事实与意图补进去，已有的保留
// 原判（三振/族禁用不能被投影覆盖）。观察、验证、导出前都先跑一次，保证控制面
// 记账作用在真意图上，而不是只看得到 CLI 自建的那几条。
func syncProjection(t *Task, scope string) (*sapper.State, error) {
	st, err := sapper.Open("", scope)
	if err != nil {
		return nil, err
	}
	s, err := st.LoadOrInit("")
	if err != nil {
		return nil, err
	}
	if t == nil {
		return s, nil
	}
	proj := projectTask(t)
	changed := false
	for id, f := range proj.Facts {
		if _, ok := s.Facts[id]; !ok {
			s.Facts[id] = f
			changed = true
		}
	}
	for _, id := range proj.Order {
		if s.IntentByID(id) != nil {
			continue
		}
		it := proj.Intents[id]
		if it == nil {
			continue
		}
		s.Intents[id] = it
		s.Order = append(s.Order, id)
		changed = true
	}
	if changed {
		if err := st.Save(s); err != nil {
			return s, err
		}
	}
	return s, nil
}

// sapperObserve POST /api/sapper/observe
func (s *Server) sapperObserve(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Task     string        `json:"task"`
		IntentID string        `json:"intent_id"`
		Outcome  string        `json:"outcome"`
		Detail   string        `json:"detail"`
		Cost     float64       `json:"cost"`
		Facts    []sapper.Fact `json:"facts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "bad json")
		return
	}
	scope := sapperScope(req.Task)
	if _, err := syncProjection(s.m.ResolveTask(req.Task), scope); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	d, st, err := sapper.ObserveIntent("", scope, req.IntentID, sapper.Observation{
		Outcome: req.Outcome, Detail: req.Detail, Cost: req.Cost, Facts: req.Facts,
	})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"decision": d, "metrics": st.Metrics()})
}

// sapperVerify POST /api/sapper/verify
func (s *Server) sapperVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Task      string `json:"task"`
		IntentID  string `json:"intent_id"`
		FactID    string `json:"fact_id"`
		Kind      string `json:"kind"`
		Target    string `json:"target"`
		Artifact  string `json:"artifact"`
		Reproduce string `json:"reproduce"`
		Verifier  string `json:"verifier"`
		Producer  string `json:"producer"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "bad json")
		return
	}
	scope := sapperScope(req.Task)
	if _, err := syncProjection(s.m.ResolveTask(req.Task), scope); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	res, st, err := sapper.VerifyClaim("", scope, sapper.Claim{
		IntentID: req.IntentID, FactID: req.FactID, Kind: req.Kind, Target: req.Target,
		Artifact: req.Artifact, Reproduce: req.Reproduce,
		Verifier: firstNonEmpty(req.Verifier, "api-verifier"), Producer: req.Producer,
	})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"result": res, "metrics": st.Metrics()})
}

// sapperRestart POST /api/sapper/restart
func (s *Server) sapperRestart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Task   string `json:"task"`
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	scope := sapperScope(req.Task)
	if strings.TrimSpace(req.Reason) == "" {
		req.Reason = "UI 手动重启"
	}
	res, st, err := sapper.RestartGraph("", scope, req.Reason)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"restart": res, "metrics": st.Metrics()})
}

// sapperExport GET /api/sapper/export?task=&format=md
func (s *Server) sapperExport(w http.ResponseWriter, r *http.Request) {
	taskParam := r.URL.Query().Get("task")
	t := s.m.ResolveTask(taskParam)
	st, _, err := mergedState(t, taskParam)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	md := st.Markdown()
	if strings.EqualFold(r.URL.Query().Get("download"), "1") {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=sapper-%s.md", st.Scope))
		_, _ = w.Write([]byte(md))
		return
	}
	writeJSON(w, 200, map[string]any{"markdown": md, "scope": st.Scope})
}

// sapperMode GET/POST /api/sapper/mode —— 查看/切换控制面模式。
// 只改进程内环境变量，不落盘：重启回默认，避免把「gate」这种收紧状态偷偷留下。
func (s *Server) sapperMode(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var req struct {
			Mode string `json:"mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, "bad json")
			return
		}
		switch req.Mode {
		case sapper.ModeOff, sapper.ModeShadow, sapper.ModeGate:
			_ = os.Setenv("LANCE_SAPPER_MODE", req.Mode)
			InstallSapper("")
		default:
			writeErr(w, 400, "mode 只能是 off|shadow|gate")
			return
		}
	}
	writeJSON(w, 200, map[string]any{"mode": sapper.Mode()})
}
