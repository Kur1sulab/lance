package sapper

import (
	"os"
	"strings"
	"sync"
)

// 三档模式。artex 原有逻辑的「下场」就是靠这个开关分级的：
//
//	off    —— 完全走 ARTEX 原生 planner 路径（旧行为，用于紧急回退）
//	shadow —— planner 照旧执行，但每次提案都会被记一次准入判决（只记账不拦）
//	gate   —— 提案必须过 gate 才能进 frontier；被拒的提案返回到 planner 的错误里
const (
	ModeOff    = "off"
	ModeShadow = "shadow"
	ModeGate   = "gate"
)

// Mode 读环境变量 LANCE_SAPPER_MODE，默认 shadow（安全：先记账，观察无误再收紧）。
func Mode() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("LANCE_SAPPER_MODE"))) {
	case ModeOff:
		return ModeOff
	case ModeGate:
		return ModeGate
	case ModeShadow, "":
		return ModeShadow
	default:
		return ModeShadow
	}
}

// AdmissionRequest 是提案方交给控制面的东西。Scope 决定写到哪张图。
type AdmissionRequest struct {
	Scope    string   `json:"scope"`
	Proposal Proposal `json:"proposal"`
}

// AdmissionDecision 是回给提案方的判决。
type AdmissionDecision struct {
	Allow    bool     `json:"allow"`
	Code     string   `json:"code,omitempty"`
	Reason   string   `json:"reason,omitempty"`
	IntentID string   `json:"intent_id,omitempty"`
	Missing  []string `json:"missing,omitempty"`
	Mode     string   `json:"mode"`
	// Shadow=true 表示「判决记下了，但这次不拦」。
	Shadow bool `json:"shadow,omitempty"`
}

var (
	hookMu sync.RWMutex
	hook   func(AdmissionRequest) AdmissionDecision
)

// SetAdmissionHook 由 server 启动时安装。nil 等价于 off。
func SetAdmissionHook(h func(AdmissionRequest) AdmissionDecision) {
	hookMu.Lock()
	defer hookMu.Unlock()
	hook = h
}

// Check 是 agent 工具路径调用的唯一入口。没有钩子时一律放行（保持旧行为）。
func Check(req AdmissionRequest) AdmissionDecision {
	hookMu.RLock()
	h := hook
	hookMu.RUnlock()
	if h == nil {
		return AdmissionDecision{Allow: true, Mode: ModeOff}
	}
	d := h(req)
	if d.Mode == "" {
		d.Mode = Mode()
	}
	return d
}

// scopeLocks 保证同一张图不会被并发写坏（HTTP 与 agent 路径可能同刻写）。
var scopeLocks sync.Map

func lockScope(scope string) func() {
	v, _ := scopeLocks.LoadOrStore(scope, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// Admit 以「加载-准入-落盘」的原子序列处理一次提案。root 为空走默认目录。
func Admit(root, scope string, p Proposal) (Verdict, *State, error) {
	unlock := lockScope(scope)
	defer unlock()
	st, err := Open(root, scope)
	if err != nil {
		return Verdict{}, nil, err
	}
	s, err := st.LoadOrInit("")
	if err != nil {
		return Verdict{}, nil, err
	}
	v, _ := s.Admit(p)
	if err := st.Save(s); err != nil {
		return v, s, err
	}
	return v, s, nil
}

// ObserveIntent 以原子序列记账一次执行结果（HTTP / CLI 用）。
func ObserveIntent(root, scope, intentID string, o Observation) (GuardDecision, *State, error) {
	unlock := lockScope(scope)
	defer unlock()
	st, err := Open(root, scope)
	if err != nil {
		return GuardDecision{}, nil, err
	}
	s, err := st.LoadOrInit("")
	if err != nil {
		return GuardDecision{}, nil, err
	}
	d := s.Observe(intentID, o)
	if err := st.Save(s); err != nil {
		return d, s, err
	}
	return d, s, nil
}

// VerifyClaim 以原子序列跑一遍验证阶梯。
func VerifyClaim(root, scope string, c Claim) (VerifyResult, *State, error) {
	unlock := lockScope(scope)
	defer unlock()
	st, err := Open(root, scope)
	if err != nil {
		return VerifyResult{}, nil, err
	}
	s, err := st.LoadOrInit("")
	if err != nil {
		return VerifyResult{}, nil, err
	}
	res := s.Verify(c)
	if err := st.Save(s); err != nil {
		return res, s, err
	}
	return res, s, nil
}

// RestartGraph 以原子序列重启一代。
func RestartGraph(root, scope, reason string) (RestartResult, *State, error) {
	unlock := lockScope(scope)
	defer unlock()
	st, err := Open(root, scope)
	if err != nil {
		return RestartResult{}, nil, err
	}
	s, err := st.LoadOrInit("")
	if err != nil {
		return RestartResult{}, nil, err
	}
	r := s.Restart(reason)
	if err := st.Save(s); err != nil {
		return r, s, err
	}
	return r, s, nil
}

// LoadState 读某张图（不存在时返回新图，不落盘）。
func LoadState(root, scope string) (*State, error) {
	st, err := Open(root, scope)
	if err != nil {
		return nil, err
	}
	return st.LoadOrInit("")
}
