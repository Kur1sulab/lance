// Package exec 是编排层对执行器路由表的门面。
//
// 实现已上移到根模块 internal/exec：控制台的 GET /api/sapper/actions 要报
// 真实的动作覆盖率，而 Go 的 internal 规则不允许根模块反向 import
// orchestrator/internal/*。把 Registry 放在根模块，编排 CLI 与控制台就能
// 用同一份代码、同一套内置执行器算覆盖率，两边不可能漂移。
//
// 这里只做类型别名，orchestrator 里的 import 路径与调用点保持不变。
package exec

import rootexec "github.com/Kur1sulab/lance/internal/exec"

type (
	Result   = rootexec.Result
	Verdict  = rootexec.Verdict
	Signal   = rootexec.Signal
	Runner   = rootexec.Runner
	Executor = rootexec.Executor
	Registry = rootexec.Registry
	Meta     = rootexec.Meta
	Manual   = rootexec.Manual
)

const (
	VerdictReproduced = rootexec.VerdictReproduced
	VerdictUnverified = rootexec.VerdictUnverified
	VerdictGone       = rootexec.VerdictGone
	VerdictError      = rootexec.VerdictError

	SignalReplan     = rootexec.SignalReplan
	SignalAwaitHuman = rootexec.SignalAwaitHuman
	SignalHandoff    = rootexec.SignalHandoff
	SignalDone       = rootexec.SignalDone
)

// NewRegistry 见 rootexec.NewRegistry。
var NewRegistry = rootexec.NewRegistry

// Builtins 见 rootexec.Builtins。
var Builtins = rootexec.Builtins
