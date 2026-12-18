// Centralised status → color semantics, reused across the whole app.
// Spec §8.3: 意图 / 覆盖 / 任务 / 严重度 each have a consistent color set.
// User-facing labels live in the "status" message namespace (zh/en); the maps
// here only carry the color tone, keyed by the same status value.

export type Tone = "neutral" | "blue" | "green" | "amber" | "red" | "rose" | "violet" | "slate";

// 设计语言 §7：状态只用「文字色 + 1px 边 + 单点」，不再用整块色底。
// 蓝 = 正常/进行，绿 = 成功，红 = 失败/危险，警告 = ink-2 + 虚线，
// 其余（slate/violet）= 三级文字。rose 是最严重的红，用 2px 左沿加压。
export const toneClasses: Record<Tone, string> = {
  neutral: "border-[color:var(--line)] text-muted-foreground bg-transparent",
  blue: "border-[color:var(--line-strong)] text-foreground bg-transparent",
  green: "border-[color:var(--glass-line-strong)] text-[var(--glass-ok)] bg-transparent",
  amber: "border-dashed border-[color:var(--line-strong)] text-muted-foreground bg-transparent",
  red: "border-[color:var(--glass-line-strong)] text-[var(--glass-danger)] bg-transparent",
  rose: "border-[var(--glass-danger)] border-l-2 text-[var(--glass-danger)] bg-transparent",
  violet: "border-[color:var(--line)] text-[var(--text-3)] bg-transparent",
  slate: "border-[color:var(--line)] text-[var(--text-3)] bg-transparent",
};

export const toneDot: Record<Tone, string> = {
  neutral: "bg-[var(--ink-3)]",
  blue: "bg-[var(--brand-blue)]",
  green: "bg-[var(--glass-ok)]",
  amber: "bg-[var(--ink-2)]",
  red: "bg-[var(--glass-danger)]",
  rose: "bg-[var(--glass-danger)]",
  violet: "bg-[var(--ink-3)]",
  slate: "bg-[var(--ink-3)]",
};

interface StatusMeta {
  tone: Tone;
}

const intent: Record<string, StatusMeta> = {
  open: { tone: "slate" },
  running: { tone: "blue" },
  paused: { tone: "amber" },
  done: { tone: "green" },
  // blocked = 模型/API/网络故障重试用尽，这条意图基本没真正探成（非目标拦截）。
  blocked: { tone: "red" },
  // exhausted = 达到步数/时间预算被中途掐断、只写回部分结果（非方向已探尽）。
  exhausted: { tone: "violet" },
  // stopped = 历史软删除状态（保留,历史数据）。
  stopped: { tone: "slate" },
  // deleted = 用户假删除了该意图（保留节点与血缘，删除原因见 delete_reason 字段）。
  deleted: { tone: "slate" },
};

const task: Record<string, StatusMeta> = {
  created: { tone: "slate" },
  queued: { tone: "amber" },
  running: { tone: "blue" },
  paused: { tone: "amber" },
  done: { tone: "green" },
  failed: { tone: "red" },
  timeout: { tone: "amber" },
};

const severity: Record<string, StatusMeta> = {
  critical: { tone: "rose" },
  high: { tone: "red" },
  medium: { tone: "amber" },
  low: { tone: "slate" },
};

const finding: Record<string, StatusMeta> = {
  pending: { tone: "amber" },
  in_progress: { tone: "blue" },
  confirmed: { tone: "red" },
  resolved: { tone: "green" },
  fixed: { tone: "green" },
  false_positive: { tone: "slate" },
  ignored: { tone: "neutral" },
  duplicate: { tone: "neutral" },
  risk_accepted: { tone: "violet" },
};

const engine: Record<string, StatusMeta> = {
  exploring: { tone: "blue" },
  paused: { tone: "amber" },
  stalled: { tone: "red" },
  idle: { tone: "neutral" },
};

const goal: Record<string, StatusMeta> = {
  open: { tone: "blue" },
  met: { tone: "green" },
  abandoned: { tone: "slate" },
};

const audit: Record<string, StatusMeta> = {
  allow: { tone: "green" },
  block: { tone: "red" },
};

const node: Record<string, StatusMeta> = {
  observed: { tone: "slate" },
  confirmed: { tone: "green" },
  tombstoned: { tone: "neutral" },
};

// 推送投递状态。sending 用 blue 而不是 amber：它不是「有问题」，
// 而是「已被领取、正在发」，与 pending 的等待语义要能区分开。
const delivery: Record<string, StatusMeta> = {
  pending: { tone: "amber" },
  sending: { tone: "blue" },
  sent: { tone: "green" },
  failed: { tone: "red" },
  skipped: { tone: "neutral" },
};

const maps = {
  intent,
  task,
  severity,
  finding,
  engine,
  goal,
  audit,
  node,
  delivery,
} as const;

export type StatusDomain = keyof typeof maps;

export function statusMeta(domain: StatusDomain, key: string): StatusMeta {
  return maps[domain][key] ?? { tone: "neutral" };
}
