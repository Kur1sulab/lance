package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Kur1sulab/lance/internal/action"
)

// GET /api/sapper/actions 是控制台动作清单的唯一数据源。
// 前端不再保存 kind 副本，所以这个接口必须完整暴露 specs 表：
// 少一条，UI 就少一条动作；多一条，UI 就会渲染出后端执行不了的动作。
func TestSapperActionsExposesSpecTable(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/sapper/actions", nil)
	(&Server{}).sapperActions(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("content-type = %q", got)
	}

	var body struct {
		Actions  []action.Spec `json:"actions"`
		Coverage struct {
			Have      int      `json:"have"`
			Total     int      `json:"total"`
			Uncovered []string `json:"uncovered"`
		} `json:"coverage"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Actions) != len(action.Kinds()) {
		t.Fatalf("actions = %d, want %d", len(body.Actions), len(action.Kinds()))
	}

	aliases := 0
	for _, spec := range body.Actions {
		if spec.Kind == "" || spec.Group == "" || spec.Executor == "" {
			t.Fatalf("incomplete spec exposed: %+v", spec)
		}
		if spec.AliasOf != "" {
			aliases++
		}
	}
	if aliases != len(action.Aliases()) {
		t.Fatalf("alias specs = %d, want %d", aliases, len(action.Aliases()))
	}

	// coverage 必须与 Registry 实算一致：面板上的「已接 N/M」只有一个来源，
	// handler 里再算一遍就等于给漂移留了后门。
	have, total := actionRegistry.Coverage()
	if body.Coverage.Have != have || body.Coverage.Total != total {
		t.Fatalf("coverage = %d/%d，Registry = %d/%d",
			body.Coverage.Have, body.Coverage.Total, have, total)
	}
	if body.Coverage.Total != len(action.Kinds()) {
		t.Fatalf("coverage.total = %d，动作表 = %d", body.Coverage.Total, len(action.Kinds()))
	}
	if body.Coverage.Have+len(body.Coverage.Uncovered) != body.Coverage.Total {
		t.Fatalf("coverage 不自洽：have=%d uncovered=%d total=%d",
			body.Coverage.Have, len(body.Coverage.Uncovered), body.Coverage.Total)
	}
	want := actionRegistry.Uncovered()
	if len(body.Coverage.Uncovered) != len(want) {
		t.Fatalf("uncovered = %v，Registry = %v", body.Coverage.Uncovered, want)
	}
	for i, k := range want {
		if body.Coverage.Uncovered[i] != string(k) {
			t.Fatalf("uncovered[%d] = %q，Registry = %q", i, body.Coverage.Uncovered[i], k)
		}
	}
}
