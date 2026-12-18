// Operations overview projection for the Maixu home workbench.
//
// Pure, deterministic derivation from GET /api/tasks and GET /api/sapper/state.
// Everything here reuses the existing budget/timeline utilities so the overview
// never invents a status count, budget limit or timeline row: explicit
// budget_steps=0 stays 0, a missing sidecar stays untracked, and truncated
// traces keep their shown/total pair.

import {
  buildIntentBudgetTimeline,
  deriveIntentBudget,
  deriveIntentBudgetProvenance,
  type IntentBudgetProvenance,
  type IntentBudgetTimelineEntry,
} from "./intent-budget-timeline";
import type { SapperState, Task } from "./types";

export const OVERVIEW_RECENT_TASK_LIMIT = 5;
export const OVERVIEW_TIMELINE_LIMIT = 6;

export interface OverviewTaskSummary {
  total: number;
  running: number;
  queued: number;
  failed: number;
  paused: number;
  done: number;
  doneToday: number;
}

export interface OverviewBudget {
  provenance: IntentBudgetProvenance;
  total: number;
  spent: number;
  left: number;
  /** policy declares budget_steps=0 explicitly (not an untracked fallback). */
  explicitZero: boolean;
  /** Source ref from the timeline projection (e.g. policy:budget_steps). */
  evidenceRef: string;
  noSidecar: boolean;
}

export interface OverviewTrace {
  shown: number;
  total: number;
  truncated: boolean;
}

export interface OverviewFrontier {
  ready: number;
  blocked: number;
}

export interface OverviewGuard {
  stalled: number;
  banned: number;
  restarts: number;
}

export type OverviewAttentionKind =
  | "failedTask"
  | "blocked"
  | "denied"
  | "banned"
  | "budgetUntracked"
  | "budgetExhausted"
  | "traceTruncated";

export interface OverviewAttentionItem {
  key: string;
  kind: OverviewAttentionKind;
  count: number;
  /** Evidence references; empty means the source did not record one. */
  refs: string[];
  /** Optional real shown/total or budget value. */
  value?: string;
}

export interface OperationsOverviewModel {
  summary: OverviewTaskSummary;
  currentTask: Task | null;
  recentTasks: Task[];
  timeline: IntentBudgetTimelineEntry[];
  timelineTotal: number;
  budget: OverviewBudget | null;
  trace: OverviewTrace | null;
  frontier: OverviewFrontier | null;
  guard: OverviewGuard | null;
  steps: number | null;
  mode: string | null;
  attention: OverviewAttentionItem[];
}

export interface OperationsOverviewInput {
  tasks: Task[];
  state: SapperState | null;
  activeId?: string;
  now?: Date;
}

function finiteNumber(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) ? value : null;
}

function parseTime(value: string | undefined): number {
  if (!value) return 0;
  const ms = Date.parse(value);
  return Number.isFinite(ms) ? ms : 0;
}

function taskCompletedAt(task: Task): Date | null {
  if (task.completed_at) {
    const parsed = new Date(task.completed_at);
    if (!Number.isNaN(parsed.getTime())) return parsed;
  }
  const completedUnix = finiteNumber(task.completed_unix);
  if (completedUnix !== null && completedUnix > 0) return new Date(completedUnix * 1000);
  return null;
}

export function isDoneToday(task: Task, now: Date = new Date()): boolean {
  if (task.status !== "done") return false;
  const completed = taskCompletedAt(task);
  if (!completed) return false;
  return (
    completed.getFullYear() === now.getFullYear() &&
    completed.getMonth() === now.getMonth() &&
    completed.getDate() === now.getDate()
  );
}

export function summarizeTasks(tasks: Task[], now: Date = new Date()): OverviewTaskSummary {
  const summary: OverviewTaskSummary = {
    total: tasks.length,
    running: 0,
    queued: 0,
    failed: 0,
    paused: 0,
    done: 0,
    doneToday: 0,
  };
  for (const task of tasks) {
    switch (task.status) {
      case "running":
        summary.running += 1;
        break;
      case "queued":
        summary.queued += 1;
        break;
      case "failed":
        summary.failed += 1;
        break;
      case "paused":
        summary.paused += 1;
        break;
      case "done":
        summary.done += 1;
        if (isDoneToday(task, now)) summary.doneToday += 1;
        break;
      default:
        break;
    }
  }
  return summary;
}

function taskRecencySeconds(task: Task): number {
  const activityUnix = finiteNumber(task.last_activity_unix);
  if (activityUnix !== null && activityUnix > 0) return activityUnix;
  const completedUnix = finiteNumber(task.completed_unix);
  if (completedUnix !== null && completedUnix > 0) return completedUnix;
  const activity = parseTime(task.last_activity);
  if (activity > 0) return Math.floor(activity / 1000);
  const completed = parseTime(task.completed_at);
  if (completed > 0) return Math.floor(completed / 1000);
  const created = parseTime(task.created_at);
  if (created > 0) return Math.floor(created / 1000);
  const createdUnix = finiteNumber(task.created_unix);
  return createdUnix !== null && createdUnix > 0 ? createdUnix : 0;
}

/** Most recent activity first; id descending breaks ties deterministically. */
export function recentTasks(tasks: Task[], limit: number = OVERVIEW_RECENT_TASK_LIMIT): Task[] {
  const safeLimit = Number.isFinite(limit) ? Math.max(0, Math.floor(limit)) : OVERVIEW_RECENT_TASK_LIMIT;
  return [...tasks]
    .sort((a, b) => {
      const delta = taskRecencySeconds(b) - taskRecencySeconds(a);
      if (delta !== 0) return delta;
      return b.id.localeCompare(a.id);
    })
    .slice(0, safeLimit);
}

/**
 * The task whose run state is shown in the "current run" card:
 * 1) a running task, 2) the server's active task, 3) a queued task,
 * 4) the most recently active task.
 */
export function pickCurrentTask(tasks: Task[], activeId = ""): Task | null {
  if (tasks.length === 0) return null;
  const running = tasks.find((task) => task.status === "running");
  if (running) return running;
  if (activeId) {
    const active = tasks.find((task) => task.id === activeId);
    if (active) return active;
  }
  const queued = tasks.find((task) => task.status === "queued");
  if (queued) return queued;
  return recentTasks(tasks, 1)[0] ?? tasks[0] ?? null;
}

/** Last known activity timestamp; returns undefined when the task has none. */
export function taskUpdatedAt(task: Task): string | undefined {
  if (task.last_activity?.trim()) return task.last_activity;
  if (task.completed_at?.trim()) return task.completed_at;
  const activityUnix = finiteNumber(task.last_activity_unix);
  if (activityUnix !== null && activityUnix > 0) return new Date(activityUnix * 1000).toISOString();
  const completedUnix = finiteNumber(task.completed_unix);
  if (completedUnix !== null && completedUnix > 0) return new Date(completedUnix * 1000).toISOString();
  if (task.created_at?.trim()) return task.created_at;
  return undefined;
}

function uniqueRefs(entries: IntentBudgetTimelineEntry[]): string[] {
  const seen = new Set<string>();
  const refs: string[] = [];
  for (const entry of entries) {
    const ref = entry.evidence_ref?.trim();
    if (!ref || seen.has(ref)) continue;
    seen.add(ref);
    refs.push(ref);
    if (refs.length >= 3) break;
  }
  return refs;
}

function statusAttention(
  entries: IntentBudgetTimelineEntry[],
  kind: "blocked" | "denied" | "banned",
): OverviewAttentionItem | null {
  const matched = entries.filter((entry) => entry.kind !== "budget" && entry.status === kind);
  if (matched.length === 0) return null;
  return {
    key: kind,
    kind,
    count: matched.length,
    refs: uniqueRefs(matched),
  };
}

function fallbackBudgetEvidence(provenance: IntentBudgetProvenance, state: SapperState): string {
  if (provenance === "policy") return "policy:budget_steps";
  if (provenance === "convergence") return "convergence:budget_total";
  return state.has_sidecar === false ? "sidecar:absent" : "budget:untracked";
}

export function buildOperationsOverview(input: OperationsOverviewInput): OperationsOverviewModel {
  const { tasks, state, activeId = "", now = new Date() } = input;
  const summary = summarizeTasks(tasks, now);
  const currentTask = pickCurrentTask(tasks, activeId);
  const recent = recentTasks(tasks);

  const failedTasks = tasks.filter((task) => task.status === "failed");
  const failedAttention: OverviewAttentionItem[] = failedTasks.length
    ? [
        {
          key: "failedTask",
          kind: "failedTask",
          count: failedTasks.length,
          refs: failedTasks
            .slice(0, 3)
            .map((task) => `task:${task.id}`)
            .filter((ref) => ref !== "task:"),
        },
      ]
    : [];

  if (!state) {
    return {
      summary,
      currentTask,
      recentTasks: recent,
      timeline: [],
      timelineTotal: 0,
      budget: null,
      trace: null,
      frontier: null,
      guard: null,
      steps: null,
      mode: null,
      attention: failedAttention,
    };
  }

  const timelineAll = buildIntentBudgetTimeline({
    snapshot: state,
    activity: state.trace,
    metrics: state.metrics,
  });
  const timeline = timelineAll.slice(-OVERVIEW_TIMELINE_LIMIT);

  const budgetState = deriveIntentBudget({ snapshot: state, metrics: state.metrics });
  const provenance = deriveIntentBudgetProvenance({ snapshot: state, metrics: state.metrics });
  const budgetEntry = [...timelineAll].reverse().find((entry) => entry.kind === "budget") ?? null;
  const evidenceRef = budgetEntry?.evidence_ref?.trim() || fallbackBudgetEvidence(provenance, state);
  const budget: OverviewBudget = {
    provenance,
    total: budgetState.budget_total,
    spent: budgetState.budget_spent,
    left: budgetState.budget_left,
    explicitZero: provenance === "policy" && budgetState.budget_total === 0,
    evidenceRef,
    noSidecar: state.has_sidecar === false,
  };

  const traceList = Array.isArray(state.trace) ? state.trace : [];
  const traceShown = traceList.length;
  const traceTotalValue = finiteNumber(state.trace_total);
  const traceTotal = traceTotalValue !== null ? traceTotalValue : traceShown;
  const trace: OverviewTrace = {
    shown: traceShown,
    total: traceTotal,
    truncated: Boolean(state.trace_truncated) || traceTotal > traceShown,
  };

  const frontier: OverviewFrontier = {
    ready: Array.isArray(state.frontier?.ready) ? state.frontier.ready.length : 0,
    blocked: Array.isArray(state.frontier?.blocked) ? state.frontier.blocked.length : 0,
  };

  const guardRestarts = finiteNumber(state.guard?.restarts);
  const metricRestarts = finiteNumber(state.metrics?.restarts);
  const guard: OverviewGuard = {
    stalled: Array.isArray(state.guard?.stalled) ? state.guard.stalled.length : 0,
    banned: Array.isArray(state.guard?.banned_list) ? state.guard.banned_list.length : 0,
    restarts: guardRestarts ?? metricRestarts ?? 0,
  };

  const steps = finiteNumber(state.metrics?.steps);
  const mode = typeof state.mode === "string" && state.mode ? state.mode : null;

  const attention: OverviewAttentionItem[] = [...failedAttention];
  const blocked = statusAttention(timelineAll, "blocked");
  if (blocked) attention.push(blocked);
  const denied = statusAttention(timelineAll, "denied");
  if (denied) attention.push(denied);
  const banned = statusAttention(timelineAll, "banned");
  if (banned) attention.push(banned);

  if (provenance === "untracked") {
    attention.push({
      key: "budgetUntracked",
      kind: "budgetUntracked",
      count: 1,
      refs: [evidenceRef],
    });
  } else if (budget.total > 0 && budget.left <= 0) {
    attention.push({
      key: "budgetExhausted",
      kind: "budgetExhausted",
      count: 1,
      refs: [evidenceRef],
      value: `${budget.left}/${budget.total}`,
    });
  }

  if (trace.truncated) {
    attention.push({
      key: "traceTruncated",
      kind: "traceTruncated",
      count: 1,
      refs: ["trace:truncated"],
      value: `${trace.shown}/${trace.total}`,
    });
  }

  return {
    summary,
    currentTask,
    recentTasks: recent,
    timeline,
    timelineTotal: timelineAll.length,
    budget,
    trace,
    frontier,
    guard,
    steps,
    mode,
    attention,
  };
}
