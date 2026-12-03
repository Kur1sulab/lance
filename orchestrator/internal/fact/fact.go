// Package fact 是编排层的事实账本与证据闸门。
//
// 它要解决的是这类工具最常见的失效方式：模型（或人）在没有任何可复核材料
// 的情况下，把「我觉得」写成「已确认」。做法不是劝阻，而是让结论在结构上
// 无法无证成立：
//
//  1. 每条事实带一组证据，证据是**原始产物 + sha256**，不是描述；
//  2. 每个结论必须指名引用了哪几条事实，引用不存在的 ID 直接拒；
//  3. 结论的证据等级不得超过它引用的证据能支撑的最高等级
//     —— 存在性证据推不出「拿到了数据」；
//  4. 一个意图只能被关闭一次，重复关闭说明编排在打圈；
//  5. 会改变目标的结论必须带人工确认。
//
// 一句话：证据不够就不许闭合，而不是闭合之后补一句「置信度 0.9」。
package fact

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Level 是证据/结论的强度分级。定级口径与交付纪律一致：
//
//	L1 只证明「某物存在」—— 响应码、版本号、报错回显
//	L2 拿出真实数据 —— 具体记录、样例内容、有效凭据
//	L3 拿到内部权限 —— 能在目标上执行操作并得到结果
//
// 等级只升不降：一份 L2 证据不能再被写成 L1（浪费），但 L1 证据绝不许
// 支撑 L2 结论（虚高）。闸门只拦后者。
type Level string

const (
	LevelNone Level = ""   // 未定级
	LevelL1   Level = "L1" // 存在性
	LevelL2   Level = "L2" // 真实数据
	LevelL3   Level = "L3" // 内部权限
)

// rank 用于比较强度。未知等级按 -1 处理，任何比较都会判为不成立。
func (l Level) rank() int {
	switch l {
	case LevelL1:
		return 1
	case LevelL2:
		return 2
	case LevelL3:
		return 3
	}
	return -1
}

func (l Level) Valid() bool { return l.rank() > 0 }

// State 是事实的生命周期。
type State string

const (
	StateOpen    State = "open"    // 还没闭合
	StateClosed  State = "closed"  // 已有带证据的结论
	StateBlocked State = "blocked" // 缺条件，明确放弃（缺账号/缺窗口）
)

// Evidence 是一条可复核的原始证据。
//
// Ref 指向落盘的原始产物（响应体、工具输出、截图），SHA256 在登记时算好；
// 之后校验的是「文件还在且没被改过」。允许 Ref 为空但 SHA256 非空的是
// 内联短证据（<4KB 的工具输出），此时 Raw 里带原文。
type Evidence struct {
	Kind       string    `json:"kind"`          // http-response / tool-output / screenshot / note
	Ref        string    `json:"ref,omitempty"` // 产物路径
	SHA256     string    `json:"sha256"`        // 内容摘要
	Level      Level     `json:"level"`         // 这条证据能支撑到几级
	Raw        string    `json:"raw,omitempty"` // 内联原文（短证据）
	CapturedAt time.Time `json:"captured_at"`
	Note       string    `json:"note,omitempty"`
}

// Verify 校验证据仍然可复核。三种拒绝理由分开说，便于现场定位：
// 没登记摘要、文件没了、文件被改过。
func (e Evidence) Verify() error {
	if strings.TrimSpace(e.SHA256) == "" {
		return errors.New("证据没有 sha256，无法复核")
	}
	if !e.Level.Valid() {
		return fmt.Errorf("证据等级 %q 不合法（只能是 L1/L2/L3）", e.Level)
	}
	var body []byte
	switch {
	case e.Ref != "":
		b, err := os.ReadFile(e.Ref)
		if err != nil {
			return fmt.Errorf("证据文件读不到 %s: %w", e.Ref, err)
		}
		body = b
	case e.Raw != "":
		body = []byte(e.Raw)
	default:
		return errors.New("证据既没有文件也没有内联原文")
	}
	sum := sha256.Sum256(body)
	if got := hex.EncodeToString(sum[:]); !strings.EqualFold(got, e.SHA256) {
		return fmt.Errorf("证据内容与摘要不符（登记 %s…，实算 %s…）",
			short(e.SHA256), short(got))
	}
	return nil
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// Sum 算一段内容的摘要，供采集端登记时调用。
func Sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// SumFile 算文件摘要。
func SumFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Fact 是一条带证据的事实。
type Fact struct {
	ID        string     `json:"id"`
	Target    string     `json:"target"`
	Claim     string     `json:"claim"` // 一句话说清「发生了什么」，不带推断
	State     State      `json:"state"`
	Level     Level      `json:"level"` // 现有证据能支撑到的最高级
	Evidence  []Evidence `json:"evidence"`
	Parents   []string   `json:"parents,omitempty"` // 由哪些事实推出（留痕用）
	Source    string     `json:"source"`            // 产出它的动作签名，如 scan_fuzz:target
	CreatedAt time.Time  `json:"created_at"`
	ClosedBy  string     `json:"closed_by,omitempty"` // 关闭它的结论文本
}

// maxLevel 返回事实里证据能支撑的最高等级。
func (f Fact) maxLevel() Level {
	best := LevelNone
	for _, e := range f.Evidence {
		if e.Level.rank() > best.rank() {
			best = e.Level
		}
	}
	return best
}

// Conclusion 是编排层想要的结论。
type Conclusion struct {
	Intent    string   `json:"intent"`    // 意图/事实 ID
	Closed    bool     `json:"closed"`    // 是否主张已闭合
	Level     Level    `json:"level"`     // 主张的证据等级
	FactIDs   []string `json:"fact_ids"`  // 引用的事实
	Text      string   `json:"text"`      // 给人看的结论
	Confirmed bool     `json:"confirmed"` // 有改变目标的动作时必须是 true
}

// GateError 把闸门拒绝理由分类，便于统计「哪一类虚高最常见」。
type GateError struct {
	Code string
	Msg  string
}

func (e *GateError) Error() string { return "[" + e.Code + "] " + e.Msg }

func gateErr(code, format string, a ...any) error {
	return &GateError{Code: code, Msg: fmt.Sprintf(format, a...)}
}

const (
	CodeUnknownFact   = "unknown_fact"   // 引用了不存在的事实
	CodeAlreadyClosed = "already_closed" // 意图已被关闭过
	CodeNoEvidence    = "no_evidence"    // 引用的事实没有可复核证据
	CodeUnverifiable  = "unverifiable"   // 证据校验不过（文件没了/被改）
	CodeLevelInflated = "level_inflated" // 结论等级高于证据
	CodeNeedConfirm   = "need_confirm"   // 缺人工确认
	CodeBadIntent     = "bad_intent"     // 意图 ID 为空/不存在
)

// Graph 是事实图。并发安全：采集端可能在多个 goroutine 里登记。
type Graph struct {
	mu     sync.RWMutex
	nodes  map[string]*Fact
	order  []string
	closed map[string]string // intent -> 关闭它的结论
}

func New() *Graph {
	return &Graph{
		nodes:  map[string]*Fact{},
		closed: map[string]string{},
	}
}

// Add 登记一条事实。ID 重复即拒 —— 覆盖会悄悄抹掉已有证据链。
func (g *Graph) Add(f Fact) error {
	if strings.TrimSpace(f.ID) == "" {
		return errors.New("事实 ID 不能为空")
	}
	if strings.TrimSpace(f.Claim) == "" {
		return fmt.Errorf("事实 %s 没有 claim —— 没有内容的节点无法审计", f.ID)
	}
	if f.State == "" {
		f.State = StateOpen
	}
	switch f.State {
	case StateOpen, StateClosed, StateBlocked:
	default:
		return fmt.Errorf("事实 %s 的状态 %q 不合法", f.ID, f.State)
	}
	// 等级不自己声明，由证据推出来。人写的等级永远比证据更乐观。
	f.Level = f.maxLevel()
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Now()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, dup := g.nodes[f.ID]; dup {
		return fmt.Errorf("事实 %s 已存在，不允许覆盖（会抹掉已有证据链）", f.ID)
	}
	cp := f
	g.nodes[f.ID] = &cp
	g.order = append(g.order, f.ID)
	return nil
}

// Get 取一条事实（返回副本，避免外部改到内部状态）。
func (g *Graph) Get(id string) (Fact, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	f, ok := g.nodes[id]
	if !ok {
		return Fact{}, false
	}
	return *f, true
}

// Len 节点数。
func (g *Graph) Len() int {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return len(g.nodes)
}

// IDs 返回全部节点 ID（插入序）。
func (g *Graph) IDs() []string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make([]string, len(g.order))
	copy(out, g.order)
	return out
}

// Open 返回仍处于 open 的事实 ID（按等级降序，同级按插入序），
// 供编排层决定下一步该啃哪个。
func (g *Graph) Open() []string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	var out []string
	for _, id := range g.order {
		if g.nodes[id].State == StateOpen {
			out = append(out, id)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return g.nodes[out[i]].Level.rank() > g.nodes[out[j]].Level.rank()
	})
	return out
}

// Subset 校验一组 ID 全部存在，返回副本。任何一个不存在都整体拒绝
// —— 部分存在意味着模型的引用已经不可信，不该挑着用。
func (g *Graph) Subset(ids []string) ([]Fact, error) {
	if len(ids) == 0 {
		return nil, gateErr(CodeNoEvidence, "结论没有引用任何事实")
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	seen := map[string]bool{}
	out := make([]Fact, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		f, ok := g.nodes[id]
		if !ok {
			return nil, gateErr(CodeUnknownFact, "引用了不存在的事实 %q", id)
		}
		out = append(out, *f)
	}
	return out, nil
}

// Admit 是证据闸门。放行返回 nil；拒绝返回 *GateError。
//
// 判定顺序刻意按「越便宜越先查」排：先查引用是否存在（纯内存），
// 再查证据是否可复核（要读盘），最后查等级（纯比较）。现场跑起来时
// 绝大多数拒绝停在第一、二步，不会为一条幻觉结论去读几十兆产物。
func (g *Graph) Admit(c Conclusion) error {
	if strings.TrimSpace(c.Intent) == "" {
		return gateErr(CodeBadIntent, "结论没有指名意图")
	}
	g.mu.RLock()
	target, ok := g.nodes[c.Intent]
	alreadyClosed, wasClosed := g.closed[c.Intent]
	g.mu.RUnlock()
	if !ok {
		return gateErr(CodeBadIntent, "意图 %q 不在事实图里", c.Intent)
	}
	if wasClosed {
		return gateErr(CodeAlreadyClosed, "意图 %q 已被关闭过：%s", c.Intent, alreadyClosed)
	}

	facts, err := g.Subset(c.FactIDs)
	if err != nil {
		return err
	}

	if c.Closed {
		// 主张闭合就必须有证据，且证据必须现在还能复核。
		best := LevelNone
		for _, f := range facts {
			if len(f.Evidence) == 0 {
				return gateErr(CodeNoEvidence, "事实 %s 没有任何证据", f.ID)
			}
			for _, e := range f.Evidence {
				if err := e.Verify(); err != nil {
					return gateErr(CodeUnverifiable, "事实 %s 的证据不可复核: %v", f.ID, err)
				}
				if e.Level.rank() > best.rank() {
					best = e.Level
				}
			}
		}
		if !c.Level.Valid() {
			return gateErr(CodeLevelInflated, "主张闭合但没定级（只能是 L1/L2/L3）")
		}
		if c.Level.rank() > best.rank() {
			return gateErr(CodeLevelInflated,
				"结论主张 %s，证据最多支撑 %s（事实 %v）", c.Level, best, c.FactIDs)
		}
		if target.State == StateBlocked {
			return gateErr(CodeBadIntent, "意图 %q 已标记 blocked，不能直接闭合", c.Intent)
		}
	}

	// 变更类结论一律要人工确认：这条闸门不看你多自信，只看有没有人点过头。
	if !c.Confirmed && target.State == StateOpen && c.Closed && c.Level == LevelL3 {
		return gateErr(CodeNeedConfirm, "L3 结论（拿到内部权限）必须有人工确认")
	}

	return nil
}

// Close 在闸门放行之后真正关闭一个意图，并记下关闭它的结论。
func (g *Graph) Close(c Conclusion) error {
	if err := g.Admit(c); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.nodes[c.Intent]
	f.State = StateClosed
	f.ClosedBy = c.Text
	g.closed[c.Intent] = c.Text
	return nil
}

// Block 把一个意图标记为 blocked（缺条件，明确放弃）。
// 这不是失败，是把「打不动」写成可审计的状态，避免下一轮又从头试一遍。
func (g *Graph) Block(id, reason string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	f, ok := g.nodes[id]
	if !ok {
		return fmt.Errorf("事实 %s 不存在", id)
	}
	if f.State == StateClosed {
		return fmt.Errorf("事实 %s 已闭合，不能再标 blocked", id)
	}
	f.State = StateBlocked
	if reason != "" {
		f.ClosedBy = "blocked: " + reason
	}
	return nil
}

// Snapshot 返回可落盘的副本（排序后，便于 diff 与人工核对）。
func (g *Graph) Snapshot() []Fact {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make([]Fact, 0, len(g.order))
	for _, id := range g.order {
		out = append(out, *g.nodes[id])
	}
	return out
}

// Save 把图写到 path（JSON 数组）。先写临时文件再 rename：
// 半截写入的账本比没有账本更危险，它会让下一次运行以为事实已经记过了。
func (g *Graph) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(struct {
		Version int    `json:"version"`
		Facts   []Fact `json:"facts"`
	}{Version: 1, Facts: g.Snapshot()}, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Load 从 path 恢复图。文件不存在视为空图（首次跑），
// 但解析失败必须报错 —— 默默当成空图会把已有证据链丢掉再重写一遍。
func Load(path string) (*Graph, error) {
	g := New()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return g, nil
		}
		return nil, err
	}
	var wrap struct {
		Version int    `json:"version"`
		Facts   []Fact `json:"facts"`
	}
	if err := json.Unmarshal(b, &wrap); err != nil {
		return nil, fmt.Errorf("事实账本 %s 解析失败: %w", path, err)
	}
	for _, f := range wrap.Facts {
		cp := f
		cp.Level = cp.maxLevel() // 等级永远以证据为准，不采信文件里写的
		g.nodes[cp.ID] = &cp
		g.order = append(g.order, cp.ID)
		if cp.State == StateClosed {
			g.closed[cp.ID] = cp.ClosedBy
		}
	}
	return g, nil
}

// Stats 给出各状态计数，供启动横幅与报告头使用。
func (g *Graph) Stats() (open, closed, blocked int) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	for _, f := range g.nodes {
		switch f.State {
		case StateOpen:
			open++
		case StateClosed:
			closed++
		case StateBlocked:
			blocked++
		}
	}
	return
}
