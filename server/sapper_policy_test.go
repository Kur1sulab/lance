package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Kur1sulab/lance/sapper"
)

// writeSidecarRaw 落一份「真实 sidecar JSON」：不是用 NewState 走出来的，
// 而是像老状态文件那样直接写在盘上，字段是否出现完全由测试控制。
func writeSidecarRaw(t *testing.T, scope, policyJSON string) string {
	t.Helper()
	oldRoot := sapper.DefaultRoot
	t.Cleanup(func() { sapper.DefaultRoot = oldRoot })
	sapper.DefaultRoot = t.TempDir()

	store, err := sapper.Open("", scope)
	if err != nil {
		t.Fatalf("open sapper store: %v", err)
	}
	body := `{
  "version": 1,
  "scope": "` + scope + `",
  "goal": "goal",
  "facts": {},
  "intents": {},
  "order": [],
  "bans": {},
  "trace": [],
  "counters": {},
  "policy": ` + policyJSON + `,
  "next_fact": 1,
  "next_intent": 1
}`
	if err := os.WriteFile(store.Path(), []byte(body), 0o644); err != nil {
		t.Fatalf("write sidecar: %v", err)
	}
	return scope
}

// 显式 budget_steps=0 是「不设步数闸」，不是「没写预算」。LoadState 不得把
// 它改写成默认 80，否则 API 载荷里的 policy.budget_steps 永远是 80，
// 前端按 policy 判 provenance / 0 预算的分支就永远走不到。
func TestBuildDTOKeepsExplicitZeroBudgetSteps(t *testing.T) {
	scope := writeSidecarRaw(t, "sapper-zero-budget", `{
    "max_strikes": 3,
    "family_ban_rounds": 1,
    "coverage_n": 4,
    "budget_steps": 0,
    "budget_cost": 0,
    "max_intents_per_round": 3,
    "require_commitment": true,
    "stall_threshold": 8,
    "require_scope_check": true
  }`)

	st, err := sapper.LoadState("", scope)
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	if st.Policy.BudgetSteps != 0 {
		t.Fatalf("LoadState Policy.BudgetSteps = %d, want 0 (explicit zero preserved)", st.Policy.BudgetSteps)
	}

	merged, _, err := mergedState(nil, scope)
	if err != nil {
		t.Fatalf("mergedState: %v", err)
	}
	if merged.Policy.BudgetSteps != 0 {
		t.Fatalf("mergedState Policy.BudgetSteps = %d, want 0", merged.Policy.BudgetSteps)
	}

	dto := buildDTO(nil, scope)
	if !dto.HasSidecar {
		t.Error("HasSidecar = false, want true for a real sidecar file")
	}
	if dto.Policy.BudgetSteps != 0 {
		t.Fatalf("buildDTO Policy.BudgetSteps = %d, want 0", dto.Policy.BudgetSteps)
	}

	// API 原样返回：序列化后的载荷里 budget_steps 必须是 0，不能是默认 80。
	body, err := json.Marshal(dto)
	if err != nil {
		t.Fatalf("marshal dto: %v", err)
	}
	if !strings.Contains(string(body), `"budget_steps":0`) {
		t.Fatalf("API payload dropped explicit zero: %s", snippetBudget(string(body)))
	}
	if !strings.Contains(string(body), `"has_sidecar":true`) {
		t.Fatalf("API payload lost has_sidecar=true: %s", snippetBudget(string(body)))
	}
}

// 兼容旧 JSON：policy 里根本没有 budget_steps 字段时仍补默认 80。
func TestBuildDTOFillsDefaultBudgetStepsWhenFieldMissing(t *testing.T) {
	scope := writeSidecarRaw(t, "sapper-legacy-policy", `{
    "max_strikes": 3,
    "family_ban_rounds": 1,
    "coverage_n": 4,
    "budget_cost": 0,
    "max_intents_per_round": 3,
    "require_commitment": true,
    "stall_threshold": 8,
    "require_scope_check": true
  }`)

	st, err := sapper.LoadState("", scope)
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	if st.Policy.BudgetSteps != sapper.DefaultPolicy().BudgetSteps {
		t.Fatalf("LoadState Policy.BudgetSteps = %d, want default %d",
			st.Policy.BudgetSteps, sapper.DefaultPolicy().BudgetSteps)
	}

	dto := buildDTO(nil, scope)
	if !dto.HasSidecar {
		t.Error("HasSidecar = false, want true for a real sidecar file")
	}
	if dto.Policy.BudgetSteps != sapper.DefaultPolicy().BudgetSteps {
		t.Fatalf("buildDTO Policy.BudgetSteps = %d, want default %d",
			dto.Policy.BudgetSteps, sapper.DefaultPolicy().BudgetSteps)
	}
}

// 显式 0 存回去再读回来仍然是 0（Save→Load 不能把它洗成 80）。
func TestPolicyExplicitZeroSurvivesSaveLoad(t *testing.T) {
	oldRoot := sapper.DefaultRoot
	t.Cleanup(func() { sapper.DefaultRoot = oldRoot })
	sapper.DefaultRoot = t.TempDir()

	scope := "sapper-zero-roundtrip"
	store, err := sapper.Open("", scope)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	st := sapper.NewState(scope, "goal")
	st.Policy.BudgetSteps = 0
	if err := store.Save(st); err != nil {
		t.Fatalf("save: %v", err)
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.Policy.BudgetSteps != 0 {
		t.Fatalf("BudgetSteps after Save→Load = %d, want 0", loaded.Policy.BudgetSteps)
	}

	// 再存一遍（Snapshot 也是 marshal+unmarshal 的深拷贝）仍然保持 0。
	snap := loaded.Snapshot()
	if snap.Policy.BudgetSteps != 0 {
		t.Fatalf("BudgetSteps after Snapshot = %d, want 0", snap.Policy.BudgetSteps)
	}
}

// POST /api/sapper/policy 的显式 0 也要落盘，读回来是 0 而不是 80。
func TestSapperPolicyEndpointAcceptsExplicitZeroBudget(t *testing.T) {
	oldRoot := sapper.DefaultRoot
	t.Cleanup(func() { sapper.DefaultRoot = oldRoot })
	sapper.DefaultRoot = t.TempDir()

	scope := "sapper-policy-api-zero"
	req := httptest.NewRequest(http.MethodPost, "/api/sapper/policy",
		strings.NewReader(`{"task":"`+scope+`","budget_steps":0}`))
	rec := httptest.NewRecorder()
	(&Server{}).sapperPolicy(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	dto := buildDTO(nil, scope)
	if !dto.HasSidecar {
		t.Error("HasSidecar = false, want true after policy write")
	}
	if dto.Policy.BudgetSteps != 0 {
		t.Fatalf("buildDTO Policy.BudgetSteps = %d, want 0", dto.Policy.BudgetSteps)
	}
}

// 缺省 budget_steps 字段的 PATCH 不能把已存在的预算清零。
func TestSapperPolicyEndpointKeepsBudgetWhenFieldOmitted(t *testing.T) {
	oldRoot := sapper.DefaultRoot
	t.Cleanup(func() { sapper.DefaultRoot = oldRoot })
	sapper.DefaultRoot = t.TempDir()

	scope := "sapper-policy-api-keep"
	store, err := sapper.Open("", scope)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	st := sapper.NewState(scope, "goal")
	st.Policy.BudgetSteps = 12
	if err := store.Save(st); err != nil {
		t.Fatalf("save: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/sapper/policy",
		strings.NewReader(`{"task":"`+scope+`","stall_threshold":9}`))
	rec := httptest.NewRecorder()
	(&Server{}).sapperPolicy(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	dto := buildDTO(nil, scope)
	if dto.Policy.BudgetSteps != 12 {
		t.Fatalf("buildDTO Policy.BudgetSteps = %d, want 12 (untouched)", dto.Policy.BudgetSteps)
	}
	if dto.Policy.StallThreshold != 9 {
		t.Fatalf("buildDTO Policy.StallThreshold = %d, want 9", dto.Policy.StallThreshold)
	}
}

func snippetBudget(s string) string {
	const window = 160
	if i := strings.Index(s, `"policy"`); i >= 0 {
		end := i + window
		if end > len(s) {
			end = len(s)
		}
		return s[i:end]
	}
	if len(s) > window {
		return s[:window]
	}
	return s
}
