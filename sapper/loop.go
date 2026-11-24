package sapper

import (
	"context"
	"fmt"
)

// Executor 是执行层的接口。控制面永远不知道执行者是 ARTEX 的 worker、litmus2、
// 还是人手敲的 nmap —— 它只吃 Observation。这条边界与 sapper 的
// commander/executor/verifier 三权分立一致。
type Executor interface {
	Execute(ctx context.Context, it *Intent) (Observation, error)
}

// ExecutorFunc 让函数直接当 Executor（CLI 与测试用）。
type ExecutorFunc func(ctx context.Context, it *Intent) (Observation, error)

func (f ExecutorFunc) Execute(ctx context.Context, it *Intent) (Observation, error) {
	return f(ctx, it)
}

// TickResult 是一步的完整回执，UI 与日志都读它。
type TickResult struct {
	Step        int            `json:"step"`
	Picked      *Intent        `json:"picked,omitempty"`
	Outcome     string         `json:"outcome,omitempty"`
	Decision    *GuardDecision `json:"decision,omitempty"`
	Verify      *VerifyResult  `json:"verify,omitempty"`
	Restart     *RestartResult `json:"restart,omitempty"`
	Convergence Convergence    `json:"convergence"`
	Note        string         `json:"note,omitempty"`
}

// Engine 把「选意图 → 执行 → 归一化 → 记账」串成一步。它不含任何模型调用：
// 决策来自状态机，执行来自 Executor，模型只在 Executor 内部可选出现。
type Engine struct {
	Store       *Store
	State       *State
	Exec        Executor
	Classes     []string // 要收敛覆盖的类别
	AutoRestart bool     // 停滞时是否自动重启
}

func NewEngine(st *Store, s *State, exec Executor) *Engine {
	return &Engine{Store: st, State: s, Exec: exec, AutoRestart: true}
}

func (e *Engine) save() error {
	if e.Store == nil || e.State == nil {
		return nil
	}
	return e.Store.Save(e.State)
}

// Tick 推进一步。没有可执行前沿时返回带 Convergence 的空回执，不报错。
func (e *Engine) Tick(ctx context.Context) (TickResult, error) {
	if e.State == nil {
		return TickResult{}, fmt.Errorf("engine 没有状态")
	}
	s := e.State
	res := TickResult{Step: s.Step + 1}

	if e.Exec == nil {
		return res, fmt.Errorf("engine 没有执行器")
	}

	conv := s.Converge(e.Classes)
	res.Convergence = conv
	if conv.Converged {
		res.Note = "已收敛：" + conv.Reason
		return res, nil
	}
	picks := s.Pick(1)
	if len(picks) == 0 {
		// 前沿抽干或被禁：若停滞且允许，重启一次换角度。
		if e.AutoRestart && s.Counters.StallStreak > 0 {
			r := s.Restart("前沿抽干且存在停滞")
			res.Restart = &r
			res.Convergence = s.Converge(e.Classes)
			_ = e.save()
			res.Note = "前沿抽干 → 已重启"
			return res, nil
		}
		res.Note = "前沿为空"
		return res, nil
	}
	it := picks[0]
	it.State = StateRunning
	it.Updated = now()
	_ = e.save() // 先落 running，崩溃后能看见「谁在跑」

	obs, err := e.Exec.Execute(ctx, it)
	if err != nil {
		obs = Observation{Outcome: OutcomeFailure, Detail: err.Error()}
	}
	// 主张先过阶梯；不过关就按误报记账（P1 验证阶梯 + 误报拦截）。
	if obs.Claim != nil {
		v := s.Verify(*obs.Claim)
		res.Verify = &v
		if !v.Pass {
			obs.Outcome = OutcomeFalseClaim
			if obs.Detail == "" {
				obs.Detail = v.Reason
			}
		}
	}
	d := s.Observe(it.ID, obs)
	res.Picked = it
	res.Outcome = d.Outcome
	res.Decision = &d

	if d.NeedRestart && e.AutoRestart {
		r := s.Restart(fmt.Sprintf("连续 %d 步无新增事实", d.StallStreak))
		res.Restart = &r
	}
	res.Convergence = s.Converge(e.Classes)
	if err := e.save(); err != nil {
		return res, err
	}
	return res, nil
}

// Run 连续推进，直到收敛/预算耗尽/达到步数上限。返回每步回执。
func (e *Engine) Run(ctx context.Context, maxSteps int) ([]TickResult, error) {
	if maxSteps <= 0 {
		maxSteps = 20
	}
	var out []TickResult
	for i := 0; i < maxSteps; i++ {
		r, err := e.Tick(ctx)
		if err != nil {
			return out, err
		}
		out = append(out, r)
		if r.Convergence.Converged {
			break
		}
		if r.Picked == nil && r.Restart == nil {
			break // 无事可做
		}
	}
	return out, nil
}
