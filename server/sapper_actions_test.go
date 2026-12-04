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
		Actions []action.Spec `json:"actions"`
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
}
