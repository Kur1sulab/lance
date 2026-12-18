package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// /api/health 是兼容契约：service 必须继续是 lance（旧脚本、旧探活、旧 module/env/data
// 标识都靠它），展示身份只能追加 product/display_name，不能替换旧字段。
func TestHealthKeepsLanceServiceAndAddsMaixuDisplayIdentity(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)

	(&Server{}).health(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", rec.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("health response is not JSON: %v body=%q", err, rec.Body.String())
	}
	if got["ok"] != true {
		t.Errorf("ok = %#v, want true", got["ok"])
	}
	if got["service"] != "lance" {
		t.Errorf("service = %#v, want legacy technical identity \"lance\"", got["service"])
	}
	if got["product"] != "maixu" {
		t.Errorf("product = %#v, want \"maixu\"", got["product"])
	}
	if got["display_name"] != "脉序" {
		t.Errorf("display_name = %#v, want \"脉序\"", got["display_name"])
	}
	if _, ok := got["version"].(string); !ok {
		t.Errorf("version = %#v, want string", got["version"])
	}
}