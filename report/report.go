// Package report renders verified finding reports and task-level Markdown
// snapshots from the exploration graph (docs §15 P5).
package report

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Kur1sulab/lance/db"
)

// Input bundles what the report needs.
type Input struct {
	Title       string
	Goal        string
	GeneratedAt time.Time
	AssetCounts map[string]int
	// Graph is the task's exploration graph. The renderer deliberately emits
	// only node IDs and a review status, never the payload.
	Graph []*db.Node
	// Facts is an explicit alias for callers that collect only fact nodes. When
	// Graph is empty, Facts is used; Findings remains for API compatibility with
	// the original task report endpoint.
	Facts        []*db.Node
	Findings     []*db.Node
	Decision     *DecisionSnapshot
	EvidenceGate *EvidenceGateSnapshot
}

// DecisionSnapshot mirrors the seven-field Decision contract owned by the
// orchestrator. It is intentionally a report-layer type: the orchestrator's
// fact package is internal and a report must remain able to read a persisted
// decision.json without importing that package.
type DecisionSnapshot struct {
	Status           string   `json:"status"`
	CompletionReason string   `json:"completion_reason"`
	FinalText        string   `json:"final_text"`
	EvidenceVerified bool     `json:"evidence_verified"`
	EvidenceRefs     []string `json:"evidence_refs"`
	ClosedFacts      []string `json:"closed_facts"`
	MissingChecks    []string `json:"missing_checks"`
}

// EvidenceGateSnapshot is the stable, timestamp-free part of
// db.VerificationMetrics. GeneratedAt is intentionally not copied: a task
// snapshot must be byte-identical when rendered twice from the same input.
type EvidenceGateSnapshot struct {
	Total               int     `json:"total"`
	Verified            int     `json:"verified"`
	Refuted             int     `json:"refuted"`
	Unreproducible      int     `json:"unreproducible"`
	Unverified          int     `json:"unverified"`
	Replayable          int     `json:"replayable"`
	ReplayAttempts      int     `json:"replay_attempts"`
	ReplaySuccess       int     `json:"replay_success"`
	ReplaySample        int     `json:"replay_sample"`
	FalsePositiveSample int     `json:"false_positive_sample"`
	ReplayableRate      float64 `json:"replayable_rate"`
	FalsePositiveRate   float64 `json:"false_positive_rate"`
	GroundTruthOnly     bool    `json:"ground_truth_only"`
	Rule                string  `json:"rule"`
}

// EvidenceGateFromMetrics copies the deterministic portion of database gate
// metrics into the report contract. In particular, it drops GeneratedAt.
func EvidenceGateFromMetrics(m db.VerificationMetrics) EvidenceGateSnapshot {
	return EvidenceGateSnapshot{
		Total: m.Total, Verified: m.Verified, Refuted: m.Refuted,
		Unreproducible: m.Unreproducible, Unverified: m.Unverified,
		Replayable: m.Replayable, ReplayAttempts: m.ReplayAttempts,
		ReplaySuccess: m.ReplaySuccess, ReplaySample: m.ReplaySample,
		FalsePositiveSample: m.FalsePositiveSample,
		ReplayableRate:      m.ReplayableRate, FalsePositiveRate: m.FalsePositiveRate,
		GroundTruthOnly: m.GroundTruthOnly, Rule: m.Rule,
	}
}

// Decision is kept as a short alias for callers that use the persisted
// decision.json name directly.
type Decision = DecisionSnapshot

type findingView struct {
	VulnClass string
	Name      string
	Severity  string
	Summary   string
	PoC       string
}

func parseFinding(n *db.Node) findingView {
	var p struct {
		VulnClass string `json:"vulnclass"`
		Name      string `json:"name"`
		Severity  string `json:"severity"`
		Summary   string `json:"summary"`
		Evidence  struct {
			PoC string `json:"poc"`
		} `json:"evidence"`
	}
	_ = json.Unmarshal(n.Payload, &p)
	return findingView{p.VulnClass, p.Name, p.Severity, p.Summary, p.Evidence.PoC}
}

var sevRank = map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3, "": 4}

type taskSnapshotStatus string

const (
	statusWithMaterial  taskSnapshotStatus = "有材料待核"
	statusNeedsMaterial taskSnapshotStatus = "待补材料"
	statusUnreadable    taskSnapshotStatus = "记录不可读"
)

type taskSnapshotRecord struct {
	id     int64
	status taskSnapshotStatus
}

// Markdown renders a task-level handover snapshot. Findings here are raw
// exploration-graph records, not findings that passed the verification gate.
// Keep this renderer deliberately narrow: it may expose node IDs and a fixed
// review status, never the graph payload itself. Decision and gate metrics are
// rendered as their explicit, deterministic contracts.
func Markdown(in Input) string {
	nodes := in.Graph
	if len(nodes) == 0 {
		nodes = in.Facts
	}
	if len(nodes) == 0 {
		nodes = in.Findings
	}

	records := make([]taskSnapshotRecord, 0, len(nodes))
	counts := map[taskSnapshotStatus]int{
		statusWithMaterial:  0,
		statusNeedsMaterial: 0,
		statusUnreadable:    0,
	}
	for _, node := range nodes {
		record := taskSnapshotRecord{}
		if node == nil {
			record.status = statusUnreadable
		} else {
			record.id = node.ID
			record.status = classifyTaskSnapshotPayload(node.Payload)
		}
		records = append(records, record)
		counts[record.status]++
	}

	sort.Slice(records, func(i, j int) bool {
		if records[i].id != records[j].id {
			return records[i].id < records[j].id
		}
		return taskSnapshotStatusRank(records[i].status) < taskSnapshotStatusRank(records[j].status)
	})

	var b strings.Builder
	b.WriteString("# Lance 任务核对单\n\n")
	fmt.Fprintf(&b, "- 本页记录：%d\n", len(records))
	fmt.Fprintf(&b, "- 有材料待核：%d\n", counts[statusWithMaterial])
	fmt.Fprintf(&b, "- 待补材料：%d\n", counts[statusNeedsMaterial])
	fmt.Fprintf(&b, "- 记录不可读：%d\n\n", counts[statusUnreadable])
	b.WriteString("> 本页是探索图记录快照，不是验证闸门结论。对外交付请使用 `GET /api/exploration/findings/export`，该接口只包含 verified 记录。\n\n")

	b.WriteString("## 事实图\n\n")
	if len(records) == 0 {
		b.WriteString("没有可列出的图记录。\n")
	} else {
		for _, record := range records {
			fmt.Fprintf(&b, "- 节点 #%d：%s\n", record.id, record.status)
		}
	}

	if in.Decision != nil {
		b.WriteString("\n## 决策\n\n")
		fmt.Fprintf(&b, "- 状态：%s\n", nz(in.Decision.Status, "unknown"))
		fmt.Fprintf(&b, "- 完成原因：%s\n", nz(in.Decision.CompletionReason, "未提供"))
		fmt.Fprintf(&b, "- 最终文本：%s\n", nz(in.Decision.FinalText, "未提供"))
		fmt.Fprintf(&b, "- 证据已验证：%t\n", in.Decision.EvidenceVerified)
		writeSnapshotList(&b, "证据引用", in.Decision.EvidenceRefs)
		writeSnapshotList(&b, "已闭合事实", in.Decision.ClosedFacts)
		writeSnapshotList(&b, "缺失检查", in.Decision.MissingChecks)
	}

	if in.EvidenceGate != nil {
		m := in.EvidenceGate
		b.WriteString("\n## 证据闸门结果\n\n")
		fmt.Fprintf(&b, "- 总数：%d\n", m.Total)
		fmt.Fprintf(&b, "- verified：%d\n", m.Verified)
		fmt.Fprintf(&b, "- refuted：%d\n", m.Refuted)
		fmt.Fprintf(&b, "- unreproducible：%d\n", m.Unreproducible)
		fmt.Fprintf(&b, "- unverified：%d\n", m.Unverified)
		fmt.Fprintf(&b, "- 可重放：%d（尝试 %d 次，成功 %d 次）\n", m.Replayable, m.ReplayAttempts, m.ReplaySuccess)
		fmt.Fprintf(&b, "- 可重放率：%.4f\n", m.ReplayableRate)
		fmt.Fprintf(&b, "- 误报率：%.4f\n", m.FalsePositiveRate)
		fmt.Fprintf(&b, "- 判定来源：%t（true 表示仅接受环境 ground-truth）\n", m.GroundTruthOnly)
		fmt.Fprintf(&b, "- 规则：%s\n", nz(m.Rule, "未提供"))
	}
	return b.String()
}

func writeSnapshotList(b *strings.Builder, label string, values []string) {
	fmt.Fprintf(b, "- %s：", label)
	if len(values) == 0 {
		b.WriteString("无\n")
		return
	}
	// Copy before sorting so rendering never mutates the persisted decision.
	items := append([]string(nil), values...)
	sort.Strings(items)
	b.WriteString(strings.Join(items, "、"))
	b.WriteByte('\n')
}

func taskSnapshotStatusRank(status taskSnapshotStatus) int {
	switch status {
	case statusWithMaterial:
		return 0
	case statusNeedsMaterial:
		return 1
	case statusUnreadable:
		return 2
	default:
		return 3
	}
}

func classifyTaskSnapshotPayload(payload json.RawMessage) taskSnapshotStatus {
	trimmed := strings.TrimSpace(string(payload))
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return statusUnreadable
	}

	var object map[string]json.RawMessage
	if err := json.Unmarshal(payload, &object); err != nil || object == nil {
		return statusUnreadable
	}
	if mapHasMaterial(object["evidence"]) {
		return statusWithMaterial
	}
	return statusNeedsMaterial
}

func mapHasMaterial(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return false
	}

	switch trimmed[0] {
	case '"':
		var value string
		return json.Unmarshal(raw, &value) == nil && strings.TrimSpace(value) != ""
	case '{':
		var object map[string]json.RawMessage
		if json.Unmarshal(raw, &object) != nil {
			return false
		}
		for _, value := range object {
			if mapHasMaterial(value) {
				return true
			}
		}
		return false
	case '[':
		var values []json.RawMessage
		if json.Unmarshal(raw, &values) != nil {
			return false
		}
		for _, value := range values {
			if mapHasMaterial(value) {
				return true
			}
		}
		return false
	default:
		// Non-null scalar evidence is still material, including false or 0.
		var value any
		return json.Unmarshal(raw, &value) == nil && value != nil
	}
}

func nz(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}
