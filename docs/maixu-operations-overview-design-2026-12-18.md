# 脉序 Maixu 作战总览优先 UI 重排设计

> 日期：2026-12-18
> 状态：待哥哥确认；确认后才进入实现。
> 仓库：`/Users/xu./tools/platforms/lance`
> 分支：`design-v2`

## Intent

把脉序登录后的默认工作台从“长首页/功能导航集合”改成“作战总览优先”的桌面控制台：用户打开后先看到当前运行态、预算/provenance、待处理任务和最近活动；需要管理任务时再进入现有 `/function/tasks` 任务页。保留现有 API、路由、字段、任务操作、详情抽屉、双主题和 Maixu/脉序品牌，不改后端协议。

## Goals

- 首屏在 1440×900 桌面视口内给出真实可读的运行结论，而不是营销文案或大面积空白。
- 总览页显示真实数据：运行中/排队/失败/完成任务计数、预算来源与剩余量、trace 截断提示、最近活动和待处理 frontier/guard 状态。
- 任务列表从总览页提供“最近任务”入口；点击任务沿用现有 `?id=`/详情抽屉或进入 `/function/tasks`，不新造第二套任务详情逻辑。
- 玻璃视觉只用黑/白两套主题：纯背景、半透明 panel、`backdrop-filter`、16px 圆角、1px 描边、桌面密度；不加渐变、光斑、彩色大面积面板。
- 导航首屏最多显示 6 个高频入口，其余按现有分组收起；不删除入口，只降低首屏噪音。
- 所有新增用户可见文案进入四语言键集；不改键名含义，不删除历史键。

## Non-goals / Anti-goals

- 不改 Go API、Sapper snapshot schema、认证、任务执行、LLM provider、预算计算和 guard 逻辑。
- 不重建 `server/webui/dist`，不改 CHANGELOG，不动其他仓库，不引入第三方依赖。
- 不把总览页做成图表墙、移动端卡片堆或静态 demo；每个指标必须来自已有 API/registry。
- 不把 Lance 认证用户名/技术标识改成用户可见品牌替代物；展示层继续使用 Maixu/脉序。

## Current evidence

- 当前任务页 `web/src/app/(main)/function/tasks/page.tsx` 约 3653 行，包含任务列表、筛选、拖拽分类、上传、暂停/恢复、重跑、删除、详情 Sheet 等真实功能；本轮只抽出复用展示，不复制这些操作。
- 当前主布局 `web/src/app/(main)/layout.tsx` 已有 SidebarProvider 和固定侧栏，默认展开；`PageShell` 已提供固定 PageHeader/Toolbar + 内容滚动骨架。
- 已有 `IntentBudgetTimeline` 和 `deriveIntentBudgetProvenance`，可用于总览页预算和执行时间线；已有 `api.getSapperState`、activity/metrics/frontier/guard 数据契约。
- 当前工作区有既有本轮未提交修改，包含五产品 Apple Glass 与 Maixu budget=0 等变更；实现只能在脉序 web 所有权范围内追加，不能重置或覆盖其他 dirty 文件。

## Proposed screen

```text
┌─ sidebar  ───────┬────────────────────────────────────────────────────────────┐
│ MAIXU / 脉序     │ 作战总览                         [刷新] [主题] [新建任务] │
│                  │ 运行态：运行中 2 · 排队 4 · 失败 1 · 今日完成 12          │
│ 作战              ├───────────────────────────────────────────────────────────┤
│  总览             │ [当前运行 / 预算来源] [待处理 frontier] [最近异常]         │
│  任务             │  policy 80/80 或 预算未跟踪  |  trace 05—64 / 65           │
│  发现             ├──────────────────────────────┬────────────────────────────┤
│  对话             │ 最近任务                      │ 运行时间线                 │
│                  │ 任务名 / 目标 / 状态 / 更新时间 │ intent → guard → budget     │
│ 观测              │ 3–5 行，点击进入详情           │ 真实 timeline entries       │
│  治理              ├──────────────────────────────┴────────────────────────────┤
│  设置              │ 需要处理：失败/阻断/未跟踪项 + 明确下一步                  │
└──────────────────┴────────────────────────────────────────────────────────────┘
```

### Data mapping

- 状态计数：从现有 tasks API 返回的 `status` 聚合；无数据时明确写“暂无任务”，不显示假数字。
- 当前运行卡：从 sapper state 的 `status`、`policy`、`convergence`、`has_sidecar`、`trace_total`、`trace_truncated` 派生。
- 预算：复用 `deriveIntentBudget` / `deriveIntentBudgetProvenance`；显式 0 显示 `0`，缺 sidecar 显示“预算未跟踪”，不填默认 80。
- 时间线：复用 `buildIntentBudgetTimeline`；限制首屏最多显示最近 6 项，其余由“查看完整运行”进入既有运行页。
- 最近异常：从已有失败/blocked/denied 状态聚合，显示证据引用或“来源未记录”，不推演成功。
- 最近任务：复用任务查询与现有详情打开函数；不新增 mock 数据。

## Visual system

- `Maixu Glass` 现有 token 作为唯一来源；总览新增样式只使用语义变量。
- 深色：纯 `glass-bg`，panel 使用现有 `glass-panel`/`glass-panel-solid`，blur 使用 `var(--glass-blur)`。
- 浅色：沿用现有 light token；对比度按真实合成面测试，正文 ≥4.5:1。
- 主操作只保留一个 accent button（新建任务）；刷新/查看详情为 outline/ghost。
- 语义色只用于小面积状态点、数字或短标签，不给整行染色。
- 状态变化使用数字、字重、边框和点标识共同表达；支持 `prefers-reduced-motion`。
- 总览页面标题使用名词短语“作战总览”，副标题说明“查看运行态、预算与待处理项”，不使用口号。

## Interaction

- “刷新”调用现有刷新逻辑，显示 100–150ms 的按钮反馈和最后刷新时间。
- 点击最近任务行：优先打开现有详情 Sheet，并同步 `?id=`；关闭 Sheet 清理 query。
- 点击时间线“查看完整运行”：进入现有 `/sapper/run` 或对应已有链接，不复制页面。
- 运行中任务显示真实 loading/更新时间；失败和未跟踪状态保留原因。
- 1440px 桌面为主；窄窗口按内容断点将右侧时间线移到最近任务下方，保留操作可达，不制造横向滚动。

## Acceptance gates

- 新鲜主控截图：1440×900 深色、浅色各一张；页面真实 hydration 完成且最近任务/状态计数来自 mock API fixture，不是硬编码。
- DOM 基数：状态卡 ≥4、最近任务行 ≥3（非空 fixture）、时间线条目 ≥1；空态另跑一张并明确标注。
- 关键入口：新建任务、刷新、最近任务详情、完整运行链接均可点击；旧 `/function/tasks` 和详情 query 仍工作。
- `npx vitest run` 全量通过；新增总览组件测试覆盖空态、非空态、budget=0、no-sidecar、trace truncated、主题 token 和旧链接。
- `npx tsc --noEmit` exit 0；`npm run check:i18n` 四语言键集合一致；`npm run generate:presets` exit 0。
- `git diff --check` clean；不改 CHANGELOG、`server/webui/dist`、其他仓库；保留已有 dirty 文件。

## Implementation call

采用“总览页薄编排 + 既有组件/函数复用”而不是重写任务页：新增或调整总览页和少量共享展示组件，业务操作继续归既有任务页/详情 Sheet。这样能明显改变脉序的第一眼体验，同时把回归面限制在前端展示层。
