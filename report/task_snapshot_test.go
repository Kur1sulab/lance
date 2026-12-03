package report

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Kur1sulab/lance/db"
)

// These are graph records, not rows from the verification gate. Even a graph
// author who claims verification must not turn this snapshot into a verdict.
func TestTaskSnapshotFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/task-notebook.json")
	if err != nil {
		t.Fatal(err)
	}
	var nodes []*db.Node
	if err := json.Unmarshal(raw, &nodes); err != nil {
		t.Fatal(err)
	}
	in := Input{
		Title:       "交接样例",
		GeneratedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		Graph:       nodes,
		Decision: &DecisionSnapshot{
			Status: "partial", CompletionReason: "missing_evidence",
			FinalText: "需要补充环境复核", EvidenceVerified: false,
			EvidenceRefs: []string{"e-2", "e-1"}, ClosedFacts: []string{"fact-2", "fact-1"},
			MissingChecks: []string{"replay", "ground_truth"},
		},
		EvidenceGate: &EvidenceGateSnapshot{
			Total: 3, Verified: 1, Refuted: 1, Unreproducible: 0, Unverified: 1,
			Replayable: 1, ReplayAttempts: 2, ReplaySuccess: 1, ReplaySample: 1,
			FalsePositiveSample: 2, ReplayableRate: 1, FalsePositiveRate: 0.5,
			GroundTruthOnly: true, Rule: "只接受环境 ground-truth",
		},
	}
	got := Markdown(in)
	if second := Markdown(in); got != second {
		t.Fatal("同一输入重复渲染结果不一致")
	}
	for _, want := range []string{
		"# Lance 任务核对单", "本页记录：3", "有材料待核：1", "待补材料：1", "记录不可读：1",
		"## 事实图", "节点 #17", "节点 #18", "节点 #19", "/api/exploration/findings/export",
		"## 决策", "状态：partial", "完成原因：missing_evidence", "证据引用：e-1、e-2",
		"## 证据闸门结果", "verified：1", "可重放率：1.0000", "判定来源：true",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("核对单缺少 %q", want)
		}
	}
	for _, forbidden := range []string{"已确认漏洞", "RAW-CONTENT-CANARY", "RAW-NAME-CANARY", "RAW-SUMMARY-CANARY", "全部为 verified"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("核对单不应输出 %q", forbidden)
		}
	}
	// Reading the same set in another order must not change the handover.
	nodes[0], nodes[2] = nodes[2], nodes[0]
	if want := Markdown(in); got != want {
		t.Error("输入顺序改变了核对单")
	}
}

func TestTaskSnapshotEmptyIsNotAllClear(t *testing.T) {
	got := Markdown(Input{})
	if !strings.Contains(got, "本页记录：0") || !strings.Contains(got, "没有可列出的图记录") || strings.Contains(got, "未发现漏洞") {
		t.Fatalf("空快照与安全结论未区分：\n%s", got)
	}
}
