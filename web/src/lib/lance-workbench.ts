import { api } from "@/lib/api";
import type {
  Edge,
  ExplorationNodePage,
  FindingAsset,
  Task,
  TaskNode,
  VerificationMetrics,
} from "@/lib/types";

export type WorkbenchState = "booting" | "ready" | "empty" | "degraded" | "error";
export type EvidenceState = "confirmed" | "reachable" | "passive" | "unknown" | "warning" | "broken";

export type SnapshotCounts = {
  records: number | null;
  withMaterial: number | null;
  needsMaterial: number | null;
  unreadable: number | null;
};

export type SnapshotRecord = {
  id: string;
  status: string;
};

export type TaskSnapshot = {
  title: string;
  counts: SnapshotCounts;
  records: SnapshotRecord[];
  markdown: string;
  warning: string;
};

export type WorkbenchRecord = {
  id: string;
  label: string;
  state: EvidenceState;
  stateLabel: string;
  summary: string;
  source: string;
  observedAt?: string;
  rawRef?: string;
  rawPayload?: string;
  node?: TaskNode;
  assets: Array<{ type: string; label: string }>;
};

export type TaskWorkbench = {
  task: Task;
  snapshot: TaskSnapshot | null;
  graph: ExplorationNodePage | null;
  metrics: VerificationMetrics | null;
  records: WorkbenchRecord[];
  state: Exclude<WorkbenchState, "booting">;
  failures: string[];
};

const ALLOWED_ASSET_TYPES = new Set(["root_domain", "ip", "subdomain", "app", "service", "endpoint"]);

function finiteCount(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) && value >= 0 ? value : null;
}

function countFrom(markdown: string, label: string): number | null {
  const match = markdown.match(new RegExp(String.raw`-\s*${label}：\s*(\d+)`));
  return match ? Number(match[1]) : null;
}

export function parseTaskSnapshot(markdown: string): TaskSnapshot {
  const records: SnapshotRecord[] = [];
  const pattern = /-\s*节点\s*#([^：:\s]+)：\s*([^\n]+)/g;
  for (const match of markdown.matchAll(pattern)) {
    records.push({ id: match[1], status: match[2].trim() });
  }
  return {
    title: markdown.match(/^#\s*(.+)$/m)?.[1]?.trim() ?? "任务级快照",
    counts: {
      records: countFrom(markdown, "本页记录"),
      withMaterial: countFrom(markdown, "有材料待核"),
      needsMaterial: countFrom(markdown, "待补材料"),
      unreadable: countFrom(markdown, "记录不可读"),
    },
    records,
    markdown,
    warning:
      markdown.includes("验证闸门") || markdown.includes("不是验证")
        ? "任务级快照未经过验证闸门过滤；此处记录不等于已确认漏洞。"
        : "任务级快照的验证闸门说明缺失，状态只能按未复核处理。",
  };
}

function parsePayload(payload?: string): Record<string, unknown> | null {
  if (!payload || !payload.trim()) return null;
  try {
    const parsed: unknown = JSON.parse(payload);
    return parsed && typeof parsed === "object" && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : null;
  } catch {
    return null;
  }
}

function hasMaterial(value: unknown): boolean {
  if (value === null || value === undefined) return false;
  if (typeof value === "string") return value.trim().length > 0;
  if (Array.isArray(value)) return value.some(hasMaterial);
  if (typeof value === "object") return Object.values(value as Record<string, unknown>).some(hasMaterial);
  return true;
}

function stateFromSnapshotStatus(status?: string): { state: EvidenceState; label: string } | null {
  if (!status) return null;
  if (status.includes("有材料")) return { state: "warning", label: "有材料待核" };
  if (status.includes("待补")) return { state: "unknown", label: "待补材料" };
  if (status.includes("不可读")) return { state: "broken", label: "记录不可读" };
  return null;
}

function inspectRecord(node: TaskNode | undefined, statusHint?: string): {
  state: EvidenceState;
  label: string;
  summary: string;
  rawPayload?: string;
} {
  if (!node?.payload) {
    return { state: "broken", label: "记录不可读", summary: "原始记录引用缺失；未复核。" };
  }
  const parsed = parsePayload(node.payload);
  if (!parsed) {
    return { state: "broken", label: "记录不可读", summary: "原始记录无法解析；未复核。", rawPayload: node.payload };
  }
  const hint = stateFromSnapshotStatus(statusHint);
  const hasEvidence = hasMaterial(parsed.evidence);
  if (hint?.state === "broken") {
    return { ...hint, summary: "任务快照标记为不可读；原始记录仅作核对，不形成验证结论。", rawPayload: node.payload };
  }
  if (hasEvidence || hint?.state === "warning") {
    return {
      state: "warning",
      label: "有材料待核",
      summary: "原始记录含材料，但尚未通过验证闸门。",
      rawPayload: node.payload,
    };
  }
  return {
    state: "unknown",
    label: "待补材料",
    summary: "原始记录未提供可核材料；未复核。",
    rawPayload: node.payload,
  };
}

function safeText(value: unknown): string | undefined {
  return typeof value === "string" && value.trim() ? value.trim() : undefined;
}

function recordLabel(node: TaskNode | undefined, id: string): string {
  const parsed = parsePayload(node?.payload);
  const name = safeText(parsed?.name) ?? safeText(parsed?.vulnclass) ?? safeText(parsed?.title);
  return name ?? (node ? `${node.type} · ${id}` : `图记录 · ${id}`);
}

function recordSummary(node: TaskNode | undefined, fallback: string): string {
  const parsed = parsePayload(node?.payload);
  return safeText(parsed?.summary) ?? safeText(parsed?.description) ?? fallback;
}

function normalizeAssets(assets: FindingAsset[] | undefined): Array<{ type: string; label: string }> {
  if (!assets?.length) return [];
  return assets.map((asset) => ({
    type: ALLOWED_ASSET_TYPES.has(asset.type) ? asset.type : "未复核",
    label: asset.label || "未复核",
  }));
}

function recordFrom(
  id: string,
  node: TaskNode | undefined,
  statusHint: string | undefined,
  assets: FindingAsset[] | undefined,
): WorkbenchRecord {
  const inspected = inspectRecord(node, statusHint);
  return {
    id,
    label: recordLabel(node, id),
    state: inspected.state,
    stateLabel: inspected.label,
    summary: recordSummary(node, inspected.summary),
    source: node ? "GET /api/exploration/nodes" : "GET /api/report",
    observedAt: node?.ts,
    rawRef: node?.payload ? `node:${node.id}` : undefined,
    rawPayload: inspected.rawPayload,
    node,
    assets: normalizeAssets(assets),
  };
}

function buildRecords(snapshot: TaskSnapshot | null, graph: ExplorationNodePage | null): WorkbenchRecord[] {
  const nodes = new Map((graph?.items ?? []).map((node) => [String(node.id), node]));
  const graphAssets = graph?.assets ?? {};
  if (snapshot?.records.length) {
    return snapshot.records.map((record) => recordFrom(record.id, nodes.get(record.id), record.status, graphAssets[record.id]));
  }
  return (graph?.items ?? []).map((node) => recordFrom(String(node.id), node, undefined, graphAssets[String(node.id)]));
}

function resultError(result: PromiseSettledResult<unknown>, source: string): string | null {
  if (result.status === "fulfilled") return null;
  const reason = result.reason;
  const detail = reason instanceof Error ? reason.message : String(reason ?? "未知错误");
  return `${source}：${detail}`;
}

export async function loadTaskWorkbench(task: Task): Promise<TaskWorkbench> {
  const [reportResult, graphResult, metricsResult] = await Promise.allSettled([
    api.report(task.id),
    api.explorationNodes(task.id, { page: 1, size: 100, order: "asc" }),
    api.verificationMetrics(task.id),
  ]);

  const snapshot = reportResult.status === "fulfilled" && typeof reportResult.value === "string"
    ? parseTaskSnapshot(reportResult.value)
    : null;
  const graph = graphResult.status === "fulfilled" ? graphResult.value : null;
  const metrics = metricsResult.status === "fulfilled" ? metricsResult.value : null;
  const failures = [
    resultError(reportResult, "GET /api/report"),
    resultError(graphResult, "GET /api/exploration/nodes"),
    resultError(metricsResult, "GET /api/metrics/verification"),
  ].filter((value): value is string => Boolean(value));
  const records = buildRecords(snapshot, graph);
  const allSourcesFailed = !snapshot && !graph && !metrics;
  const state: Exclude<WorkbenchState, "booting"> = allSourcesFailed
    ? "error"
    : failures.length > 0
      ? "degraded"
      : records.length === 0
        ? "empty"
        : "ready";

  return { task, snapshot, graph, metrics, records, state, failures };
}

export function taskTitle(task: Task): string {
  return task.name?.trim() || task.description?.trim() || `任务 ${task.id}`;
}

export function taskStatusLabel(status: Task["status"]): string {
  const labels: Record<Task["status"], string> = {
    created: "已创建",
    queued: "排队中",
    running: "运行中",
    paused: "已暂停",
    done: "已完成",
    failed: "失败",
    timeout: "超时",
  };
  return labels[status] ?? "未复核";
}

export function formatObservedAt(value?: string): string {
  if (!value) return "未复核";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "未复核" : date.toLocaleString("zh-CN", { hour12: false });
}

export function countKnown(values: Array<number | null>): boolean {
  return values.every((value) => value !== null);
}

export function finiteMetric(value: unknown): number | null {
  return finiteCount(value);
}

export type { Edge };
