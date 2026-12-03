package exec

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Kur1sulab/lance/orchestrator/internal/action"
)

// Executor 是一个动作执行器插件。
//
// 三方法的契约：
//   - Name 必须与 action.Spec.Executor 里的路由名一致，Registry 靠它建索引；
//   - Kinds 声明本执行器接受哪些动作，注册时展开成 Kind→Executor 表；
//   - Do 无论成败都返回 Result（失败用 VerdictError），不抛异常 ——
//     一个动作失败不该中断整条编排链。
//
// 为什么要有这层：动作空间扩到六类之后，把「谁去干」硬编码在 switch 里
// 会让每加一个动作都要动执行函数。改成路由表之后，新增能力=实现一个新
// 执行器+注册，主流程一行不用改；同时也把「AI 只能落到已注册的执行器」
// 变成结构上的保证，而不是靠人记得改 switch。
type Executor interface {
	Name() string
	Kinds() []action.Kind
	Do(ctx context.Context, a action.Action) Result
}

// Registry 是执行器路由表。构造后只读，可以并发调用。
type Registry struct {
	byName map[string]Executor
	byKind map[action.Kind]Executor
	names  []string
}

// NewRegistry 注册一批执行器。会在注册期就暴露三类配置错误，
// 而不是等现场跑到一半才发现动作用不了：
//  1. 名字为空或重复
//  2. 声明的 Kind 不存在于 action 表（拼写错误）
//  3. 两个执行器抢同一个 Kind（路由不确定，必须由人裁决）
func NewRegistry(es ...Executor) (*Registry, error) {
	r := &Registry{
		byName: make(map[string]Executor, len(es)),
		byKind: make(map[action.Kind]Executor, len(es)*4),
	}
	for _, e := range es {
		if e == nil {
			return nil, fmt.Errorf("注册了 nil 执行器")
		}
		name := strings.TrimSpace(e.Name())
		if name == "" {
			return nil, fmt.Errorf("执行器没有名字，无法路由")
		}
		if _, dup := r.byName[name]; dup {
			return nil, fmt.Errorf("执行器 %q 重复注册", name)
		}
		kinds := e.Kinds()
		if len(kinds) == 0 {
			return nil, fmt.Errorf("执行器 %q 没有声明任何动作", name)
		}
		for _, k := range kinds {
			if _, ok := action.SpecOf(k); !ok {
				return nil, fmt.Errorf("执行器 %q 声明了不存在的动作 %q", name, k)
			}
			if prev, taken := r.byKind[k]; taken {
				return nil, fmt.Errorf("动作 %q 被 %q 和 %q 同时认领，路由不确定",
					k, prev.Name(), name)
			}
			r.byKind[k] = e
		}
		r.byName[name] = e
		r.names = append(r.names, name)
	}
	sort.Strings(r.names)
	return r, nil
}

// ExecutorFor 按动作查执行器。
func (r *Registry) ExecutorFor(k action.Kind) (Executor, bool) {
	if r == nil {
		return nil, false
	}
	e, ok := r.byKind[k]
	return e, ok
}

// ByName 按名字查执行器（命令行/测试用）。
func (r *Registry) ByName(name string) (Executor, bool) {
	if r == nil {
		return nil, false
	}
	e, ok := r.byName[name]
	return e, ok
}

// Names 返回已注册执行器名（已排序）。
func (r *Registry) Names() []string {
	if r == nil {
		return nil
	}
	out := make([]string, len(r.names))
	copy(out, r.names)
	return out
}

// Uncovered 返回动作表里有、但没有执行器认领的动作。
//
// 这个列表不是「错误」，是**待接能力的账本**：编排层会照常接收模型给出的
// 这些动作（校验通过），但执行时明确报「未接入」，绝不假装成功。
// 把没测/没接的东西写成已完成，是这类工具最容易骗到自己的地方。
func (r *Registry) Uncovered() []action.Kind {
	var out []action.Kind
	for _, k := range action.Kinds() {
		if _, ok := r.ExecutorFor(k); !ok {
			out = append(out, k)
		}
	}
	return out
}

// Coverage 返回已接动作 / 总动作，供启动横幅与文档生成使用。
func (r *Registry) Coverage() (have, total int) {
	total = len(action.Kinds())
	return total - len(r.Uncovered()), total
}

// Do 路由并执行一个动作。
//
// 这里是 AI 与目标之间的最后一道闸：即使调用方漏了校验，也在这里补一次
// Validate，并且只认已注册的执行器。任何一步不满足都返回 error 型 Result，
// 不会「尽力执行」。
func (r *Registry) Do(ctx context.Context, a action.Action) Result {
	sig := string(a.Kind)
	if s, ok := action.SpecOf(a.Kind); ok && len(s.Required) > 0 {
		parts := make([]string, 0, len(s.Required))
		for _, k := range s.Required {
			parts = append(parts, a.Args[k])
		}
		sig += ":" + strings.Join(parts, ":")
	}

	if err := a.Validate(); err != nil {
		return Result{Signature: sig, Kind: string(a.Kind), Verdict: VerdictError,
			Detail: "非法动作: " + err.Error()}
	}

	e, ok := r.ExecutorFor(a.Kind)
	if !ok {
		return Result{Signature: sig, Kind: string(a.Kind), Verdict: VerdictError,
			Detail: fmt.Sprintf("动作 %s 尚未接入执行器（executor=%s），本轮不作任何调用",
				a.Kind, a.Route())}
	}
	res := e.Do(ctx, a)
	// 执行器漏填的字段在这里补齐，保证落盘记录永远能定位到是哪条动作。
	if res.Kind == "" {
		res.Kind = string(a.Kind)
	}
	if res.Signature == "" {
		res.Signature = sig
	}
	return res
}

// ------------------------------------------------------------------ 内置执行器

// Meta 处理不改目标的元动作：重新规划、提问、收工。
// 它不调用任何外部程序，所以永远不该把目标状态写进自己的产物。
type Meta struct{}

func (Meta) Name() string { return "meta" }

func (Meta) Kinds() []action.Kind {
	return []action.Kind{
		action.KindMetaThink, action.KindMetaAsk,
		action.KindMetaStop, action.KindStop,
	}
}

func (Meta) Do(ctx context.Context, a action.Action) Result {
	res := Result{Signature: string(a.Kind), Kind: string(a.Kind)}
	switch a.Kind {
	case action.KindMetaStop, action.KindStop:
		res.Verdict = VerdictReproduced
		res.Detail = "收工：" + a.Why
	case action.KindMetaAsk:
		res.Verdict = VerdictUnverified
		res.Detail = "等人工回答：" + a.Args["question"]
	case action.KindMetaThink:
		res.Verdict = VerdictUnverified
		res.Detail = "要求重新规划：" + a.Why
	default:
		res.Verdict = VerdictError
		res.Detail = "meta 执行器不认识 " + string(a.Kind)
	}
	return res
}

// Manual 处理 verify_manual：编排层只登记，不动目标。
// 存在的意义是让「这条得人看」成为一个显式的、可统计的动作，
// 而不是散落在注释里的一句话。
type Manual struct{}

func (Manual) Name() string { return "manual" }

func (Manual) Kinds() []action.Kind { return []action.Kind{action.KindVerifyManual} }

func (Manual) Do(ctx context.Context, a action.Action) Result {
	detail := "已登记待人工复核：" + a.Args["id"]
	if note := strings.TrimSpace(a.Args["note"]); note != "" {
		detail += "（" + note + "）"
	}
	return Result{Signature: "verify_manual:" + a.Args["id"], Kind: string(a.Kind),
		Verdict: VerdictUnverified, Detail: detail}
}
