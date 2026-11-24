# SAPPER × ARTEX 融合设计（事实图控制面）

> 版本：v1（2026-11-24）· 代码：`sapper/`、`server/sapper_api.go`、`web/src/app/(main)/sapper/`
> 上游：腾讯黑客松自主渗透 agent sapper（`~/tools/platforms/sapper`）+ 2026-11-23 调研
> （`~/hermes-wiki/pentest/agent-loop-survey-20261123.md`）

## 1. 为什么要融合

ARTEX 原本的循环是「planner 自由生成 intent → worker 领一条执行」。这套结构能跑，但有三
个已实测的毛病：

1. **意图没有前置约束**。planner 可以规划一条需要三条事实才能成立的方向，worker 领了只能
   硬凑，最后写回一条「不可利用」的负结论——看起来测过了，其实没测。
2. **没有停滞判据**。自述「成功」但没产出新事实的轮次照样记账，前沿永远不空。
3. **自证通过**。finding 的证据链由产出者自己写，四关（凭据/复现/独立/范围）没人卡。

sapper 的「造人逻辑」正好是这三点的解药：**事实是唯一授权来源，意图只能从已确认事实出发，
执行者只写事实，指挥官只看前沿**。融合后的分工：

```
                ┌───────────────────────────── ARTEX 平台 ─────────────────────────────┐
  planner ──提案─▶  sapper.Gate（前置事实 / 承诺三件套 / 去重 / 族禁用 / 预算）        │
  (原逻辑)         │        │ 放行                                             拒绝 ▼    │
                   │        ▼                                          planner 收到错误  │
                   │   frontier（就绪队列） ──▶ worker 执行 ──▶ Observation             │
                   │        ▲                                      │                  │
                   │        └────────── 事实写回（fact/finding）◀────┘                  │
                   │  Guard（三振/族禁用/停滞重启） · Verify（四关） · Metrics · Coverage│
                   └──────────────────────────────────────────────────────────────────┘
```

## 2. 三条「下场」

| 原逻辑 | 现在的地位 | 落点 |
|---|---|---|
| ARTEX planner 直接 `AddIntent` 进 frontier | **降级为提案方**：提案先过 `sapper.Check`，mode=gate 时被拒会变成工具错误返给 planner | `agent/tools.go:sapperAdmission` |
| `lance loop`（orchestrator 独立编排层，8877） | **不再作为主循环**：决策能力已并入平台控制面；旧二进制保留供复验，不再常驻 | `orchestrator/README.md` 顶部说明 |
| finding 自证 | **改成四关阶梯**：artifact / reproduce / independent / scope，任一不过按 `false_claim` 记账（+2 振） | `sapper/verify.go` |

三档开关（`LANCE_SAPPER_MODE`，默认 `shadow`）：

- `off`：不装钩子，行为与融合前完全一致（回滚路径）
- `shadow`：照常放行，但每次提案都留下准入判决（先在 UI 里观察误杀率，再收紧）
- `gate`：拒绝即生效，planner 必须补齐前置事实与承诺三件套

## 3. 六条调研改造的落点

| 调研条目 | 优先级 | 实现 | 可观察处 |
|---|---|---|---|
| 推进判据（只探测不算进展） | P0 | `State.Observe`：`success` 但无新事实 → `no_progress` + 1 振 | 指标 `stall_rate` / 守卫面板 |
| 三振出局 + 族禁用 | P0 | `Guard.Observe`：3 振弃单；族禁用到 `epoch+1` | 守卫「族禁用」、拒绝流水 `family_banned` |
| 重启原语 | P1 | `State.Restart`：保留 facts，清 bans，在途意图回前沿；已放弃不复活 | 守卫「重启一代」、`epoch` |
| 验证阶梯四关 | P1 | `State.Verify`：artifact/reproduce/independent/scope | 提案后 `verify` 结果、`false_claim_rate` |
| 承诺三件套 | P2 | `Gate.Admit`：攻击类族必须给 hypothesis/expected/abandon_if | 提案对话框、拒绝码 `commitment_missing` |
| N=4 覆盖 + 收敛判据 | P2 | `MarkCoverage` + `Converge`：前沿抽干 且 各类别独立证据 ≥ N；预算耗尽单独表述 | 收敛判定卡片、报告「未测」小节 |

配套指标（`sapper/metrics.go`，全部是计数器算术，可逐条 grep 回 trace）：

`novelty_rate`、`duplicate_rate`、`stall_rate=(steps-progress_steps)/steps`、
`false_claim_rate`、`verify_pass_rate`、`commitment_rate`、`facts_per_intent`、`health`。

## 4. 数据流：两个方向

**写方向（提案）**：`POST /api/sapper/intent` 或 planner 的 `add_intent` →
`Gate.Admit` → 写 `data/sapper/<scope>.json` → 返回 `verdict`。

**读方向（投影）**：`GET /api/sapper/state?task=<id>` 把 ARTEX 的
`exploration_nodes/edges` 投影成事实图：

- `kind=fact|finding` → `Fact`（`id=f<nodeID>`，`state=confirmed` 视为已验证）
- `kind=intent` → `Intent`（`pre` 取入边 `derived_from` 的 fact，`produces` 取出边 `yields`）
- payload 里的 `family/hypothesis/expected/abandon_if` 原样带过来（planner 新写的字段）
- 投影是**纯读**，不写库；sidecar 只存控制面记账（三振/族禁用/覆盖/流水）

两边同 ID 时以 sidecar 的判决为准（三振、终局状态），事实内容以 ARTEX 为准。

## 5. 接口

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/api/sapper/targets?limit=` | 目标页：交战列表 + 规模/健康度 |
| POST | `/api/sapper/policy` | 调策略（预算步数/三振阈值/覆盖 N/族禁代） |
| GET | `/api/sapper/state?task=` | 图 + 前沿 + 守卫 + 指标 + 收敛 + 拒绝流水 |
| GET | `/api/sapper/metrics?task=` | 只取指标 |
| POST | `/api/sapper/fact` | 手工补一条事实（带证据指针） |
| POST | `/api/sapper/intent` | 提交提案（走闸门） |
| POST | `/api/sapper/observe` | 记账一次执行结果（含事实） |
| POST | `/api/sapper/verify` | 跑四关验证 |
| POST | `/api/sapper/restart` | 重启一代 |
| GET | `/api/sapper/export?task=&download=1` | 导出 Markdown 报告（含「未测」小节） |
| GET/POST | `/api/sapper/mode` | 查看/切换 off/shadow/gate（进程内，不落盘） |

CLI（与服务端共用同一批 JSON 图）：

```bash
./lance sapper init   --scope t1 --goal "…" --hosts 10.0.0.5
./lance sapper fact   --scope t1 --kind service --key svc:10.0.0.5:8080 --evidence out/httpx.txt
./lance sapper intent --scope t1 --desc "…" --pre f001 --family inject \
                      --hypothesis "…" --expected "…" --abandon-if "…"
./lance sapper status --scope t1
./lance sapper observe --scope t1 --intent i001 --outcome failure
./lance sapper verify --scope t1 --intent i001 --kind sqli --target 10.0.0.5 \
                      --artifact /ev/sqli.log --reproduce "curl …" --verifier verifier-agent
./lance sapper restart --scope t1
./lance sapper export  --scope t1 --out report.md
./lance sapper demo    --scope demo     # 造一张有内容的图给 UI 看
```

## 6. UI：三段式（不在同一页堆完）

事实图是「交战中的东西」——没有目标就没有图。所以控制台拆成两页三段：

**① `/sapper` 指定目标**（入口，左侧唯一菜单项）

- 新建目标：目标（URL/CIDR/主机）、名称、类型（Web/内网/单主机/其他）、预算步数、补充要求
- 提交 = 建任务（`POST /api/tasks`）+ 写预算（`POST /api/sapper/policy`）→ 直接跳运行页
- 交战列表：每条任务一张卡（状态、事实/意图/就绪/禁族、健康条），点「打开事实图」进运行页
- 底部三步说明：指定目标 → 事实图（运行中）→ 收敛与报告

**② `/sapper/run?id=<任务id>` 运行视图**（渗透过程中才看事实图）

- **KPI 行**：健康分 / 事实（新事实率）/ 前沿（就绪·被挡）/ 停滞·禁族 / 误报率 / 覆盖
- **两张图并列成 Tab**：
  - 事实图（控制面）：左列事实、右列意图；蓝线 `derived_from`、橙线 `yields`；节点按 kind 着色
  - 资产图（ARTEX 原图）：平台原本那张探索图（起点/目标/意图/事实/发现 + 资产锚点 + spawns/proves 等原始关系），直接吃 `/api/exploration/graph`，20s 轮询
- **守卫**：族禁用、连续停滞、重启代数、按振数排序的停滞意图；重启/导出/提案入口
- **前沿队列**：就绪与被挡分列，显示前置事实与承诺假设
- **闸门拒绝流水**：planner 被拒的提案（code + 理由 + 步号）——原逻辑下场的直接证据
- **收敛判定**：预算进度、达标类别、**未测（不得写成不存在）**
- 顶部：目标列表返回、暂停/继续（`POST /api/tasks/{id}/control`）、模式切换、刷新

> 静态导出没有动态路由，所以运行页的任务 id 走 `?id=` 而不是 `/run/[id]`。

## 7. 运维

- 数据目录：`data/sapper/<scope>.json`（scope=任务 id；无任务时 `default`）
- 备份：连 `data/` 一起拷即可（JSON 可读、可 diff、可带走）
- 回滚：`LANCE_SAPPER_MODE=off` 重启，或 `POST /api/sapper/mode {"mode":"off"}`
- 误杀观察：先跑 `shadow` 一段时间，看 `/sapper` 的拒绝流水是否合理再切 `gate`

## 8. 验收记录（2026-11-24 实测）

环境：macOS + PG17@5433 + `LANCE_SAPPER_MODE=shadow`，任务 `#1`（exploration_id=1）。

- `go test ./sapper/` 12 项全绿（前置事实/承诺三件套/去重/三振禁族/无推进/四关/范围/重启/收敛/落盘/端到端/报告）
- 投影：ARTEX 6 节点 5 边 → 4 facts + 4 intents，`pre` 由 `derived_from` 正确还原
- 三振：`i5` 连续 3 次失败 → `abandoned`，族 `auth` 禁用；随后同族提案返回 `family_banned`
- 验证：`i7` 四关齐全 → pass，事实置 verified，覆盖轴 `misconfig` +1
- 误报拦截：自证（verifier=producer）+ 无证据指针 → `artifact`/`independent` 两关不过
- 报告：`export` 输出含「未测（不得写成不存在）」小节与预算耗尽表述
