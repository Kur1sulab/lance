// Package action 定义编排层能执行的**全部**动作。
//
// 设计前提：AI 的输出是不可信输入。它只能产出这里的几个 Kind，
// 参数名必须在白名单里，参数值还必须过字符闸门；执行器也只实现
// 这些 Kind —— AI 没有任何途径让编排层执行任意命令。
//
// 动作分六类（recon / scan / verify / exploit / post / meta），
// 每条动作静态声明三件事：属于哪一类、路由给哪个执行器插件、
// 允许出现哪些参数。这三件事全部硬编码在本文件里，不来自配置、
// 不来自模型输出。
package action

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

type Kind string

// Group 动作所属的作战阶段。分类只影响编排顺序与预算分配，
// 不影响权限 —— 每条动作的权限来自它自己的参数白名单。
type Group string

const (
	GroupRecon   Group = "recon"
	GroupScan    Group = "scan"
	GroupVerify  Group = "verify"
	GroupExploit Group = "mutate"
	GroupPost    Group = "post"
	GroupMeta    Group = "meta"
)

// ---------------------------------------------------------------- 动作集合

const (
	// —— 侦察：只读，不改变目标状态
	KindReconDNS    Kind = "recon_dns"    // 子域枚举
	KindReconPort   Kind = "recon_port"   // 端口扫描
	KindReconFinger Kind = "recon_finger" // 指纹识别
	KindReconCrawl  Kind = "recon_crawl"  // 爬虫 + 前端资源提取

	// —— 扫描：只读，产生候选发现
	KindScanTemplate Kind = "scan_template" // 模板化扫描（nuclei 类）
	KindScanFuzz     Kind = "scan_fuzz"     // 目录/参数 fuzz
	KindScanAuth     Kind = "scan_auth"     // 弱口令/认证面探测

	// —— 验证：把候选发现变成可复核结论
	KindVerifyReplay Kind = "verify_replay" // 复验一条已有发现
	KindVerifyPOC    Kind = "verify_poc"    // 跑 PoC
	KindVerifyManual Kind = "verify_manual" // 转人工，编排层只登记

	// —— 变更：改变目标状态，风险最高（线上动作名用 mutate_* 中性词）
	KindExploitWeb  Kind = "mutate_web"  // Web 侧变更
	KindExploitCred Kind = "mutate_cred" // 凭据复用
	KindExploitFile Kind = "mutate_file" // 文件读写

	// —— 后渗透：在已取得立足点之后
	KindPostEnum    Kind = "post_enum"       // 内网/主机枚举
	KindPostPrivesc Kind = "post_permission" // 权限变更
	KindPostLateral Kind = "post_lateral"    // 横向移动

	// —— 元动作：不改目标，只改编排层自己
	KindMetaThink Kind = "meta_think" // 重新规划
	KindMetaAsk   Kind = "meta_ask"   // 向人提问，暂停自动执行
	KindMetaStop  Kind = "meta_stop"  // 收工
)

// —— 兼容层：v1 的四个动作保留原字符串值，语义不变。
// 已有 findings / 历史 jsonl / 测试都按这些字面值走，不能改。
const (
	KindReplay Kind = "replay"  // ≡ verify_replay 的旧名
	KindRunTpl Kind = "run_tpl" // ≡ scan_template 的旧名
	KindRerun  Kind = "rerun"   // 换强度重跑一轮（参数形态与 scan_* 不同，不算别名）
	KindStop   Kind = "stop"    // ≡ meta_stop 的旧名
)

// Spec 一条动作的静态契约。三件事缺一不可：
// 归类（编排用）、执行器路由（谁去干）、参数白名单（能干到多宽）。
type Spec struct {
	Kind     Kind     `json:"kind"`
	Group    Group    `json:"group"`
	Executor string   `json:"executor"` // 执行器插件名，见 internal/exec 的 Registry
	Args     []string `json:"args"`     // 允许出现的参数名，其余一律拒绝
	Required []string `json:"required"` // 必填参数
	Mutating bool     `json:"mutating"` // 是否允许改变目标状态（变更/立足点两组为 true）
	// AliasOf 非空表示这是一条兼容旧名的动作，语义等价于 AliasOf 指向的动作。
	// 校验器照样接受它（历史 findings 与 jsonl 不能失效），但给模型的 prompt 里
	// 只列正式动作、旧名折叠成一行，否则同一件事在清单里出现两次会诱导模型乱选。
	AliasOf Kind `json:"alias_of,omitempty"`
}

// specs 是全局唯一的动作字典。新增动作只能改这里，别处不得硬编码 Kind 分支。
var specs = []Spec{
	// recon —— 只读
	{Kind: KindReconDNS, Group: GroupRecon, Executor: "recon-dns",
		Args: []string{"target", "wordlist", "resolver"}, Required: []string{"target"}},
	{Kind: KindReconPort, Group: GroupRecon, Executor: "recon-port",
		Args: []string{"target", "ports", "intensity"}, Required: []string{"target"}},
	{Kind: KindReconFinger, Group: GroupRecon, Executor: "recon-finger",
		Args: []string{"target", "probe"}, Required: []string{"target"}},
	{Kind: KindReconCrawl, Group: GroupRecon, Executor: "recon-crawl",
		Args: []string{"target", "depth", "same_site"}, Required: []string{"target"}},

	// scan —— 只读
	{Kind: KindScanTemplate, Group: GroupScan, Executor: "scan-template",
		Args: []string{"target", "tpl", "tags", "severity"}, Required: []string{"target", "tpl"}},
	{Kind: KindScanFuzz, Group: GroupScan, Executor: "scan-fuzz",
		Args: []string{"target", "wordlist", "method", "ext"}, Required: []string{"target", "wordlist"}},
	{Kind: KindScanAuth, Group: GroupScan, Executor: "scan-auth",
		Args: []string{"target", "service", "users", "passlist"}, Required: []string{"target", "service"}},

	// verify —— 只读（跑 PoC 也要按只读处理：验证不该顺带利用）
	{Kind: KindVerifyReplay, Group: GroupVerify, Executor: "litmus",
		Args: []string{"id"}, Required: []string{"id"}},
	{Kind: KindVerifyPOC, Group: GroupVerify, Executor: "verify-poc",
		Args: []string{"id", "poc"}, Required: []string{"id", "poc"}},
	{Kind: KindVerifyManual, Group: GroupVerify, Executor: "manual",
		Args: []string{"id", "note"}, Required: []string{"id"}},

	// exploit —— 会改变目标状态，Mutating=true
	{Kind: KindExploitWeb, Group: GroupExploit, Executor: "web-mutate",
		Args: []string{"id", "poc", "param"}, Required: []string{"id"}, Mutating: true},
	{Kind: KindExploitCred, Group: GroupExploit, Executor: "cred-mutate",
		Args: []string{"target", "service", "user", "pass"}, Required: []string{"target", "service"}, Mutating: true},
	{Kind: KindExploitFile, Group: GroupExploit, Executor: "file-mutate",
		Args: []string{"target", "path", "op"}, Required: []string{"target", "op"}, Mutating: true},

	// post —— 已在目标侧，Mutating=true
	{Kind: KindPostEnum, Group: GroupPost, Executor: "post-enum",
		Args: []string{"session", "scope"}, Required: []string{"session"}, Mutating: true},
	{Kind: KindPostPrivesc, Group: GroupPost, Executor: "post-permission",
		Args: []string{"session", "technique"}, Required: []string{"session", "technique"}, Mutating: true},
	{Kind: KindPostLateral, Group: GroupPost, Executor: "post-lateral",
		Args: []string{"session", "target"}, Required: []string{"session", "target"}, Mutating: true},

	// meta —— 不动目标
	{Kind: KindMetaThink, Group: GroupMeta, Executor: "meta",
		Args: []string{}},
	{Kind: KindMetaAsk, Group: GroupMeta, Executor: "meta",
		Args: []string{"question"}, Required: []string{"question"}},
	{Kind: KindMetaStop, Group: GroupMeta, Executor: "meta",
		Args: []string{}},

	// —— 兼容层（v1 四个动作，语义与参数跟 v1 完全一致）
	{Kind: KindReplay, Group: GroupVerify, Executor: "litmus",
		Args: []string{"id"}, Required: []string{"id"}, AliasOf: KindVerifyReplay},
	{Kind: KindRunTpl, Group: GroupScan, Executor: "litmus",
		Args: []string{"target", "tpl"}, Required: []string{"target", "tpl"}, AliasOf: KindScanTemplate},
	{Kind: KindRerun, Group: GroupScan, Executor: "litmus",
		Args: []string{"targets", "intensity"}},
	{Kind: KindStop, Group: GroupMeta, Executor: "meta",
		Args: []string{}, AliasOf: KindMetaStop},
}

// index 由 specs 派生，避免每次查找线性扫描。
var (
	index      = map[Kind]Spec{}
	allKinds   []Kind
	groupKinds = map[Group][]Kind{}
)

func init() {
	for _, s := range specs {
		index[s.Kind] = s
		allKinds = append(allKinds, s.Kind)
		groupKinds[s.Group] = append(groupKinds[s.Group], s.Kind)
	}
	sort.Slice(allKinds, func(i, j int) bool { return allKinds[i] < allKinds[j] })
	for g := range groupKinds {
		ks := groupKinds[g]
		sort.Slice(ks, func(i, j int) bool { return ks[i] < ks[j] })
		groupKinds[g] = ks
	}
}

// SpecOf 查一条动作的静态契约。
func SpecOf(k Kind) (Spec, bool) {
	s, ok := index[k]
	return s, ok
}

// Specs 返回动作字典的副本，供控制台等只读消费方枚举。
// 返回副本而不是 specs 本体，防止调用方就地改写全局字典。
func Specs() []Spec {
	out := make([]Spec, len(specs))
	copy(out, specs)
	return out
}

// Aliases 返回全部兼容旧名，供 prompt 折叠展示。
func Aliases() map[Kind]Kind {
	out := map[Kind]Kind{}
	for _, sp := range specs {
		if sp.AliasOf != "" {
			out[sp.Kind] = sp.AliasOf
		}
	}
	return out
}

// Kinds 返回全部合法动作名（已排序，供 prompt 与文档生成）。
func Kinds() []Kind {
	out := make([]Kind, len(allKinds))
	copy(out, allKinds)
	return out
}

// KindsByGroup 返回某一类的全部动作。
func KindsByGroup(g Group) []Kind {
	ks := groupKinds[g]
	out := make([]Kind, len(ks))
	copy(out, ks)
	return out
}

// ---------------------------------------------------------------- 动作

type Action struct {
	Kind   Kind              `json:"kind"`
	Target string            `json:"target,omitempty"`
	Args   map[string]string `json:"args,omitempty"`
	Why    string            `json:"why"`  // 决策理由，落盘备查
	Conf   float64           `json:"conf"` // 0~1，低于阈值不执行
}

// Route 返回这条动作该交给哪个执行器插件。
// 未知动作返回空串 —— 调用方必须把空串当成「拒绝执行」。
func (a Action) Route() string {
	if s, ok := index[a.Kind]; ok {
		return s.Executor
	}
	return ""
}

// Group 返回动作所属阶段。
func (a Action) Group() Group {
	if s, ok := index[a.Kind]; ok {
		return s.Group
	}
	return ""
}

// Mutating 标记这条动作是否会改变目标状态。编排层据此决定要不要
// 额外的人工确认环节与更严的预算帽。
func (a Action) Mutating() bool {
	if s, ok := index[a.Kind]; ok {
		return s.Mutating
	}
	return false
}

func (a Action) allowed() (map[string]bool, bool) {
	s, ok := index[a.Kind]
	if !ok {
		return nil, false
	}
	m := make(map[string]bool, len(s.Args))
	for _, k := range s.Args {
		m[k] = true
	}
	return m, true
}

func (a Action) Validate() error {
	if a.Kind == "" {
		return errors.New("kind 为空")
	}
	s, ok := index[a.Kind]
	if !ok {
		return fmt.Errorf("未知动作 %q（合法动作见 Kinds()，共 %d 条）", a.Kind, len(allKinds))
	}
	allowed, _ := a.allowed()
	for k, v := range a.Args {
		if !allowed[k] {
			return fmt.Errorf("动作 %s 不接受参数 %q（可用参数：%s）", a.Kind, k, strings.Join(s.Args, "/"))
		}
		// 参数值也要过闸门：不经 shell 只消除了 shell 解释，
		// 不等于值本身安全 —— 控制字符能把下游工具的输出/日志污染成另一条记录。
		if err := checkValue(k, v); err != nil {
			return err
		}
	}
	for _, k := range s.Required {
		if strings.TrimSpace(a.Args[k]) == "" {
			return fmt.Errorf("%s 必须带 args.%s", a.Kind, k)
		}
	}
	// 强度档位是少数几个有枚举含义的参数，拼错会让下游 argparse 直接退出，
	// 在这里提前拦住省一轮现场时间。
	if it := strings.TrimSpace(a.Args["intensity"]); it != "" && !validIntensity(it) {
		return fmt.Errorf("%s 的强度 %q 不合法（只允许 low/normal/high）", a.Kind, it)
	}
	if a.Conf < 0 || a.Conf > 1 {
		return fmt.Errorf("conf=%v 越界（0~1）", a.Conf)
	}
	if strings.TrimSpace(a.Why) == "" {
		return errors.New("why 不能为空 —— 没有理由的决策无法审计")
	}
	return nil
}

// maxValueLen 单个参数值的长度上限。现场的目标串、路径、词表名都在几十
// 字符量级；上千字符的值只可能是注入尝试或误粘贴。
const maxValueLen = 512

// checkValue 参数值闸门：
//  1. 长度上限
//  2. 禁控制字符（含换行、制表、NUL）—— 下游把参数写进日志/CSV 时，
//     一个换行就能伪造出一整条假记录
//  3. 禁命令解释器元字符 —— 当前执行器全走 argv 数组不经解释器，但插件
//     可以换实现，这一层是让「不经解释器」变成可验证的约束而不是约定
func checkValue(key, v string) error {
	if len(v) > maxValueLen {
		return fmt.Errorf("参数 %s 长度 %d 超过上限 %d", key, len(v), maxValueLen)
	}
	for _, r := range v {
		if r == unicode.ReplacementChar {
			return fmt.Errorf("参数 %s 含非法 UTF-8 字节", key)
		}
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("参数 %s 含控制字符 %U", key, r)
		}
	}
	if strings.ContainsAny(v, "|&;`$<>\\") {
		return fmt.Errorf("参数 %s 含命令解释器元字符", key)
	}
	return nil
}

// validIntensity 与下游执行器的档位保持一致；拼错档位在执行器侧是
// argparse 直接退出，这里提前拦住更省一轮现场时间。
func validIntensity(s string) bool {
	switch s {
	case "low", "normal", "high":
		return true
	}
	return false
}

// ValidateAll 校验一批动作，遇到第一个不合法的就整体拒绝
// （半批执行会让现场状态变成说不清的中间态）。
func ValidateAll(as []Action) error {
	for i, a := range as {
		if err := a.Validate(); err != nil {
			return fmt.Errorf("第 %d 个动作不合法: %w", i+1, err)
		}
	}
	return nil
}
