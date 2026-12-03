"use client";

import * as React from "react";
import {
  AlertTriangle,
  Check,
  ChevronDown,
  ClipboardCheck,
  Copy,
  Download,
  FileCheck2,
  FileWarning,
  GitBranch,
  Info,
  LoaderCircle,
  Network,
  RefreshCw,
  Search,
  ShieldCheck,
  TerminalSquare,
  X,
} from "lucide-react";

import { api } from "@/lib/api";
import {
  type EvidenceState,
  type SnapshotCounts,
  type TaskWorkbench,
  formatObservedAt,
  finiteMetric,
  loadTaskWorkbench,
  taskStatusLabel,
  taskTitle,
} from "@/lib/lance-workbench";
import type { Task, TaskNode } from "@/lib/types";

const STATE_LABELS: Record<EvidenceState, string> = {
  confirmed: "已确认",
  reachable: "当前可达",
  passive: "被动线索",
  unknown: "证据不足",
  warning: "待复核",
  broken: "记录不可读",
};

const STATE_MARKS: Record<EvidenceState, string> = {
  confirmed: "●",
  reachable: "○",
  passive: "·",
  unknown: "?",
  warning: "~",
  broken: "◇",
};

const ASSET_TYPES = ["root_domain", "ip", "subdomain", "app", "service", "endpoint"] as const;

function StateMark({ state }: { state: EvidenceState }) {
  return <span className="lance-state-mark" data-state={state} aria-hidden="true">{STATE_MARKS[state]}</span>;
}

function StateBadge({ state, label }: { state: EvidenceState; label?: string }) {
  return <span className="lance-state-badge" data-state={state}><StateMark state={state} /><span>{label ?? STATE_LABELS[state]}</span></span>;
}

function SectionHeading({ eyebrow, title, detail, action }: { eyebrow: string; title: string; detail?: string; action?: React.ReactNode }) {
  return <div className="lance-section-heading"><div><p className="lance-eyebrow">{eyebrow}</p><h2>{title}</h2>{detail ? <p className="lance-section-detail">{detail}</p> : null}</div>{action}</div>;
}

function CountCell({ label, value, tone }: { label: string; value: number | null; tone?: string }) {
  return <div className={`lance-count-cell ${tone ?? ""}`}><span className="lance-count-label">{label}</span><strong>{value === null ? "未复核" : value}</strong></div>;
}

function SnapshotCountsRow({ counts }: { counts: SnapshotCounts }) {
  return <div className="lance-count-grid" aria-label="任务级材料计数"><CountCell label="图记录" value={counts.records} /><CountCell label="有材料待核" value={counts.withMaterial} tone="tone-warning" /><CountCell label="待补材料" value={counts.needsMaterial} tone="tone-unknown" /><CountCell label="记录不可读" value={counts.unreadable} tone="tone-broken" /></div>;
}

function StateMessage({ state, onRetry, failures }: { state: TaskWorkbench["state"]; onRetry?: () => void; failures?: string[] }) {
  if (state === "ready") return null;
  const content: Record<Exclude<TaskWorkbench["state"], "ready">, { title: string; detail: string; icon: React.ReactNode }> = {
    error: { title: "无法读取任务核对单", detail: "报告、图记录与验证指标均未返回。没有可展示的结论。", icon: <X aria-hidden="true" /> },
    empty: { title: "没有可列出的图记录", detail: "当前 API 返回空数据；这不是“没有漏洞”的安全结论。", icon: <Info aria-hidden="true" /> },
    degraded: { title: "部分来源不可用", detail: "已保留可读取的记录；缺失字段与来源错误不会被填充为假数据。", icon: <AlertTriangle aria-hidden="true" /> },
  };
  const item = content[state];
  return <div className={`lance-state-message state-${state}`} role={state === "error" ? "alert" : "status"}><span className="lance-message-icon">{item.icon}</span><div><strong>{item.title}</strong><p>{item.detail}</p>{failures?.length ? <ul className="lance-error-list">{failures.map((failure) => <li key={failure} className="evidence-mono">{failure}</li>)}</ul> : null}</div>{onRetry ? <button className="lance-button button-quiet" type="button" onClick={onRetry}><RefreshCw size={15} />重新读取</button> : null}</div>;
}

function TaskRow({ task, selected, onSelect }: { task: Task; selected: boolean; onSelect: () => void }) {
  const count = task.findings ? Object.values(task.findings).reduce((sum, value) => sum + value, 0) : null;
  return <button className={`lance-task-row ${selected ? "is-selected" : ""}`} type="button" onClick={onSelect} aria-pressed={selected}><span className="lance-task-id evidence-mono">{task.id}</span><span className="lance-task-main"><strong>{taskTitle(task)}</strong><span>{task.goal || "目标未提供"}</span></span><span className="lance-task-status">{taskStatusLabel(task.status)}</span><span className="lance-task-findings">{count === null ? "未复核" : count}</span></button>;
}

function RawDetail({ recordId, node, payload, onClose }: { recordId: string; node?: TaskNode; payload?: string; onClose: () => void }) {
  const [copied, setCopied] = React.useState(false);
  const copy = async () => {
    if (!payload) return;
    try { await navigator.clipboard.writeText(payload); setCopied(true); window.setTimeout(() => setCopied(false), 1400); } catch { setCopied(false); }
  };
  return <aside className="lance-detail-panel" aria-label={`原始记录 ${recordId}`}><div className="lance-detail-header"><div><p className="lance-eyebrow">DETAIL PANEL</p><h3>原始记录</h3></div><button className="lance-icon-button" type="button" onClick={onClose} aria-label="关闭原始记录"><X size={17} /></button></div><dl className="lance-detail-meta"><div><dt>记录 ID</dt><dd className="evidence-mono">{recordId}</dd></div><div><dt>图节点类型</dt><dd>{node?.type ?? "未复核"}</dd></div><div><dt>图节点状态</dt><dd>{node?.state ?? "未复核"}</dd></div><div><dt>来源</dt><dd>{node?.origin ?? "GET /api/report"}</dd></div></dl><div className="lance-raw-block"><div className="lance-raw-toolbar"><span>原始 payload</span><button className="lance-button button-quiet" type="button" onClick={copy} disabled={!payload}><Copy size={14} />{copied ? "已复制" : "复制"}</button></div>{payload ? <pre className="evidence-mono">{payload}</pre> : <p className="lance-unreviewed">未复核：原始记录引用缺失。</p>}</div><div className="lance-detail-note"><Info size={15} /><span>此面板只读原始记录，不执行动作，也不把 raw/unknown 变成已确认漏洞。</span></div></aside>;
}

function GraphPanel({ workbench, onSelectRecord }: { workbench: TaskWorkbench; onSelectRecord: (id: string) => void }) {
  const graph = workbench.graph;
  const items = graph?.items ?? [];
  const edges = graph?.edges ?? [];
  return <section className="lance-panel lance-graph-panel" aria-labelledby="graph-heading"><SectionHeading eyebrow="02 / 图记录" title="探索图记录" detail={graph ? `${graph.total} 条记录 · 当前页 ${items.length} 条` : "来源不可用时不显示虚构节点"} /><div className="lance-graph-legend" aria-label="图记录状态图例">{(Object.keys(STATE_LABELS) as EvidenceState[]).map((state) => <span key={state}><StateMark state={state} />{STATE_LABELS[state]}</span>)}</div>{!items.length ? <div className="lance-inline-empty">没有图记录。等待 API 返回真实节点。</div> : <div className="lance-record-list">{items.map((node) => { const record = workbench.records.find((item) => item.id === String(node.id)); return <button className="lance-record-row" type="button" key={node.id} onClick={() => onSelectRecord(String(node.id))}><span className="lance-record-index evidence-mono">{String(node.id).padStart(4, "0")}</span><span className="lance-record-copy"><strong>{record?.label ?? `${node.type} · ${node.id}`}</strong><span>{record?.summary ?? "未复核"}</span></span><span className="lance-record-type">{node.type}</span><StateBadge state={record?.state ?? "unknown"} label={record?.stateLabel} /><ChevronDown size={16} aria-hidden="true" /></button>; })}</div>}<div className="lance-graph-footer"><span><GitBranch size={15} />边记录：{edges.length ? edges.length : "未复核"}</span><span><Network size={15} />资产锚点来自图节点；不执行资产动作</span></div></section>;
}

function ReceiptPanel({ workbench, onExport }: { workbench: TaskWorkbench; onExport: () => void }) {
  const metrics = workbench.metrics?.metrics;
  const records = workbench.records;
  const verified = metrics?.verified ?? null;
  const unverified = metrics?.unverified ?? null;
  const missing = records.filter((record) => record.state === "unknown" || record.state === "broken").length;
  const needsReview = records.filter((record) => record.state === "warning").length;
  const verifiedReady = verified !== null && verified > 0;
  return <section className="lance-panel lance-receipt-panel" aria-labelledby="receipt-heading"><SectionHeading eyebrow="03 / 交付核对" title="交付检查" detail="只有 verified export 才是对外交付入口。" action={<button className="lance-button button-solid" type="button" onClick={onExport} disabled={!verifiedReady}><Download size={15} />导出 verified</button>} /><div className="lance-delivery-banner" data-ready={verifiedReady ? "yes" : "no"}><span className="lance-delivery-icon">{verifiedReady ? <ShieldCheck size={18} /> : <FileWarning size={18} />}</span><div><strong>{verifiedReady ? "存在可交付的已验证记录" : "当前没有可确认的对外交付"}</strong><p>{verifiedReady ? "导出入口受验证闸门保护，导出范围由后端决定。" : "raw、unknown、待复核与不可读记录不会被当作已确认漏洞。"}</p></div></div><div className="lance-receipt-grid"><CountCell label="总材料" value={workbench.snapshot?.counts.records ?? (records.length || null)} /><CountCell label="有材料待核" value={workbench.snapshot?.counts.withMaterial ?? needsReview} tone="tone-warning" /><CountCell label="待补/不可读" value={workbench.snapshot ? (workbench.snapshot.counts.needsMaterial ?? 0) + (workbench.snapshot.counts.unreadable ?? 0) : records.length ? missing : null} tone="tone-broken" /><CountCell label="verified" value={verified} tone="tone-confirmed" /></div><div className="lance-verification-meta"><div><span>未验证</span><strong>{unverified === null ? "未复核" : unverified}</strong></div><div><span>可重放率</span><strong>{metrics && finiteMetric(metrics.replayable_rate) !== null ? `${(Number(metrics.replayable_rate) * 100).toFixed(1)}%` : "未复核"}</strong></div><div><span>验证规则</span><strong>{metrics?.rule || "未复核"}</strong></div><div><span>验证来源</span><strong>{workbench.metrics?.ground_truth_only ? "ground-truth only" : "未复核"}</strong></div></div><div className="lance-next-step"><FileCheck2 size={16} /><span>{needsReview ? `下一步：复核 ${needsReview} 条有材料记录。` : missing ? `下一步：补齐 ${missing} 条记录的材料或原始引用。` : verifiedReady ? "下一步：检查导出文件后再交付。" : "下一步：等待真实验证数据。"}</span></div></section>;
}

function ConstraintsPanel({ task }: { task: Task }) {
  return <section className="lance-panel lance-constraints-panel" aria-labelledby="constraints-heading"><SectionHeading eyebrow="BOUNDARY" title="动作与证据边界" detail="只展示后端声明的边界，不在核对单内执行目标动作。" /><div className="lance-boundary-grid"><div><span className="lance-boundary-label">资产类型白名单</span><div className="lance-token-list">{ASSET_TYPES.map((type) => <span key={type} className="lance-token evidence-mono">{type}</span>)}</div></div><div><span className="lance-boundary-label">动作白名单</span><div className="lance-token-list"><span className="lance-token evidence-mono">replay</span><span className="lance-token evidence-mono">run_tpl</span><span className="lance-token evidence-mono">rerun</span><span className="lance-token evidence-mono">stop</span></div></div><div><span className="lance-boundary-label">本任务</span><span className="evidence-mono lance-boundary-value">{task.id}</span></div><div><span className="lance-boundary-label">闭合证据</span><span className="lance-boundary-value">无证据不闭合 · UI 只读</span></div></div></section>;
}

function Workbench({ workbench, onRetry }: { workbench: TaskWorkbench; onRetry: () => void }) {
  const [tab, setTab] = React.useState<"checklist" | "graph" | "receipt">("checklist");
  const [selectedRecord, setSelectedRecord] = React.useState<string | null>(null);
  const [exportError, setExportError] = React.useState<string | null>(null);
  const selected = selectedRecord ? workbench.records.find((record) => record.id === selectedRecord) : undefined;
  const doExport = async () => {
    setExportError(null);
    try {
      await api.exportFindings({ format: "md-single", scope: "filtered", filters: { task: workbench.task.id } });
    } catch (error) {
      setExportError(error instanceof Error ? error.message : "导出失败；未生成交付文件。");
    }
  };
  const counts = workbench.snapshot?.counts ?? { records: workbench.records.length || null, withMaterial: null, needsMaterial: null, unreadable: null };
  return <><div className="lance-workbench-head"><div><p className="lance-eyebrow">LANCE / ORCHESTRATION WORKBENCH</p><h1>任务核对单</h1><p className="lance-lede">以任务、图记录、交付检查为三条主线。证据先于解释。</p></div><div className="lance-task-context"><span className="lance-context-label">当前任务</span><strong>{taskTitle(workbench.task)}</strong><span className="evidence-mono">{workbench.task.id}</span><span className="lance-status-text">{taskStatusLabel(workbench.task.status)}</span></div></div><div className="lance-tabbar" role="tablist" aria-label="任务核对单主线"><button type="button" role="tab" aria-selected={tab === "checklist"} className={tab === "checklist" ? "is-active" : ""} onClick={() => setTab("checklist")}><ClipboardCheck size={16} />任务核对单</button><button type="button" role="tab" aria-selected={tab === "graph"} className={tab === "graph" ? "is-active" : ""} onClick={() => setTab("graph")}><GitBranch size={16} />图记录</button><button type="button" role="tab" aria-selected={tab === "receipt"} className={tab === "receipt" ? "is-active" : ""} onClick={() => setTab("receipt")}><FileCheck2 size={16} />交付检查</button></div><StateMessage state={workbench.state} onRetry={onRetry} failures={workbench.failures} />{workbench.snapshot ? <div className="lance-warning" role="note"><AlertTriangle size={17} /><span>{workbench.snapshot.warning}</span></div> : null}{exportError ? <div className="lance-warning state-error" role="alert"><AlertTriangle size={17} /><span>{exportError.includes("409") || exportError.includes("未验证") ? `正式导出被验证闸门拦截：${exportError}` : exportError}</span></div> : null}{tab === "checklist" ? <><section className="lance-panel lance-snapshot-panel" aria-labelledby="snapshot-heading"><SectionHeading eyebrow="01 / 任务" title="任务级快照" detail={workbench.snapshot ? "来自 GET /api/report；这里不代表验证结论。" : "报告来源未返回；计数不会被推测。"} action={<button className="lance-button button-quiet" type="button" onClick={onRetry}><RefreshCw size={15} />刷新来源</button>} /><SnapshotCountsRow counts={counts} />{workbench.snapshot ? <details className="lance-report-details"><summary>查看报告原文摘要</summary><pre className="evidence-mono">{workbench.snapshot.markdown}</pre></details> : <div className="lance-inline-empty">报告快照未复核。请使用图记录入口核对来源。</div>}</section><section className="lance-panel" aria-labelledby="records-heading"><SectionHeading eyebrow="REVIEW QUEUE" title="待核记录" detail="每一行都能打开原始记录；缺少引用只显示“未复核”。" /><div className="lance-review-list">{workbench.records.length ? workbench.records.map((record) => <button type="button" className="lance-review-row" key={record.id} onClick={() => setSelectedRecord(record.id)}><StateBadge state={record.state} label={record.stateLabel} /><span className="lance-review-main"><strong>{record.label}</strong><span>{record.summary}</span><small className="evidence-mono">{record.rawRef ?? "未复核"} · {formatObservedAt(record.observedAt)}</small></span><span className="lance-review-assets">{record.assets.length ? record.assets.map((asset) => <span className="lance-token" key={`${record.id}-${asset.type}-${asset.label}`}>{asset.type}</span>) : <span>资产未复核</span>}</span><ChevronDown size={16} /></button>) : <div className="lance-inline-empty">没有记录；未显示空洞的安全结论。</div>}</div></section></> : null}{tab === "graph" ? <GraphPanel workbench={workbench} onSelectRecord={setSelectedRecord} /> : null}{tab === "receipt" ? <ReceiptPanel workbench={workbench} onExport={doExport} /> : null}<ConstraintsPanel task={workbench.task} />{selected ? <RawDetail recordId={selected.id} node={selected.node} payload={selected.rawPayload} onClose={() => setSelectedRecord(null)} /> : null}</>;
}

export default function DashboardPage() {
  const [tasks, setTasks] = React.useState<Task[]>([]);
  const [activeTaskId, setActiveTaskId] = React.useState("");
  const [taskState, setTaskState] = React.useState<"loading" | "ready" | "empty" | "error">("loading");
  const [taskError, setTaskError] = React.useState<string | null>(null);
  const [workbench, setWorkbench] = React.useState<TaskWorkbench | null>(null);
  const [workbenchLoading, setWorkbenchLoading] = React.useState(false);
  const [query, setQuery] = React.useState("");

  const loadTasks = React.useCallback(async () => { setTaskState("loading"); setTaskError(null); try { const result = await api.tasks(); const completed = result.tasks.filter((task) => task.status === "done" || task.status === "failed" || task.status === "timeout"); setTasks(completed); const next = completed.some((task) => task.id === activeTaskId) ? activeTaskId : completed[0]?.id ?? ""; setActiveTaskId(next); setTaskState(completed.length ? "ready" : "empty"); } catch (error) { setTaskState("error"); setTaskError(error instanceof Error ? error.message : "GET /api/tasks 失败"); } }, [activeTaskId]);
  const loadWorkbench = React.useCallback(async (task: Task) => { setWorkbenchLoading(true); try { setWorkbench(await loadTaskWorkbench(task)); } finally { setWorkbenchLoading(false); } }, []);
  React.useEffect(() => { void loadTasks(); }, [loadTasks]);
  React.useEffect(() => { const task = tasks.find((item) => item.id === activeTaskId); if (task) void loadWorkbench(task); }, [activeTaskId, loadWorkbench, tasks]);
  const visibleTasks = tasks.filter((task) => `${task.id} ${task.name ?? ""} ${task.description} ${task.goal}`.toLowerCase().includes(query.trim().toLowerCase()));
  const currentTask = tasks.find((task) => task.id === activeTaskId);

  return <main className="lance-shell"><div className="lance-task-rail"><div className="lance-rail-heading"><div><span className="lance-eyebrow">TASK REGISTER</span><h2>已结束任务</h2></div><button type="button" className="lance-icon-button" aria-label="刷新任务" onClick={() => void loadTasks()}><RefreshCw size={16} /></button></div><label className="lance-search"><Search size={15} /><span className="sr-only">搜索任务</span><input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="按 ID、目标或描述搜索" /></label><div className="lance-rail-status">{taskState === "loading" ? "正在读取任务…" : taskState === "error" ? "任务来源错误" : `${visibleTasks.length} / ${tasks.length} 个已结束任务`}</div><div className="lance-task-list">{taskState === "loading" ? <div className="lance-rail-empty"><LoaderCircle className="lance-spin" size={18} />正在读取 GET /api/tasks</div> : null}{taskState === "error" ? <div className="lance-rail-empty"><FileWarning size={18} /><span>{taskError ?? "任务来源错误"}</span></div> : null}{taskState === "empty" ? <div className="lance-rail-empty"><Info size={18} />没有已结束任务</div> : null}{taskState === "ready" && !visibleTasks.length ? <div className="lance-rail-empty"><Search size={18} />没有匹配任务</div> : null}{visibleTasks.map((task) => <TaskRow task={task} selected={task.id === activeTaskId} onSelect={() => setActiveTaskId(task.id)} key={task.id} />)}</div><div className="lance-rail-footer"><TerminalSquare size={15} /><span>只读编排核对</span><span className="evidence-mono">static</span></div></div><div className="lance-main-column">{workbenchLoading && currentTask ? <div className="lance-loading-bar" role="status"><LoaderCircle className="lance-spin" size={16} />正在读取任务级报告、图记录与验证指标…</div> : null}{currentTask && workbench ? <Workbench workbench={workbench} onRetry={() => void loadWorkbench(currentTask)} /> : <div className="lance-empty-workspace"><ClipboardCheck size={25} /><h1>选择一个已结束任务开始核对</h1><p>任务、图记录与交付入口会在真实 API 返回后显示。</p></div>}</div></main>;
}
