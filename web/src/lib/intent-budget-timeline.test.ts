import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { describe, expect, it } from "vitest";

import {
  INTENT_TIMELINE_KINDS,
  type IntentBudgetTimelineInput,
  buildIntentBudgetTimeline,
  deriveIntentBudget,
  deriveIntentBudgetProvenance,
} from "./intent-budget-timeline";
import type {
  SapperBlocked,
  SapperConvergence,
  SapperFact,
  SapperIntent,
  SapperMetrics,
  SapperPolicy,
  SapperState,
  SapperTrace,
} from "./types";

const DEFAULT_POLICY: SapperPolicy = {
  max_strikes: 3,
  family_ban_rounds: 1,
  coverage_n: 4,
  budget_steps: 80,
  budget_cost: 0,
  max_intents_per_round: 3,
  require_commitment: true,
  stall_threshold: 8,
  require_scope_check: true,
};

const EMPTY_METRICS: SapperMetrics = {
  steps: 0,
  facts: 0,
  intents: 0,
  admitted: 0,
  denied: 0,
  novel_facts: 0,
  duplicate_facts: 0,
  no_progress: 0,
  false_claims: 0,
  verify_calls: 0,
  verify_passed: 0,
  restarts: 0,
  family_bans: 0,
  novelty_rate: 0,
  duplicate_rate: 0,
  stall_rate: 0,
  false_claim_rate: 0,
  verify_pass_rate: 0,
  commitment_rate: 0,
  facts_per_intent: 0,
  health: 100,
  frontier_ready: 0,
  frontier_blocked: 0,
  coverage_n: 4,
};

const EMPTY_CONVERGENCE: SapperConvergence = {
  converged: false,
  frontier_empty: true,
  running: 0,
  budget_spent: 0,
  budget_total: 80,
  budget_left: 80,
  coverage_n: 4,
  coverage: {},
  reason: "",
};

function baseState(overrides: Partial<SapperState> = {}): SapperState {
  return {
    scope: "test",
    mode: "shadow",
    paused: false,
    graph: { facts: [], intents: [], nodes: [], edges: [] },
    frontier: { ready: [], blocked: [], banned_families: [], limit: 100 },
    metrics: { ...EMPTY_METRICS },
    convergence: { ...EMPTY_CONVERGENCE },
    guard: { bans: {}, banned_list: [], stalled: [], restarts: 0, stall_streak: 0 },
    trace: [],
    denied: [],
    families: [],
    policy: { ...DEFAULT_POLICY },
    ...overrides,
  };
}

// Build the same SapperState shape the server returns from a persisted sidecar
// snapshot (data/sapper/<task>.json), so the test exercises real repository data
// rather than an invented fixture.
function stateFromSidecar(name: string): SapperState {
  const raw = JSON.parse(readFileSync(resolve(process.cwd(), `../data/sapper/${name}`), "utf8")) as {
    scope?: string;
    facts?: Record<string, SapperFact>;
    intents?: Record<string, SapperIntent>;
    order?: string[];
    trace?: SapperTrace[];
    policy?: SapperPolicy;
    step?: number;
    counters?: Record<string, unknown>;
  };
  const facts = Object.values(raw.facts ?? {});
  const intents = (raw.order ?? []).map((id) => raw.intents?.[id]).filter(Boolean) as SapperIntent[];
  const trace = raw.trace ?? [];
  const policy = { ...DEFAULT_POLICY, ...(raw.policy ?? {}) };
  const steps = Number(raw.step ?? 0);
  const budgetTotal = Number(policy.budget_steps ?? 0);
  const budgetLeft = budgetTotal > 0 ? Math.max(0, budgetTotal - steps) : 0;
  const denied = trace.filter((t) => t.event === "deny");
  return baseState({
    scope: raw.scope ?? name,
    graph: { facts, intents, nodes: [], edges: [] },
    metrics: {
      ...EMPTY_METRICS,
      steps,
      facts: facts.length,
      intents: intents.length,
      denied: denied.length,
      verify_calls: trace.filter((t) => t.event === "verify").length,
      verify_passed: trace.filter((t) => t.event === "verify" && t.code === "pass").length,
    },
    convergence: {
      ...EMPTY_CONVERGENCE,
      budget_spent: steps,
      budget_total: budgetTotal,
      budget_left: budgetLeft,
    },
    policy,
    trace,
    denied,
  });
}

function fact(id = "f1", ts = "2026-12-04T06:00:00Z"): SapperFact {
  return { id, kind: "note", title: "真实事实", verified: true, novel: true, hash: `hash-${id}`, ts };
}

function blockedIntent(overrides: Partial<SapperIntent> = {}): SapperIntent {
  return {
    id: "i900",
    desc: "尝试用缺失前置事实的前端接口做未授权访问",
    family: "web",
    gain: 5,
    cost: 1,
    state: "frontier",
    strikes: 0,
    pre: ["f404"],
    created: "2026-12-04T06:11:21Z",
    updated: "2026-12-04T06:12:00Z",
    ...overrides,
  };
}

describe("deriveIntentBudget", () => {
  it("derives budget_left from policy budget_steps and metrics steps", () => {
    const state = baseState({
      policy: { ...DEFAULT_POLICY, budget_steps: 10 },
      metrics: { ...EMPTY_METRICS, steps: 3 },
      convergence: { ...EMPTY_CONVERGENCE, budget_total: 10, budget_spent: 3, budget_left: 999 },
    });

    expect(deriveIntentBudget({ snapshot: state, metrics: state.metrics })).toEqual({
      budget_total: 10,
      budget_spent: 3,
      budget_left: 7,
    });
  });

  it("treats budget_steps=0 as no step budget (budget_left=0, no negative/NaN)", () => {
    const state = baseState({
      policy: { ...DEFAULT_POLICY, budget_steps: 0 },
      metrics: { ...EMPTY_METRICS, steps: 7 },
      // 显式 budget_steps=0 必须胜出，即使 convergence 里留着陈旧值。
      convergence: { ...EMPTY_CONVERGENCE, budget_total: 80, budget_spent: 7, budget_left: 73 },
    });

    expect(deriveIntentBudgetProvenance({ snapshot: state, metrics: state.metrics })).toBe("policy");
    expect(deriveIntentBudget({ snapshot: state, metrics: state.metrics })).toEqual({
      budget_total: 0,
      budget_spent: 7,
      budget_left: 0,
    });
  });

  it("clamps exhausted budgets at zero", () => {
    const state = baseState({
      policy: { ...DEFAULT_POLICY, budget_steps: 5 },
      metrics: { ...EMPTY_METRICS, steps: 9 },
    });

    expect(deriveIntentBudget({ snapshot: state, metrics: state.metrics }).budget_left).toBe(0);
  });

  it("falls back to convergence when policy is missing", () => {
    const state = baseState({
      metrics: { ...EMPTY_METRICS, steps: 4 },
      convergence: { ...EMPTY_CONVERGENCE, budget_total: 80, budget_spent: 4, budget_left: 76 },
    });
    const { policy: _gone, ...withoutPolicy } = state;
    const input = { snapshot: withoutPolicy, metrics: state.metrics };

    expect(deriveIntentBudgetProvenance(input)).toBe("convergence");
    expect(deriveIntentBudget(input)).toEqual({ budget_total: 80, budget_spent: 4, budget_left: 76 });
    // normalizeState 会保留 policy 对象但不再注入 budget_steps=0；同样必须走 convergence 回退。
    const partialPolicy = { ...state, policy: { stall_threshold: 0, max_strikes: 3 } };
    expect(deriveIntentBudgetProvenance({ snapshot: partialPolicy, metrics: state.metrics })).toBe("convergence");
    expect(deriveIntentBudget({ snapshot: partialPolicy, metrics: state.metrics }).budget_left).toBe(76);

    const entries = buildIntentBudgetTimeline({
      ...input,
      activity: [{ ts: "2026-12-04T06:00:05Z", epoch: 0, step: 1, event: "observe", detail: "仍靠 convergence" }],
    });
    const budget = entries.find((entry) => entry.kind === "budget");
    expect(budget?.status).toBe("remaining");
    expect(budget?.budget_left).toBe(76);
    expect(budget?.evidence_ref).toBe("convergence:budget_total");
  });

  it("marks no-sidecar / missing-policy snapshots as untracked instead of 80/80", () => {
    // 服务端投影给没有 sidecar 的任务时会附默认 policy=80，但没有已跟踪预算流水。
    const noSidecar = baseState({
      graph: { facts: [fact()], intents: [], nodes: [], edges: [] },
      has_sidecar: false,
      policy: { ...DEFAULT_POLICY, budget_steps: 80 },
      metrics: { ...EMPTY_METRICS, steps: 0 },
      convergence: { ...EMPTY_CONVERGENCE, budget_total: 80, budget_spent: 0, budget_left: 80 },
    });
    const noSidecarEntries = buildIntentBudgetTimeline({
      snapshot: noSidecar,
      activity: [],
      metrics: noSidecar.metrics,
    });
    const noSidecarBudget = noSidecarEntries.find((entry) => entry.kind === "budget");
    expect(deriveIntentBudgetProvenance({ snapshot: noSidecar, metrics: noSidecar.metrics })).toBe("untracked");
    expect(noSidecarBudget?.status).toBe("untracked");
    expect(noSidecarBudget?.budget_left).toBe(0);
    expect(noSidecarBudget?.label).toBe("-");
    expect(noSidecarBudget?.evidence_ref).toBe("sidecar:absent");
    expect(noSidecarEntries.at(-1)?.kind).toBe("budget");

    // 没有 policy 也没有可用 convergence：不得假装有预算。
    const noPolicy = {
      graph: { facts: [fact("f2")], intents: [] },
      frontier: { ready: [], blocked: [], banned_families: [], limit: 100 },
    };
    const noPolicyEntries = buildIntentBudgetTimeline({ snapshot: noPolicy as unknown as SapperState });
    const noPolicyBudget = noPolicyEntries.find((entry) => entry.kind === "budget");
    expect(noPolicyBudget?.status).toBe("untracked");
    expect(noPolicyBudget?.budget_left).toBe(0);
    expect(noPolicyBudget?.evidence_ref).toBe("budget:untracked");
  });

  it("puts empty-ts guard rows before the budget summary and pins budget last", () => {
    const state = baseState({
      graph: { facts: [fact()], intents: [], nodes: [], edges: [] },
      guard: { bans: {}, banned_list: ["web", "auth"], stalled: [], restarts: 0, stall_streak: 0 },
      policy: { ...DEFAULT_POLICY, budget_steps: 10 },
      metrics: { ...EMPTY_METRICS, steps: 2 },
      convergence: { ...EMPTY_CONVERGENCE, budget_total: 10, budget_spent: 2, budget_left: 8 },
      trace: [],
    });

    const entries = buildIntentBudgetTimeline({ snapshot: state, activity: [], metrics: state.metrics });
    const guardEntries = entries.filter((entry) => entry.evidence_ref.startsWith("guard:ban:"));
    const budgetIndex = entries.findIndex((entry) => entry.kind === "budget");

    expect(guardEntries.map((entry) => entry.evidence_ref)).toEqual(["guard:ban:auth", "guard:ban:web"]);
    expect(guardEntries.map((entry) => entry.label)).toEqual(["auth", "web"]);
    expect(entries[0]?.evidence_ref).toBe("guard:ban:auth");
    for (const guard of guardEntries) {
      expect(entries.indexOf(guard)).toBeLessThan(budgetIndex);
    }
    expect(budgetIndex).toBe(entries.length - 1);
    expect(entries[budgetIndex]?.label).toBe("8/10");
    expect(entries[budgetIndex]?.status).toBe("remaining");
  });
});

describe("buildIntentBudgetTimeline", () => {
  it("returns an empty list for an empty snapshot", () => {
    const state = baseState({
      policy: { ...DEFAULT_POLICY, budget_steps: 0 },
      metrics: { ...EMPTY_METRICS },
      convergence: { ...EMPTY_CONVERGENCE, budget_total: 0, budget_left: 0 },
    });

    expect(buildIntentBudgetTimeline({ snapshot: state, activity: state.trace, metrics: state.metrics })).toEqual([]);
  });

  it("maps existing sidecar snapshot fixtures to non-empty events with derived budget_left", () => {
    const one = stateFromSidecar("1.json");
    const eleven = stateFromSidecar("11.json");

    const entriesOne = buildIntentBudgetTimeline({ snapshot: one, activity: one.trace, metrics: one.metrics });
    const entriesEleven = buildIntentBudgetTimeline({
      snapshot: eleven,
      activity: eleven.trace,
      metrics: eleven.metrics,
    });

    expect(entriesOne.length).toBeGreaterThan(0);
    expect(entriesEleven.length).toBeGreaterThan(0);
    for (const entry of entriesOne) {
      expect(Object.keys(entry).sort()).toEqual(
        ["budget_left", "evidence_ref", "kind", "label", "status", "ts"].sort(),
      );
      expect(INTENT_TIMELINE_KINDS).toContain(entry.kind);
      expect(typeof entry.ts).toBe("string");
      expect(entry.label.length).toBeGreaterThan(0);
      expect(entry.status.length).toBeGreaterThan(0);
      expect(Number.isFinite(entry.budget_left)).toBe(true);
      expect(entry.budget_left).toBeGreaterThanOrEqual(0);
      expect(entry.evidence_ref.length).toBeGreaterThan(0);
    }
    // data/sapper/1.json: step=6, budget_steps=80 => current budget_left=74.
    const budgetOne = entriesOne.find((entry) => entry.kind === "budget");
    expect(budgetOne).toBeDefined();
    expect(budgetOne?.budget_left).toBe(74);
    expect(budgetOne?.evidence_ref).toBe("policy:budget_steps");
    // data/sapper/11.json: step=1, budget_steps=80 => current budget_left=79.
    expect(entriesEleven.find((entry) => entry.kind === "budget")?.budget_left).toBe(79);
    expect(entriesOne.length).not.toBe(entriesEleven.length);

    // Real IDs/details from the snapshot must reach the projection.
    expect(
      entriesOne.some((entry) => entry.kind === "intent" && entry.evidence_ref === "intent:i5" && entry.status === "abandoned"),
    ).toBe(true);
    expect(entriesOne.some((entry) => entry.kind === "fact" && entry.evidence_ref === "fact:f001")).toBe(true);
    expect(
      entriesOne.some(
        (entry) =>
          entry.kind === "verification" &&
          entry.evidence_ref.startsWith("trace:verify:i7") &&
          entry.status === "passed",
      ),
    ).toBe(true);
    expect(
      entriesOne.some(
        (entry) =>
          entry.kind === "decision" &&
          entry.status === "denied" &&
          entry.evidence_ref.includes("family_banned"),
      ),
    ).toBe(true);
  });

  it("sorts events stably by timestamp, then step, independent of input order", () => {
    const intents: SapperIntent[] = [
      {
        id: "i1",
        desc: "先做 A",
        family: "recon",
        gain: 1,
        cost: 1,
        state: "frontier",
        strikes: 0,
        created: "2026-12-04T06:00:00Z",
      },
      {
        id: "i2",
        desc: "再做 B",
        family: "recon",
        gain: 1,
        cost: 1,
        state: "running",
        strikes: 0,
        created: "2026-12-04T06:00:00Z",
      },
    ];
    const trace: SapperTrace[] = [
      { ts: "2026-12-04T06:00:05Z", epoch: 0, step: 2, event: "observe", intent: "i2", code: "success", detail: "step2 success" },
      { ts: "2026-12-04T06:00:02Z", epoch: 0, step: 1, event: "observe", intent: "i1", code: "failure", detail: "step1 failure" },
      { ts: "2026-12-04T06:00:02Z", epoch: 0, step: 1, event: "verify", intent: "i1", code: "fail", detail: "step1 verify" },
    ];
    const state = baseState({
      graph: { facts: [], intents, nodes: [], edges: [] },
      trace,
      metrics: { ...EMPTY_METRICS, steps: 2 },
      convergence: { ...EMPTY_CONVERGENCE, budget_total: 10, budget_spent: 2, budget_left: 8 },
      policy: { ...DEFAULT_POLICY, budget_steps: 10 },
    });
    const input: IntentBudgetTimelineInput = { snapshot: state, activity: trace, metrics: state.metrics };

    const first = buildIntentBudgetTimeline(input);
    const second = buildIntentBudgetTimeline(input);

    expect(second).toEqual(first);
    const traceEntries = first.filter((entry) => entry.evidence_ref.startsWith("trace:"));
    expect(traceEntries.map((entry) => entry.evidence_ref.split(":")[1])).toEqual(["observe", "verify", "observe"]);
    // Shuffling the activity array does not change timestamp/step order.
    const shuffled = buildIntentBudgetTimeline({ ...input, activity: [...trace].reverse() });
    const shuffledTrace = shuffled.filter((entry) => entry.evidence_ref.startsWith("trace:"));
    expect(shuffledTrace.map((entry) => entry.evidence_ref.split(":")[1])).toEqual(["observe", "verify", "observe"]);
    // Derived per-event budget: step 1 => 9, step 2 => 8.
    expect(traceEntries[0].budget_left).toBe(9);
    expect(traceEntries[2].budget_left).toBe(8);
    expect(first.at(-1)?.kind).toBe("budget");
    expect(first.at(-1)?.budget_left).toBe(8);
  });

  it("emits blocked frontier entries as decisions with real intent evidence", () => {
    const intent = blockedIntent();
    const blocked: SapperBlocked = { intent, missing: ["f404"], reason: "前置事实未满足" };
    const state = baseState({
      graph: { facts: [], intents: [intent], nodes: [], edges: [] },
      frontier: { ready: [], blocked: [blocked], banned_families: [], limit: 100 },
      policy: { ...DEFAULT_POLICY, budget_steps: 12 },
      metrics: { ...EMPTY_METRICS, steps: 4 },
      convergence: { ...EMPTY_CONVERGENCE, budget_total: 12, budget_spent: 4, budget_left: 8 },
    });

    const entries = buildIntentBudgetTimeline({ snapshot: state, activity: [], metrics: state.metrics });
    const blockedEntry = entries.find((entry) => entry.status === "blocked");

    expect(blockedEntry).toBeDefined();
    expect(blockedEntry?.kind).toBe("decision");
    expect(blockedEntry?.label).toContain(intent.desc);
    expect(blockedEntry?.label).toContain("f404");
    expect(blockedEntry?.evidence_ref).toBe("intent:i900");
    expect(blockedEntry?.budget_left).toBe(8);
    expect(entries.find((entry) => entry.kind === "budget")?.budget_left).toBe(8);
  });

  it("keeps denied traces even when the tail trace list was truncated", () => {
    const deny: SapperTrace = {
      ts: "2026-12-04T06:30:00Z",
      epoch: 0,
      step: 3,
      event: "deny",
      code: "pre_unsatisfied",
      detail: "前置事实不存在：f999",
    };
    const state = baseState({
      trace: [],
      denied: [deny],
      policy: { ...DEFAULT_POLICY, budget_steps: 20 },
      metrics: { ...EMPTY_METRICS, steps: 3, denied: 1 },
      convergence: { ...EMPTY_CONVERGENCE, budget_total: 20, budget_spent: 3, budget_left: 17 },
    });

    const entries = buildIntentBudgetTimeline({ snapshot: state, activity: [], metrics: state.metrics });
    const deniedEntry = entries.find((entry) => entry.kind === "decision");

    expect(deniedEntry).toBeDefined();
    expect(deniedEntry?.status).toBe("denied");
    expect(deniedEntry?.label).toBe(deny.detail);
    expect(deniedEntry?.evidence_ref).toContain("trace:deny");
    expect(deniedEntry?.evidence_ref).toContain("pre_unsatisfied");
    expect(deniedEntry?.budget_left).toBe(17);
  });

  it("never hardcodes budget when budget_steps is 0 or exhausted", () => {
    const trace: SapperTrace[] = [
      { ts: "2026-12-04T07:00:00Z", epoch: 0, step: 1, event: "observe", intent: "i0", code: "blocked", detail: "被拦截" },
    ];
    const zeroBudget = baseState({
      trace,
      policy: { ...DEFAULT_POLICY, budget_steps: 0 },
      metrics: { ...EMPTY_METRICS, steps: 1 },
      convergence: { ...EMPTY_CONVERGENCE, budget_total: 0, budget_spent: 1, budget_left: 0 },
    });
    const zeroEntries = buildIntentBudgetTimeline({ snapshot: zeroBudget, activity: trace, metrics: zeroBudget.metrics });
    expect(zeroEntries.length).toBeGreaterThan(0);
    expect(zeroEntries.every((entry) => entry.budget_left === 0)).toBe(true);
    expect(zeroEntries.find((entry) => entry.kind === "budget")?.status).toBe("unbounded");

    const exhausted = baseState({
      trace,
      policy: { ...DEFAULT_POLICY, budget_steps: 1 },
      metrics: { ...EMPTY_METRICS, steps: 3 },
      convergence: { ...EMPTY_CONVERGENCE, budget_total: 1, budget_spent: 3, budget_left: 0 },
    });
    const exhaustedEntries = buildIntentBudgetTimeline({
      snapshot: exhausted,
      activity: trace,
      metrics: exhausted.metrics,
    });
    expect(exhaustedEntries.every((entry) => entry.budget_left === 0)).toBe(true);
    expect(exhaustedEntries.find((entry) => entry.kind === "budget")?.status).toBe("exhausted");
  });

  it("whitelists unknown activity events as decision kinds", () => {
    const trace: SapperTrace[] = [
      { ts: "2026-12-04T08:00:00Z", epoch: 0, step: 1, event: "llm_suggests_shell", detail: "untrusted model output" },
    ];
    const state = baseState({
      trace,
      policy: { ...DEFAULT_POLICY, budget_steps: 5 },
      metrics: { ...EMPTY_METRICS, steps: 1 },
      convergence: { ...EMPTY_CONVERGENCE, budget_total: 5, budget_spent: 1, budget_left: 4 },
    });

    const entries = buildIntentBudgetTimeline({ snapshot: state, activity: trace, metrics: state.metrics });
    const entry = entries.find((item) => item.evidence_ref.includes("llm_suggests_shell"));

    expect(entry).toBeDefined();
    expect(entry?.kind).toBe("decision");
    expect(INTENT_TIMELINE_KINDS).toContain(entry?.kind);
  });

  it("is wired into the real task-running page and its panel reads snapshot activity/metrics", () => {
    const page = readFileSync(resolve(process.cwd(), "src/app/(main)/sapper/run/page.tsx"), "utf8");
    const panel = readFileSync(
      resolve(process.cwd(), "src/app/(main)/sapper/_components/intent-budget-timeline.tsx"),
      "utf8",
    );

    expect(page).toContain('from "../_components/intent-budget-timeline"');
    expect(page).toContain("<IntentBudgetTimelinePanel state={state} error={err} loading={loading} />");
    expect(page).toContain("api.sapperState");
    expect(page).not.toContain("budget_steps: 0");
    expect(panel).toContain("buildIntentBudgetTimeline({ snapshot: state, activity: state.trace, metrics: state.metrics })");
    expect(panel).toContain('data-testid="intent-budget-timeline"');
    expect(panel).toContain('t("timeline.title")');
    expect(panel).toContain('t("timeline.columns.evidenceRef")');
    expect(panel).not.toContain(">IntentBudgetTimeline<");
    expect(panel).not.toContain(">budget_left<");
  });
});