// IntentBudgetTimeline — pure projection from the real Sapper run snapshot
// (/api/sapper/state: graph/activity/denied/metrics/convergence/policy) into a
// deterministic timeline. No network, no shell, no model calls, no hardcoded
// budget: every number either comes from the snapshot or is derived from its
// budget_steps and steps using the same rule as sapper.State.Converge.
//
// Kind is a closed whitelist — untrusted/AI-shaped input can never introduce a
// new timeline Kind.

import type {
  SapperFact,
  SapperIntent,
  SapperMetrics,
  SapperPolicy,
  SapperState,
  SapperTrace,
} from "./types";

export const INTENT_TIMELINE_KINDS = ["intent", "fact", "verification", "decision", "budget"] as const;
export type IntentTimelineKind = (typeof INTENT_TIMELINE_KINDS)[number];

export interface IntentBudgetTimelineEntry {
  ts: string;
  kind: IntentTimelineKind;
  label: string;
  status: string;
  budget_left: number;
  evidence_ref: string;
}

export interface IntentBudgetTimelineSnapshot {
  graph?: Partial<SapperState["graph"]>;
  frontier?: Partial<SapperState["frontier"]>;
  metrics?: Partial<SapperMetrics>;
  convergence?: Partial<SapperState["convergence"]>;
  guard?: Partial<SapperState["guard"]>;
  trace?: SapperTrace[];
  trace_total?: number;
  trace_truncated?: boolean;
  has_sidecar?: boolean;
  denied?: SapperTrace[];
  policy?: Partial<SapperPolicy>;
}

export interface IntentBudgetTimelineInput {
  snapshot: IntentBudgetTimelineSnapshot;
  activity?: SapperTrace[];
  metrics?: Partial<SapperMetrics>;
}

export interface IntentBudgetState {
  budget_total: number;
  budget_spent: number;
  budget_left: number;
}

export type IntentBudgetProvenance = "policy" | "convergence" | "untracked";

interface DraftEntry extends IntentBudgetTimelineEntry {
  _order: number;
  _step?: number;
}

export function isIntentTimelineKind(value: unknown): value is IntentTimelineKind {
  return typeof value === "string" && (INTENT_TIMELINE_KINDS as readonly string[]).includes(value);
}

export function normalizeIntentTimelineKind(value: unknown): IntentTimelineKind {
  return isIntentTimelineKind(value) ? value : "decision";
}

function num(value: unknown): number {
  const n = typeof value === "number" ? value : Number(value);
  return Number.isFinite(n) ? n : 0;
}

function text(value: unknown): string {
  return typeof value === "string" ? value.trim() : "";
}

function stepOf(value: unknown): number | undefined {
  const n = typeof value === "number" ? value : Number(value);
  return Number.isFinite(n) && n >= 0 ? n : undefined;
}

/**
 * Where the budget number is allowed to come from:
 * - policy: explicit policy.budget_steps (including a real 0 = no step budget)
 * - convergence: policy is missing/degraded, fall back to convergence.budget_total
 * - untracked: no sidecar or no usable policy/convergence → unknown/untracked,
 *   never pretend the default 80/80 policy is a tracked budget.
 */
export function deriveIntentBudgetProvenance(
  input: Pick<IntentBudgetTimelineInput, "snapshot" | "metrics">,
): IntentBudgetProvenance {
  const snapshot = input.snapshot ?? {};
  if (snapshot.has_sidecar === false) return "untracked";
  const policyBudget = snapshot.policy?.budget_steps;
  if (policyBudget !== undefined && policyBudget !== null) return "policy";
  const convergenceTotal = snapshot.convergence?.budget_total;
  if (convergenceTotal !== undefined && convergenceTotal !== null && num(convergenceTotal) > 0) {
    return "convergence";
  }
  return "untracked";
}

/**
 * Derive remaining budget exactly like sapper.State.Converge:
 * budget_steps > 0 ? max(0, budget_steps - steps) : 0.
 * convergence.budget_total / budget_spent are used only as additive fallbacks
 * for degraded snapshots that omitted policy/metrics; a stale budget_left is
 * never copied through. Untracked snapshots return zero budget rather than
 * presenting an invented limit.
 */
export function deriveIntentBudget(
  input: Pick<IntentBudgetTimelineInput, "snapshot" | "metrics">,
): IntentBudgetState {
  const snapshot = input.snapshot ?? {};
  const provenance = deriveIntentBudgetProvenance(input);
  if (provenance === "untracked") {
    return { budget_total: 0, budget_spent: 0, budget_left: 0 };
  }
  const policyTotal = Math.max(0, num(snapshot.policy?.budget_steps));
  const convergenceTotal = Math.max(0, num(snapshot.convergence?.budget_total));
  const budgetTotal = provenance === "policy" ? policyTotal : convergenceTotal;
  const metricRaw =
    input.metrics?.steps !== undefined && input.metrics?.steps !== null
      ? input.metrics?.steps
      : snapshot.metrics?.steps;
  const hasMetricSteps = metricRaw !== undefined && metricRaw !== null;
  const metricSteps = Math.max(0, num(metricRaw));
  const convergenceSpent = Math.max(0, num(snapshot.convergence?.budget_spent));
  const budgetSpent = hasMetricSteps ? metricSteps : convergenceSpent;
  const budgetLeft = budgetTotal > 0 ? Math.max(0, budgetTotal - budgetSpent) : 0;
  return { budget_total: budgetTotal, budget_spent: budgetSpent, budget_left: budgetLeft };
}

function budgetLeftAt(step: number | undefined, budget: IntentBudgetState): number {
  if (budget.budget_total <= 0) return 0;
  if (step === undefined) return budget.budget_left;
  return Math.max(0, budget.budget_total - step);
}

function traceKind(event: string): IntentTimelineKind {
  switch (event) {
    case "admit":
      return "intent";
    case "verify":
      return "verification";
    default:
      return "decision";
  }
}

function traceStatus(event: string, code: string): string {
  switch (event) {
    case "admit":
      return "admitted";
    case "deny":
      return "denied";
    case "verify":
      return code === "pass" ? "passed" : code === "fail" ? "failed" : code || "recorded";
    case "ban":
      return "banned";
    case "restart":
      return "restarted";
    case "converge":
      return "converged";
    case "observe":
      return code || "recorded";
    default:
      return code || "recorded";
  }
}

function traceEvidenceRef(trace: SapperTrace, event: string): string {
  const subject = text(trace.intent) || text(trace.fact) || `step${num(trace.step)}`;
  const code = text(trace.code);
  return code ? `trace:${event}:${subject}:${code}` : `trace:${event}:${subject}`;
}

function traceKey(trace: SapperTrace): string {
  return [
    text(trace.ts),
    num(trace.epoch),
    num(trace.step),
    text(trace.event),
    text(trace.intent),
    text(trace.fact),
    text(trace.code),
    text(trace.detail),
  ].join("|");
}

function traceLabel(trace: SapperTrace, intentById: Map<string, SapperIntent>): string {
  const detail = text(trace.detail);
  if (detail) return detail;
  const intent = trace.intent ? intentById.get(trace.intent) : undefined;
  return text(intent?.desc) || text(intent?.title) || text(trace.code) || text(trace.event) || "event";
}

function appendTrace(
  drafts: DraftEntry[],
  trace: SapperTrace,
  intentById: Map<string, SapperIntent>,
  budget: IntentBudgetState,
  order: number,
  forcedDenied: boolean,
): number {
  const event = text(trace.event) || "event";
  const code = text(trace.code);
  const kind = normalizeIntentTimelineKind(traceKind(event));
  drafts.push({
    ts: text(trace.ts),
    kind,
    label: traceLabel(trace, intentById),
    status: forcedDenied ? "denied" : traceStatus(event, code),
    budget_left: budgetLeftAt(stepOf(trace.step), budget),
    evidence_ref: traceEvidenceRef(trace, event),
    _order: order,
    _step: stepOf(trace.step),
  });
  return order + 1;
}

function labelForFact(fact: SapperFact): string {
  return (
    text(fact.title) ||
    text(fact.data?.summary) ||
    text(fact.data?.title) ||
    text(fact.kind) ||
    text(fact.id) ||
    "fact"
  );
}

/**
 * Project one Sapper snapshot + activity + metrics into a stable timeline.
 * Returns an empty array for an empty snapshot (the UI renders its empty state).
 */
export function buildIntentBudgetTimeline(
  input: IntentBudgetTimelineInput,
): IntentBudgetTimelineEntry[] {
  const snapshot = input.snapshot ?? {};
  const activity = Array.isArray(input.activity)
    ? input.activity
    : Array.isArray(snapshot.trace)
      ? snapshot.trace
      : [];
  const metrics = input.metrics ?? snapshot.metrics ?? {};
  const budget = deriveIntentBudget({ snapshot, metrics });
  const budgetProvenance = deriveIntentBudgetProvenance({ snapshot, metrics });

  const facts = Array.isArray(snapshot.graph?.facts) ? snapshot.graph?.facts ?? [] : [];
  const intents = Array.isArray(snapshot.graph?.intents) ? snapshot.graph?.intents ?? [] : [];
  const blocked = Array.isArray(snapshot.frontier?.blocked) ? snapshot.frontier?.blocked ?? [] : [];
  const denied = Array.isArray(snapshot.denied) ? snapshot.denied ?? [] : [];
  const bannedList = Array.isArray(snapshot.guard?.banned_list) ? snapshot.guard?.banned_list ?? [] : [];

  const intentById = new Map<string, SapperIntent>();
  for (const intent of intents) {
    if (intent && typeof intent.id === "string") intentById.set(intent.id, intent);
  }

  const drafts: DraftEntry[] = [];
  let order = 0;

  // 1) Activity trace: control-plane events (admit/verify/observe/deny/ban/restart/converge).
  const traceKeys = new Set<string>();
  let banTraces = 0;
  for (const trace of activity) {
    if (!trace) continue;
    traceKeys.add(traceKey(trace));
    if (text(trace.event) === "ban") banTraces += 1;
    order = appendTrace(drafts, trace, intentById, budget, order, false);
  }

  // 2) Denied decisions that fell outside the trace tail window.
  if (Array.isArray(denied)) {
    for (const trace of denied) {
      if (!trace) continue;
      const key = traceKey(trace);
      if (traceKeys.has(key)) continue;
      order = appendTrace(drafts, trace, intentById, budget, order, true);
    }
  }

  // 3) Blocked frontier intents (pre-facts missing / family banned).
  const blockedKeys = new Set<string>();
  for (const item of blocked) {
    const intent = item?.intent;
    if (!intent || typeof intent.id !== "string") continue;
    const missing = Array.isArray(item.missing) ? item.missing.filter((v) => typeof v === "string" && v.trim()) : [];
    const key = `${intent.id}|${missing.join(",")}`;
    if (blockedKeys.has(key)) continue;
    blockedKeys.add(key);
    const base = text(intent.desc) || text(intent.title) || text(item.reason) || intent.id;
    const label = missing.length ? `${base} · ${missing.join(", ")}` : base;
    drafts.push({
      ts: text(intent.updated) || text(intent.created),
      kind: "decision",
      label,
      status: "blocked",
      budget_left: budget.budget_left,
      evidence_ref: `intent:${intent.id}`,
      _order: order,
    });
    order += 1;
  }

  // 4) Guard bans declared only in the snapshot (when no ban trace is present).
  if (banTraces === 0) {
    const families = [...new Set(bannedList.map(text).filter(Boolean))].sort();
    for (const family of families) {
      drafts.push({
        ts: "",
        kind: "decision",
        label: family,
        status: "banned",
        budget_left: budget.budget_left,
        evidence_ref: `guard:ban:${family}`,
        _order: order,
      });
      order += 1;
    }
  }

  // 5) Facts: real ids + timestamps + verification state.
  const sortedFacts = [...facts]
    .filter((fact): fact is SapperFact => Boolean(fact && typeof fact.id === "string"))
    .sort((a, b) => a.id.localeCompare(b.id));
  for (const fact of sortedFacts) {
    drafts.push({
      ts: text(fact.ts),
      kind: "fact",
      label: labelForFact(fact),
      status: fact.verified ? "verified" : "observed",
      budget_left: budget.budget_left,
      evidence_ref: `fact:${fact.id}`,
      _order: order,
    });
    order += 1;
  }

  // 6) Intents: state + timestamp as the snapshot sees them.
  for (const intent of intents) {
    if (!intent || typeof intent.id !== "string") continue;
    drafts.push({
      ts: text(intent.updated) || text(intent.created),
      kind: "intent",
      label: text(intent.desc) || text(intent.title) || intent.id,
      status: text(intent.state) || "proposed",
      budget_left: budget.budget_left,
      evidence_ref: `intent:${intent.id}`,
      _order: order,
    });
    order += 1;
  }

  if (drafts.length === 0) return [];

  // 7) Budget summary from derived values (never hardcoded) — always last.
  let latestTs = "";
  for (const draft of drafts) {
    if (draft.ts && draft.ts > latestTs) latestTs = draft.ts;
  }
  const budgetStatus =
    budgetProvenance === "untracked"
      ? "untracked"
      : budget.budget_total <= 0
        ? "unbounded"
        : budget.budget_left <= 0
          ? "exhausted"
          : "remaining";
  const budgetEvidence =
    budgetProvenance === "policy"
      ? "policy:budget_steps"
      : budgetProvenance === "convergence"
        ? "convergence:budget_total"
        : snapshot.has_sidecar === false
          ? "sidecar:absent"
          : "budget:untracked";
  const budgetDraft: DraftEntry = {
    ts: latestTs,
    kind: "budget",
    label: budgetProvenance === "untracked" ? "-" : `${budget.budget_left}/${budget.budget_total}`,
    status: budgetStatus,
    budget_left: budget.budget_left,
    evidence_ref: budgetEvidence,
    _order: order,
  };

  // Empty-ts rows (snapshot-only guard bans) sort as the earliest boundary,
  // while the budget summary row is pinned last regardless of its timestamp.
  drafts.sort((a, b) => {
    if (a.ts !== b.ts) return a.ts < b.ts ? -1 : 1;
    const as = a._step ?? Number.POSITIVE_INFINITY;
    const bs = b._step ?? Number.POSITIVE_INFINITY;
    if (as !== bs) return as - bs;
    const ae = a.evidence_ref.localeCompare(b.evidence_ref);
    if (ae !== 0) return ae;
    const al = a.label.localeCompare(b.label);
    if (al !== 0) return al;
    const ast = a.status.localeCompare(b.status);
    if (ast !== 0) return ast;
    return a._order - b._order;
  });

  return [...drafts, budgetDraft].map(({ ts, kind, label, status, budget_left, evidence_ref }) => ({
    ts,
    kind,
    label,
    status,
    budget_left,
    evidence_ref,
  }));
}