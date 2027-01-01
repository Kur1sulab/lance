// CampaignTimeline — pure projection from a Maixu campaign snapshot
// (state / events / gates / evidence / budget) into a deterministic timeline.
//
// Invariants:
// - Pure: no IO, no clock, no randomness, no network, no defaults invented.
// - Missing or blank fields surface as the literal "unknown" (and null budget
//   numbers) instead of an empty string, 0 or a made-up default.
// - budget_steps is copied verbatim from the snapshot: explicit 0 stays 0 and
//   is projected as status "unbounded" (no step budget), never replaced by a
//   default limit and never a negative/NaN remainder.
// - blocked / uncertain statuses are terminal for every record kind: every
//   status alias (status / state / outcome / result / verdict / verification /
//   phase) is scanned first, blocked outranks uncertain, and a stray verified
//   or pass flag can never promote them.
// - Evidence refs come only from explicit evidence/provenance fields: a
//   record's own id is provenance, never an evidence_ref. Provenance strings
//   are retained verbatim (no trimming/prefixing/rewriting).
// - Negative budget totals or a negative spend are invalid input: they surface
//   as unknown/null instead of being clamped to 0.
// - Timestamps without an explicit zone are parsed as UTC (never host-local)
//   for ordering; ties on the same instant fall back to the raw timestamp
//   string, so input array order never changes the output.

export const CAMPAIGN_TIMELINE_KINDS = ["state", "event", "gate", "evidence", "budget"] as const;
export type CampaignTimelineKind = (typeof CAMPAIGN_TIMELINE_KINDS)[number];

export const CAMPAIGN_TIMELINE_UNKNOWN = "unknown";

/** A provenance reference object; its id / ref members are read in order. */
export interface CampaignProvenanceRef {
  id?: string | number;
  ref?: string | number;
  [key: string]: unknown;
}

/**
 * One provenance item accepted from a snapshot:
 * - strings are kept verbatim (never trimmed, prefixed or rewritten)
 * - finite numbers are rendered as decimal strings
 * - objects contribute their id, then ref (then @id, evidence_id, evidence_ref)
 * - booleans, null and undefined contribute nothing
 */
export type CampaignProvenanceItem = string | number | boolean | CampaignProvenanceRef | null | undefined;
export type CampaignProvenanceValue = CampaignProvenanceItem | CampaignProvenanceItem[];

export interface CampaignState {
  id?: string;
  status?: string;
  phase?: string;
  label?: string;
  summary?: string;
  name?: string;
  title?: string;
  ts?: string;
  timestamp?: string;
  updated_at?: string;
  updated?: string;
  evidence_id?: string;
  evidence?: CampaignProvenanceValue;
  provenance?: CampaignProvenanceValue;
  provenance_ids?: CampaignProvenanceItem[];
  [key: string]: unknown;
}

export interface CampaignEvent {
  id?: string;
  ts?: string;
  timestamp?: string;
  type?: string;
  event?: string;
  status?: string;
  outcome?: string;
  result?: string;
  detail?: string;
  label?: string;
  title?: string;
  message?: string;
  blocked?: boolean | string | number;
  uncertain?: boolean | string | number;
  evidence_id?: string;
  evidence_ref?: string;
  evidence?: CampaignProvenanceValue;
  provenance?: CampaignProvenanceValue;
  provenance_ids?: CampaignProvenanceItem[];
  source?: string;
  ref?: string;
  [key: string]: unknown;
}

export interface CampaignGate {
  id?: string;
  name?: string;
  gate?: string;
  ts?: string;
  timestamp?: string;
  status?: string;
  state?: string;
  result?: string;
  verdict?: string;
  pass?: boolean;
  passed?: boolean;
  blocked?: boolean | string | number;
  uncertain?: boolean | string | number;
  detail?: string;
  reason?: string;
  evidence_id?: string;
  evidence_ids?: CampaignProvenanceItem[];
  evidence_ref?: string;
  evidence?: CampaignProvenanceValue;
  provenance?: CampaignProvenanceValue;
  provenance_ids?: CampaignProvenanceItem[];
  source?: string;
  ref?: string;
  [key: string]: unknown;
}

export interface CampaignEvidence {
  id?: string;
  ts?: string;
  timestamp?: string;
  kind?: string;
  type?: string;
  title?: string;
  label?: string;
  name?: string;
  detail?: string;
  status?: string;
  state?: string;
  verification?: string;
  verdict?: string;
  verified?: boolean;
  blocked?: boolean | string | number;
  uncertain?: boolean | string | number;
  evidence_id?: string;
  evidence_ids?: CampaignProvenanceItem[];
  evidence_ref?: string;
  evidence?: CampaignProvenanceValue;
  provenance?: CampaignProvenanceValue;
  provenance_ids?: CampaignProvenanceItem[];
  source?: string;
  ref?: string;
  [key: string]: unknown;
}

export interface CampaignBudget {
  id?: string;
  ts?: string;
  timestamp?: string;
  budget_steps?: number | null;
  budget_total?: number | null;
  spent?: number | null;
  budget_spent?: number | null;
  budget_left?: number | null;
  evidence_id?: string;
  evidence_ref?: string;
  evidence?: CampaignProvenanceValue;
  provenance?: CampaignProvenanceValue;
  provenance_ids?: CampaignProvenanceItem[];
  source?: string;
  ref?: string;
  [key: string]: unknown;
}

export interface CampaignSnapshot {
  state?: CampaignState | null;
  events?: CampaignEvent[] | null;
  gates?: CampaignGate[] | null;
  evidence?: CampaignEvidence[] | null;
  budget?: CampaignBudget | null;
}

export interface CampaignTimelineEntry {
  /** Stable row id: `${kind}:${source id || content-derived id}`. */
  id: string;
  /** Source timestamp, or "unknown" when the record has none. */
  ts: string;
  kind: CampaignTimelineKind;
  label: string;
  status: string;
  /** Snapshot budget_steps (0 preserved), or null when unknown. */
  budget_steps: number | null;
  /** Derived remaining steps, 0 for explicit budget_steps=0, null when unknown. */
  budget_left: number | null;
  /** Primary evidence/provenance reference, or "unknown". */
  evidence_ref: string;
  /** Every provenance id retained from the source record, verbatim. */
  provenance_ids: string[];
}

const RECORD_TS_FIELDS = ["ts", "timestamp", "at", "time", "updated_at", "updated", "created_at", "created"];
/**
 * Provenance keys read from a source record, in priority order: the first
 * explicit reference found becomes the row's evidence_ref. Only these keys are
 * consulted, so arbitrary record fields are never mistaken for provenance.
 */
const PROVENANCE_FIELDS = [
  "evidence_ref",
  "evidence_id",
  "evidence_ids",
  "evidence",
  "provenance_ids",
  "provenance",
  "source",
  "ref",
  "evidence_refs",
  "provenance_ref",
  "provenance_refs",
  "source_id",
  "source_ref",
  "refs",
  "references",
  "trace_id",
  "artifact",
  "artifacts",
  "proof",
] as const;

/** Status alias keys scanned, in priority order, for each record kind. */
const STATE_STATUS_FIELDS = ["status", "state", "phase"] as const;
const EVENT_STATUS_FIELDS = ["status", "outcome", "result", "phase"] as const;
const GATE_STATUS_FIELDS = ["status", "state", "result", "verdict", "phase"] as const;
const EVIDENCE_STATUS_FIELDS = ["status", "verification", "verdict", "state", "phase"] as const;

/** Object members read as a provenance reference id, in order. */
const PROVENANCE_OBJECT_FIELDS = ["id", "ref", "@id", "evidence_id", "evidence_ref"] as const;

/** ISO-8601 shapes, with an optional time part and an optional explicit zone. */
const ISO_TIMESTAMP =
  /^(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{2}):(\d{2})(?::(\d{2})(?:\.(\d+))?)?)?(Z|[+-]\d{2}:?\d{2})?$/;

interface BudgetProjection {
  total: number | null;
  left: number | null;
  status: string;
  label: string;
  evidenceRef: string;
  provenanceIds: string[];
  ts: string;
  id: string;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function str(value: unknown): string {
  return typeof value === "string" ? value.trim() : "";
}

function lower(value: unknown): string {
  return str(value).toLowerCase();
}

function firstString(...values: unknown[]): string {
  for (const value of values) {
    const s = str(value);
    if (s) return s;
  }
  return "";
}

function finiteNumber(value: unknown): number | null {
  if (typeof value === "number" && Number.isFinite(value)) return value;
  if (typeof value === "string" && value.trim() !== "") {
    const n = Number(value);
    if (Number.isFinite(n)) return n;
  }
  return null;
}

function tsValue(value: unknown): string {
  if (typeof value === "number" && Number.isFinite(value) && value > 0) {
    const ms = value < 1e12 ? value * 1000 : value;
    const date = new Date(ms);
    if (!Number.isNaN(date.getTime())) return date.toISOString();
  }
  return str(value);
}

function pickTimestamp(record: Record<string, unknown>): string {
  for (const field of RECORD_TS_FIELDS) {
    const value = tsValue(record[field]);
    if (value) return value;
  }
  return CAMPAIGN_TIMELINE_UNKNOWN;
}

function provenanceToken(value: unknown): string {
  if (typeof value === "string") return value.trim() === "" ? "" : value;
  if (typeof value === "number") return Number.isFinite(value) ? String(value) : "";
  if (!isRecord(value)) return "";
  for (const key of PROVENANCE_OBJECT_FIELDS) {
    const member = value[key];
    if (typeof member === "string") {
      if (member.trim() !== "") return member;
    } else if (typeof member === "number" && Number.isFinite(member)) {
      return String(member);
    }
  }
  return "";
}

function collectRefs(record: Record<string, unknown>): string[] {
  const refs: string[] = [];
  const add = (value: unknown) => {
    const token = provenanceToken(value);
    if (token && !refs.includes(token)) refs.push(token);
  };
  for (const field of PROVENANCE_FIELDS) {
    const value = record[field];
    if (Array.isArray(value)) {
      for (const item of value) add(item);
    } else {
      add(value);
    }
  }
  return refs;
}

/**
 * Evidence refs come only from explicit evidence/provenance fields. The
 * record's own id is provenance, never an evidence_ref.
 */
function rowRefs(
  record: Record<string, unknown>,
  ownId: string,
): { evidenceRef: string; provenanceIds: string[] } {
  const explicit = collectRefs(record);
  const evidenceRef = explicit[0] ?? CAMPAIGN_TIMELINE_UNKNOWN;
  const provenanceIds: string[] = [];
  const add = (value: string) => {
    if (value && value !== CAMPAIGN_TIMELINE_UNKNOWN && !provenanceIds.includes(value)) {
      provenanceIds.push(value);
    }
  };
  for (const ref of explicit) add(ref);
  add(ownId);
  return { evidenceRef, provenanceIds };
}

function flag(value: unknown): boolean {
  if (value === true || value === 1) return true;
  if (typeof value === "string") {
    const normalized = value.trim().toLowerCase();
    return normalized === "true" || normalized === "1";
  }
  return false;
}

function statusAliases(record: Record<string, unknown>, fields: readonly string[]): string[] {
  const statuses: string[] = [];
  for (const field of fields) {
    const value = lower(record[field]);
    if (value) statuses.push(value);
  }
  return statuses;
}

/**
 * blocked / uncertain are terminal across every status alias and flag.
 * blocked outranks uncertain regardless of which alias carried it.
 */
function conflictStatus(statuses: string[], record: Record<string, unknown>): string | null {
  if (statuses.includes("blocked") || flag(record.blocked)) return "blocked";
  if (statuses.includes("uncertain") || flag(record.uncertain)) return "uncertain";
  return null;
}

function normalizeStateStatus(state: CampaignState): string {
  const record = state as Record<string, unknown>;
  const statuses = statusAliases(record, STATE_STATUS_FIELDS);
  const raw = statuses[0] ?? "";
  const forced = conflictStatus(statuses, record);
  if (forced) return forced;
  return raw || CAMPAIGN_TIMELINE_UNKNOWN;
}

function normalizeEventStatus(event: CampaignEvent): string {
  const record = event as Record<string, unknown>;
  const statuses = statusAliases(record, EVENT_STATUS_FIELDS);
  const raw = statuses[0] ?? "";
  const forced = conflictStatus(statuses, record);
  if (forced) return forced;
  return raw || CAMPAIGN_TIMELINE_UNKNOWN;
}

function normalizeGateStatus(gate: CampaignGate): string {
  const record = gate as Record<string, unknown>;
  const statuses = statusAliases(record, GATE_STATUS_FIELDS);
  const raw = statuses[0] ?? "";
  const forced = conflictStatus(statuses, record);
  if (forced) return forced;
  const pass =
    gate.pass === true || gate.passed === true
      ? true
      : gate.pass === false || gate.passed === false
        ? false
        : null;
  if (raw === "verified" && pass === false) return "failed";
  if (raw === "passed" && pass === false) return "failed";
  if (raw) return raw;
  if (pass === true) return "passed";
  if (pass === false) return "failed";
  return CAMPAIGN_TIMELINE_UNKNOWN;
}

function normalizeEvidenceStatus(evidence: CampaignEvidence): string {
  const record = evidence as Record<string, unknown>;
  const statuses = statusAliases(record, EVIDENCE_STATUS_FIELDS);
  const raw = statuses[0] ?? "";
  const forced = conflictStatus(statuses, record);
  if (forced) return forced;
  if (raw === "verified") return evidence.verified === false ? "unverified" : "verified";
  if (raw) return raw;
  if (evidence.verified === true) return "verified";
  if (evidence.verified === false) return "unverified";
  return CAMPAIGN_TIMELINE_UNKNOWN;
}

function projectBudget(budget: CampaignBudget | null | undefined): BudgetProjection | null {
  if (!isRecord(budget)) return null;
  const record = budget as Record<string, unknown>;
  const rawSteps = record.budget_steps;
  const hasStepsField = rawSteps !== undefined && rawSteps !== null;
  const stepsNumber = hasStepsField ? finiteNumber(rawSteps) : null;
  const fallbackNumber = hasStepsField ? null : finiteNumber(record.budget_total);
  const candidateTotal = stepsNumber !== null ? stepsNumber : fallbackNumber;
  // A negative total is invalid input: unknown/null, never clamped to 0
  // (which would otherwise masquerade as an explicit budget_steps=0).
  const total = candidateTotal !== null && candidateTotal >= 0 ? candidateTotal : null;
  const spentCandidate = finiteNumber(record.spent) ?? finiteNumber(record.budget_spent);
  const spent = spentCandidate !== null && spentCandidate >= 0 ? spentCandidate : null;

  let left: number | null = null;
  let status = CAMPAIGN_TIMELINE_UNKNOWN;
  if (total === null) {
    status = CAMPAIGN_TIMELINE_UNKNOWN;
  } else if (total === 0) {
    // Explicit budget_steps=0 means "no step budget", not an exhausted budget.
    left = 0;
    status = "unbounded";
  } else if (spent === null) {
    left = null;
    status = CAMPAIGN_TIMELINE_UNKNOWN;
  } else {
    left = Math.max(0, total - spent);
    status = left <= 0 ? "exhausted" : "remaining";
  }

  const ownId = str(budget.id);
  const { evidenceRef, provenanceIds } = rowRefs(record, ownId);

  return {
    total,
    left,
    status,
    label: total === null || left === null ? CAMPAIGN_TIMELINE_UNKNOWN : `${left}/${total}`,
    evidenceRef,
    provenanceIds,
    ts: pickTimestamp(record),
    id: `budget:${ownId || "current"}`,
  };
}

function makeRowId(
  kind: CampaignTimelineKind,
  rawId: string,
  ts: string,
  label: string,
  status: string,
  evidenceRef: string,
): string {
  // Content-derived ids keep rows stable when the source record has no id.
  const stable = rawId || `${ts}|${label}|${status}|${evidenceRef}`;
  return `${kind}:${stable}`;
}

function compareStrings(a: string, b: string): number {
  if (a < b) return -1;
  if (a > b) return 1;
  return 0;
}

/**
 * Sort key in epoch milliseconds. A timestamp without an explicit zone is read
 * as UTC (never host-local time) so ordering is host-timezone independent.
 * Unparseable timestamps return null and sort after every valid timestamp.
 */
function tsSortKey(ts: string): number | null {
  if (!ts || ts === CAMPAIGN_TIMELINE_UNKNOWN) return null;
  const match = ISO_TIMESTAMP.exec(ts);
  if (!match) return null;
  const hasTime = match[4] !== undefined;
  const hasZone = match[8] !== undefined;
  let normalized = ts.replace(" ", "T");
  if (!hasZone) normalized = hasTime ? `${normalized}Z` : `${normalized}T00:00:00Z`;
  const ms = Date.parse(normalized);
  return Number.isFinite(ms) ? ms : null;
}

function compareEntries(a: CampaignTimelineEntry, b: CampaignTimelineEntry): number {
  const aMs = tsSortKey(a.ts);
  const bMs = tsSortKey(b.ts);
  if (aMs !== null && bMs !== null) {
    if (aMs !== bMs) return aMs - bMs;
  } else if (aMs !== null) {
    return -1;
  } else if (bMs !== null) {
    return 1;
  } else {
    const tsCompare = compareStrings(a.ts, b.ts);
    if (tsCompare !== 0) return tsCompare;
  }
  const idCompare = compareStrings(a.id, b.id);
  if (idCompare !== 0) return idCompare;
  const kindCompare = compareStrings(a.kind, b.kind);
  if (kindCompare !== 0) return kindCompare;
  const statusCompare = compareStrings(a.status, b.status);
  if (statusCompare !== 0) return statusCompare;
  const labelCompare = compareStrings(a.label, b.label);
  if (labelCompare !== 0) return labelCompare;
  const refCompare = compareStrings(a.evidence_ref, b.evidence_ref);
  if (refCompare !== 0) return refCompare;
  const provenanceCompare = compareStrings(a.provenance_ids.join("\u0000"), b.provenance_ids.join("\u0000"));
  if (provenanceCompare !== 0) return provenanceCompare;
  const stepsCompare = (a.budget_steps ?? -1) - (b.budget_steps ?? -1);
  if (stepsCompare !== 0) return stepsCompare;
  const leftCompare = (a.budget_left ?? -1) - (b.budget_left ?? -1);
  if (leftCompare !== 0) return leftCompare;
  // Same instant spelled differently (e.g. ...:00Z vs ...:00.000Z) ties on the
  // parsed ms; the raw timestamp string breaks it so input order never leaks.
  return compareStrings(a.ts, b.ts);
}

/**
 * Project a Maixu campaign snapshot into a deterministic timeline.
 * Returns an empty array when the snapshot carries no state/events/gates/
 * evidence/budget records at all (the UI renders its empty state).
 */
export function buildCampaignTimeline(snapshot: CampaignSnapshot): CampaignTimelineEntry[] {
  if (!snapshot || typeof snapshot !== "object") return [];
  const state = isRecord(snapshot.state) ? snapshot.state : null;
  const events = Array.isArray(snapshot.events) ? snapshot.events.filter(isRecord) : [];
  const gates = Array.isArray(snapshot.gates) ? snapshot.gates.filter(isRecord) : [];
  const evidence = Array.isArray(snapshot.evidence) ? snapshot.evidence.filter(isRecord) : [];
  const budget = projectBudget(snapshot.budget);

  const budgetSteps = budget ? budget.total : null;
  const budgetLeft = budget ? budget.left : null;
  const entries: CampaignTimelineEntry[] = [];

  if (state) {
    const record = state as Record<string, unknown>;
    const status = normalizeStateStatus(state);
    const label =
      firstString(state.label, state.summary, state.name, state.title, state.phase, state.status) ||
      CAMPAIGN_TIMELINE_UNKNOWN;
    const ts = pickTimestamp(record);
    const ownId = str(state.id);
    const { evidenceRef, provenanceIds } = rowRefs(record, ownId);
    entries.push({
      id: `state:${ownId || "current"}`,
      ts,
      kind: "state",
      label,
      status,
      budget_steps: budgetSteps,
      budget_left: budgetLeft,
      evidence_ref: evidenceRef,
      provenance_ids: provenanceIds,
    });
  }

  for (const event of events) {
    const record = event as Record<string, unknown>;
    const status = normalizeEventStatus(event);
    const label =
      firstString(event.detail, event.label, event.title, event.message, event.type, event.event, event.kind) ||
      CAMPAIGN_TIMELINE_UNKNOWN;
    const ts = pickTimestamp(record);
    const ownId = str(event.id);
    const { evidenceRef, provenanceIds } = rowRefs(record, ownId);
    entries.push({
      id: makeRowId("event", ownId, ts, label, status, evidenceRef),
      ts,
      kind: "event",
      label,
      status,
      budget_steps: budgetSteps,
      budget_left: budgetLeft,
      evidence_ref: evidenceRef,
      provenance_ids: provenanceIds,
    });
  }

  for (const gate of gates) {
    const record = gate as Record<string, unknown>;
    const status = normalizeGateStatus(gate);
    const label =
      firstString(gate.name, gate.label, gate.gate, gate.detail, gate.reason) || CAMPAIGN_TIMELINE_UNKNOWN;
    const ts = pickTimestamp(record);
    const ownId = str(gate.id);
    const { evidenceRef, provenanceIds } = rowRefs(record, ownId);
    entries.push({
      id: makeRowId("gate", ownId, ts, label, status, evidenceRef),
      ts,
      kind: "gate",
      label,
      status,
      budget_steps: budgetSteps,
      budget_left: budgetLeft,
      evidence_ref: evidenceRef,
      provenance_ids: provenanceIds,
    });
  }

  for (const item of evidence) {
    const record = item as Record<string, unknown>;
    const status = normalizeEvidenceStatus(item);
    const ownId = str(item.id);
    const label =
      firstString(item.title, item.label, item.name, item.detail, item.kind, item.type) ||
      ownId ||
      CAMPAIGN_TIMELINE_UNKNOWN;
    const ts = pickTimestamp(record);
    const { evidenceRef, provenanceIds } = rowRefs(record, ownId);
    entries.push({
      id: makeRowId("evidence", ownId, ts, label, status, evidenceRef),
      ts,
      kind: "evidence",
      label,
      status,
      budget_steps: budgetSteps,
      budget_left: budgetLeft,
      evidence_ref: evidenceRef,
      provenance_ids: provenanceIds,
    });
  }

  if (budget) {
    entries.push({
      id: budget.id,
      ts: budget.ts,
      kind: "budget",
      label: budget.label,
      status: budget.status,
      budget_steps: budget.total,
      budget_left: budget.left,
      evidence_ref: budget.evidenceRef,
      provenance_ids: budget.provenanceIds,
    });
  }

  return entries.sort(compareEntries);
}