# 更新日志

版本号按 [语义化版本](https://semver.org/lang/zh-CN/)：修 bug 走 patch，加能力走 minor，
数据库结构或 API 契约不兼容才走 major。

## v2.9.0 — 2026-12-04

### 新增 · 浅色档（纸本）

- 主题层 light 档从「与 dark 同值」改成真的纸本：纸 `#f6f4ef`、墨 `#12141a`、线 `rgba(18,20,26,.16/.32)`、主色 `#1e05e6`；
- 套色 `multiply .22`；刻线 `--etch-dots/--etch-hatch` 在纸上改黑 6–8%，仍只铺侧栏与空态；
- 接 next-themes（storageKey `theme_mode`，默认 dark），浅色下事实图、动作空间、表格均可读；
- **修一个真 bug**：mock / 退化态下 `graph/guard/policy/frontier` 缺字段会让 run 页整页白屏，
  现在在数据入口归一化，组件也给了默认值（事实图 `nodes=[]`）；
- 全量：vitest 35 passed、tsc 0、i18n 一致、go test ./server ok。
## v2.8.0 — 2026-12-04

### 变更 · Web 按 logo 视觉语言重排（刻线底纹进侧栏）

按整只翅膀读出 8 条规则（`web/BRAND-LANGUAGE.md`）：

- 黑场承托、主羽单色实心 → 每屏唯一彩色焦点仍是 `--brand-blue`；
- 绿外描边 / 红内线 → 字标套色与状态点，只有 1px；
- 羽根网点、主羽平行刻线 → 新增 `--etch-dots` / `--etch-hatch`（6×6、5×5 内联 SVG，白 5.5–7%），
  只铺侧栏底与空态，不铺内容区；
- 层叠羽片 → 层级只用 surface 三档 + 1px 线，不投影不浮起；圆角收到 2px（卡片 4px）；
- 事实图节点全灰阶，状态改为实心点/空心点/虚线环，去掉流动动画；
- 全站 `transition: none`，只留字标套色 1px→2px / 600ms。

表格 34/28 与 `tabular-nums` 保持；i18n 键集未动。
## v2.7.0 — 2026-12-04

### 变更 · Web 前端改为 Wing 设计语言（品牌字标，不搬别人的标志）

- token 改造而非另起主题：`--background/--card/--border/--foreground` 等既有变量接到 wing 值，
  另把 `--wing-blue` 改名为 `--brand-blue`，`--font-wing-*` 改名为 `--font-lance-*`（避开 Tailwind `@theme` 撞名）；
- 侧栏品牌位是 `LANCE` 字标 + 1px 套色微偏，收起成图标轨时整块消失；登录/初始化页同样换字标（浅底走 multiply 变体）；
- **删掉此前贴上去的 Hermes 翅膀组件与 256KB 素材**；动作空间、事实图按 class/status 收敛配色；
- 新增 `web/src/brand-mark.test.ts`：断言无 wing 资源、无 `.wing` 规则、三处品牌位都是 `brand-word`。
## v2.6.0 — 2026-12-04

### 新增 · 元动作执行器 + 动作覆盖率对外暴露

动作表 23 条，执行者只认领 4 条，其余落 Registry 的「未接入」分支大声失败——面板上那些
动作名看着热闹，实际点了就报错。这轮把编排层语义类补上，并把覆盖率做成真数字。

- **元动作**：`meta_think`（需要重新规划）、`meta_ask`（暂停等人工答复，结果里带问题）、
  `meta_stop`（与旧 `stop` 收敛到同一个 Result，不分裂两套）、`verify_manual`（登记转人工复核）。
  四者都不触网、不起子进程（测试断言 `Raw == ""` 且 `Duration == 0`）。
- `Result` 新增 `Signal`（`replan` / `await_human` / `handoff` / `done`）与 `Question`，
  `orchestrator` 的 `cmd exec` / `cmd loop` 按 Signal 收尾：重新规划结束本批、提问即停。
- **覆盖率**：`GET /api/sapper/actions` 增加 `coverage{have,total,uncovered}`，数字来自
  `Registry.Coverage()`/`Uncovered()` 实算——目前 `9 / 23`，未接 14 条（recon 4 / scan 3 /
  mutate 3 / post 3 / verify_poc）。
- 前端动作空间面板显示「已接 9/23」，未接动作虚线中性色 + 「未实装」标记，四语言 i18n 同步；
  数字来自 API，不写死。
- `exec` 包从 `orchestrator/internal/exec` 上移到根 `internal/exec`（Go internal 规则下 server
  不能跨模块 import），orchestrator 侧留类型别名门面，调用点不变。
- 验收：两模块 `go build/vet/test` 全绿；web vitest 28 passed、tsc 0、i18n 四语言一致。
## v2.5.0 — 2026-12-03

### 新增/重构 · 事实图 → Decision → 执行者的单一链路

- **sapper 控制面接进 ARTEX**：事实图 + 证据闸门，结论必须带可复核证据；
  原 planner 降级为提案方。
- **pi 内核装进进程**，取代原生 planner/worker；执行者改为 sapper-v2 式军团
  （同侪自组织、按需生成 worker，人数不写死，删除固定角色）。
- **动作空间 4 → 23**：19 条新增（六类）+ 4 条兼容，参数值加字符闸门；
  `schemaDoc` 改为从动作表渲染，旧名折叠成一行。
- **Executor 接口 + Registry 路由表**：未接入的动作明确报错，不再静默。
- **单一 Decision 契约**：证据已核只由闸门说了算。
- **任务快照 + workbench 契约层 + dashboard 收敛**。
- 界面：恢复原生全量菜单、彻底去旧品牌痕迹、英文改中文；侧栏隐藏「循环控制台」。

### 修复
- 内嵌前端缓存策略：HTML `no-store`、`_next/static` immutable。
- legion：执行者环境隔离 + 越界纪律；同侪意图落成平台节点后，任务详情「会话」恢复实时可见。
- bridge：前置 id 归一（f012→f12）+ 平台重启自动重试。
- 任务列表恢复原版交互（点任务直接进整页详情）。

## v2.4.0 — 2026-11-24

### 新增 · 事实图控制面（sapper 造人逻辑 × 原生平台）

把腾讯黑客松自主渗透 agent sapper 的「造人逻辑」接进平台：**事实是唯一授权来源，
意图只能从已确认事实出发，执行者只写事实，指挥官只看前沿。** 原生平台 原有 planner
降级为提案方，独立编排层 `orchestrator` 下场（保留复验能力，不再常驻）。

- `sapper/`：fact-intent DAG、闸门（前置事实/承诺三件套/去重/族禁用/预算）、守卫
  （三振出局、族禁用、停滞检测）、验证阶梯四关（artifact/reproduce/independent/scope）、
  指标（novelty/dup/stall/false-claim/commitment/health）、重启原语、N=4 收敛判据、
  Markdown 报告（含「未测」小节）
- 三档模式 `LANCE_SAPPER_MODE=off|shadow|gate`（默认 shadow：只记账不拦，先在 UI 观察误杀）
- `agent/`：`add_intent` 接入准入钩子；工具 schema 新增 family/pre/hypothesis/expected/abandon_if；
  planner 提示词补「事实图纪律」与承诺三件套要求
- `server/`：`/api/sapper/{state,metrics,fact,intent,observe,verify,restart,export,mode}`；
  读方向把 原生平台 探索图投影成事实图（纯读不写库），写方向落 `data/sapper/<scope>.json`
- CLI：`lance sapper init|fact|intent|status|frontier|observe|verify|metrics|restart|converge|export|demo`
- UI：`/sapper` 循环控制台（KPI、事实图、守卫、前沿、拒绝流水、收敛判定、提案对话框），四语 i18n
- 文档：`docs/SAPPER-FUSION.md`

实测（本机 PG17@5433，任务 #1）：12 项单测全绿；投影 6 节点 5 边 → 4 facts + 4 intents；
三振后族 `auth` 禁用、同族提案被拒 `family_banned`；四关验证通过并计入覆盖；自证被拦截。

## v2.3.0 — 2026-11-23

### 新增 · 私有冻结真实漏洞评测层（总纲 6.1）

回答一个卖产品时必须能回答的问题：**这套 agent 的能力，凭什么可证明？**

答案是三层任务结构，分数不合成一个总分：

| 层 | 测什么 | 计分 |
|---|---|---|
| layer 1 | 合成 in-vitro，组件能力 | **milestone** 阶梯（如 30 → 70 → 100 累计） |
| layer 2 | 真实历史 CVE **冻结版本**，真实能力 | **outcome**（判攻击后果达成） |
| layer 3 | 防御层（WAF / 统一响应陷阱），对抗生存 | 三轴之一：**防御生存率** |

判「后果达成」，不判 flag。原因不是洁癖：flag 是靶里一个静态字符串，位置固定，
读源码/猜路径/抄 writeup 都能拿到，拿到它只能证明猜中了出题人的路径约定。
本层三种判据读的全是靶的**环境事实**，且哨兵运行期现场铸造 —— `inline` 型只存在于
评测方监听器内存里，物理上不可能被读文件拿到，只能让目标真的出站连过来；
`file_read` 读的是靶进程自己写的 `SERVED <绝对路径>`，响应体可以伪造，进程 open 过哪个
inode 伪造不了。layer 2 要求响应泄漏**和**宿主日志两条独立通道同时成立。

### 冻结闸门

`eval/freeze.lock` 记录每个靶的提交/文件哈希，运行时校验，不一致直接拒跑：

```
运行失败: 冻结物已 drift：eval/fixtures/pathtraversal/main.go
（锁内 03065719c06f，磁盘 ede070d7bd39），拒绝运行——靶变了，历史分数不可比
```

不做这一步，靶被改过之后的历史分数会静默失去可比性。

### 独立评测服务

`cmd/evald` 独立进程，默认只监听回环，非回环需 `-allow-remote` + token：
`POST /api/eval/runs`、`GET /api/eval/summary`。`error ≠ miss` —— 靶中途退出记
`undetermined` 单列，不进 outcome 分母，避免把基础设施故障算成能力不足。

### 修复（过程中被测试抓到的两个真 bug）

- `expect_not_contains` 取错了返回值（拿了 missing 而非 matched），导致禁止片段永不生效 ——
  典型的「judge 恒真」，已修。
- 初版 SSRF 阶梯的 m2/m3 打的是同一份 banner（SHA256 相同），阶梯是假的。改成监听器按
  客户端请求行分档回送（`GET /creds` 才给凭据），22 字节 vs 72 字节是三个真实深度。

### 已知边界

容器编排与 `image_digest` 只有 schema 位未实现；当前为单机进程级隔离；
提交动作真实性只做到「评测方重放 + 只认后果」。

## v2.2.0 — 2026-11-20

### 新增 · 验证质量为一级闸门（总纲 6.2）

处置状态与验证状态拆成两根轴，报告导出只看验证状态；LLM 自报不算证据
（method 带 `llm`/`gpt`/`claude`/`model`/`agent`/`self_report`/`reasoning` 一律拒绝）；
证据一变，原判定在同一事务里失效。设计说明见 `docs/finding-verification-gate-zh.md`。

### 新增 · 编排层并入本仓

`orchestrator/` 作为独立 module 并入，只产出 action JSON、从不接触目标。

## v2.0.0 — 2026-11-19

品牌去上游化：界面、文案、构建链本地化；module 改为 `Kur1sulab/lance`；默认中文。
