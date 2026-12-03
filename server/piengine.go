package server

// pi 内核引擎：把「谁来想、谁来干」整体换掉。
//
//	原生模式（默认）  planner(LLM) → intent → worker(LLM+工具) → fact
//	pi 模式           pi 提案 → sapper 闸门 → pi 执行（带自己的 read/bash/edit 工具）→ 事实落图
//
// 交付形态是「装进进程里」而不是外挂一个脚本：Engine.Run 在 pi 模式下不启
// 原平台的双循环（已删除），改起 piLegion；事实、意图、三振、重启全部走进程内的
// sapper 包与同一套 PG 图，UI 不需要知道执行器是谁。
//
// 开关：LANCE_ENGINE=pi（默认 native）。可选 LANCE_PI_MODEL / LANCE_PI_BIN / LANCE_PI_TIMEOUT。
import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Kur1sulab/lance/sapper"
)

// piEngineEnabled 读 LANCE_ENGINE。native / 空 = 原来的 planner+worker。
func piEngineEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("LANCE_ENGINE"))) {
	case "pi", "sapper-pi", "sapper+pi":
		return true
	}
	return false
}

func piBinary() string {
	if p := strings.TrimSpace(os.Getenv("LANCE_PI_BIN")); p != "" {
		return p
	}
	if p, err := exec.LookPath("pi"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "bin", "pi")
}

func piTimeout() time.Duration {
	if v := strings.TrimSpace(os.Getenv("LANCE_PI_TIMEOUT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return 5 * time.Minute
}

// ---------------------------------------------------------------- 提示词

const piPlanSystem = `你是渗透测试的规划者。你唯一的工作是【提案】，不是执行。
规则（违反任何一条都会被控制面拒绝）：
1. 只提「前置事实已经存在」的方向；facts 列表里没有的 id 不要写进 pre。
2. 攻击类方向（family=auth/web/inject/post/cred/pivot）必须给 hypothesis / expected / abandon_if。
3. 同一族连续三振会整族禁用，别把侦察方向标成 inject。
4. 只输出 JSON：{"intents":[{"desc":"...","family":"recon","pre":["f12"],"hypothesis":"...","expected":"...","abandon_if":"...","gain":5}]}
最多 3 条；没有新方向就 {"intents":[]}。`

const piExecSystem = `你是渗透测试的执行者。拿到一条【意图】和它依赖的【事实】，用你的工具真跑一遍。
规则：
1. 只做这一条意图，不自己扩展方向。
2. 事实必须来自工具真实输出；没跑通就如实报 failure，不许编。
3. 一条意图通常只产出一条事实（把多个观察汇总成一条）。
4. 只输出 JSON：
{"outcome":"success|failure|blocked","detail":"一句话结果",
 "facts":[{"kind":"host|service|vuln|cred|loot|finding","summary":"...","detail":"...","evidence":"命令+关键输出行"}],
 "claim":null}
claim 仅在确认拿到漏洞时给，四关证据要齐：{"kind":"sqli|rce|idor|upload|misconfig|auth","target":"...","artifact":"证据路径或 md5","reproduce":"可直接重放的命令或报文"}`

// ---------------------------------------------------------------- 主循环

// 调度与执行在 piworker.go（sapper 的「造娃」：按前沿长度自动生成 worker）。

// ---------------------------------------------------------------- 工具

func (e *Engine) runPi(ctx context.Context, t *Task, prompt string) (string, error) {
	dir := filepath.Join(e.m.dir, "pi-runs", "task-"+t.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	runCtx, cancel := context.WithTimeout(ctx, piTimeout())
	defer cancel()
	args := []string{"-p", "--no-session"}
	// 专用渗透身份：覆盖 pi 默认的「AI coding assistant」系统提示。
	if sp := e.writePentestSystemPrompt(); sp != "" {
		args = append(args, "--system-prompt", sp)
	}
	if m := strings.TrimSpace(os.Getenv("LANCE_PI_MODEL")); m != "" {
		args = append(args, "--model", m)
	}
	args = append(args, prompt)
	cmd := exec.CommandContext(runCtx, piBinary(), args...)
	cmd.Dir = dir
	cmd.Env = sanitizedEnv()
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("pi 超时（%s）", piTimeout())
		}
		return "", fmt.Errorf("pi 退出: %v %s", err, trunc(stderr.String(), 200))
	}
	return string(out), nil
}

func (e *Engine) saveSapper(t *Task, st *sapper.State) error {
	store, err := sapper.Open("", t.ID)
	if err != nil {
		return err
	}
	return store.Save(st)
}

func logPi(taskID, format string, a ...any) {
	log.Printf("[pi-engine] task %s "+format, append([]any{taskID}, a...)...)
}

// piFactsDigest 给规划提示用的事实清单（只给 id + 标题，控制 token）。
func piFactsDigest(st *sapper.State) string {
	var b strings.Builder
	n := 0
	for _, f := range st.Facts {
		if n >= 40 {
			break
		}
		fmt.Fprintf(&b, "- %s [%s] %s\n", f.ID, f.Kind, trunc(f.Title, 90))
		n++
	}
	if b.Len() == 0 {
		return "（还没有任何事实）"
	}
	return b.String()
}

var jsonFenceRe = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")

// extractJSONObject 从 pi 的自由文本里挖出唯一那个 JSON 对象。
func extractJSONObject(text string) (map[string]any, error) {
	if m := jsonFenceRe.FindStringSubmatch(text); m != nil {
		var v map[string]any
		if err := json.Unmarshal([]byte(m[1]), &v); err == nil {
			return v, nil
		}
	}
	for start := 0; start < len(text); start++ {
		if text[start] != '{' {
			continue
		}
		depth := 0
		for i := start; i < len(text); i++ {
			switch text[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					var v map[string]any
					if err := json.Unmarshal([]byte(text[start:i+1]), &v); err == nil {
						return v, nil
					}
				}
			}
		}
	}
	return nil, fmt.Errorf("输出里没有可解析的 JSON")
}

// normPreIDs 把 pi 随手写的 f012 / 12 归一成投影里的 f12。
func normPreIDs(v any) []string {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		s := strings.TrimSpace(str(item))
		s = strings.TrimPrefix(strings.ToLower(s), "f")
		s = strings.TrimLeft(s, "0")
		if s == "" {
			continue
		}
		out = append(out, "f"+s)
	}
	return out
}

func mapList(v any) []map[string]any {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func str(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return f
		}
	}
	return 0
}

// sanitizedEnv 只给执行者留最小环境。
// 踩过的坑：早先直接 os.Environ() 透传，执行者用 `env` 就拿到了平台的
// LANCE_ADMIN_PASSWORD 等口令，并把「口令投放方式」写成了事实——
// 那是平台自己的机密，不是目标的战果。执行者只能看见它打目标所需的东西。
func sanitizedEnv() []string {
	keep := []string{"PATH", "HOME", "LANG", "LC_ALL", "TZ", "TERM", "TMPDIR", "USER", "SHELL",
		// 出网所需的代理（内网目标通常不需要，但这些不含机密）
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
		// pi 自己读凭据用的路径，不给就起不来；只给路径不给内容
		"PI_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME"}
	secretish := []string{"PASSWORD", "PASSWD", "SECRET", "TOKEN", "API_KEY", "APIKEY",
		"CREDENTIAL", "PRIVATE_KEY", "SESSION", "COOKIE", "DSN", "CONN", "DSN_"}
	out := make([]string, 0, len(keep)+2)
	for _, kv := range os.Environ() {
		name, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		allowed := false
		for _, k := range keep {
			if name == k {
				allowed = true
				break
			}
		}
		if !allowed {
			continue
		}
		up := strings.ToUpper(name)
		for _, s := range secretish {
			if strings.Contains(up, s) {
				allowed = false
				break
			}
		}
		if allowed {
			out = append(out, kv)
		}
	}
	out = append(out, "NO_COLOR=1")
	return out
}
