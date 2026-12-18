package sapper

import (
	"encoding/json"
	"os"
	"testing"
)

// Policy 的 JSON 解析必须区分「budget_steps 缺失」与「显式 0」。
func TestPolicyBudgetStepsPresence(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int
	}{
		{"missing", `{"max_strikes":3}`, DefaultPolicy().BudgetSteps},
		{"null", `{"max_strikes":3,"budget_steps":null}`, DefaultPolicy().BudgetSteps},
		{"explicit zero", `{"max_strikes":3,"budget_steps":0}`, 0},
		{"explicit value", `{"max_strikes":3,"budget_steps":12}`, 12},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var p Policy
			if err := json.Unmarshal([]byte(tc.body), &p); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			s := &State{Policy: p}
			s.normalizeLoaded()
			if s.Policy.BudgetSteps != tc.want {
				t.Fatalf("BudgetSteps = %d, want %d", s.Policy.BudgetSteps, tc.want)
			}
		})
	}
}

// 显式 0 落盘后重新读回仍是 0，缺字段的老状态仍补默认。
func TestLoadKeepsExplicitZeroBudget(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, "scope")
	if err != nil {
		t.Fatal(err)
	}
	raw := `{"version":1,"scope":"scope","policy":{"budget_steps":0,"max_strikes":3}}`
	if err := os.WriteFile(st.Path(), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.Policy.BudgetSteps != 0 {
		t.Fatalf("BudgetSteps = %d, want 0", loaded.Policy.BudgetSteps)
	}

	legacy := `{"version":1,"scope":"scope","policy":{"max_strikes":3}}`
	if err := os.WriteFile(st.Path(), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err = st.Load()
	if err != nil {
		t.Fatalf("load legacy: %v", err)
	}
	if loaded.Policy.BudgetSteps != DefaultPolicy().BudgetSteps {
		t.Fatalf("legacy BudgetSteps = %d, want %d", loaded.Policy.BudgetSteps, DefaultPolicy().BudgetSteps)
	}
}
