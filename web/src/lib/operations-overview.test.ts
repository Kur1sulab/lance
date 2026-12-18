import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { describe, expect, it } from "vitest";

import { buildIntentBudgetTimeline } from "./intent-budget-timeline";
import {
  OVERVIEW_RECENT_TASK_LIMIT,
  OVERVIEW_TIMELINE_LIMIT,
  buildOperationsOverview,
  pickCurrentTask,
  recentTasks,
  summarizeTasks,
  taskUpdatedAt,
} from "./operations-overview";
import type { SapperMetrics, SapperState, Task } from "./types";

function makeTask(overrides: Partial<Task> & { id: string; status: Task["status"] }): Task {
  return {
    description: "",
    goal: "",
    created_at: "2026-12-17T08:00:00Z",
    ...overrides,
  };
}

function makeMetrics(overrides: Partial<SapperMetrics> = {}): SapperMetrics {
  return {
    steps: 6,
    facts: 1,
    intents: 1,
    admitted: 1,
    denied: 0,
    novel_facts: 1,
    duplicate_facts: 0,
    no_progress: 0,
    false_claims: 0,
    verify_calls: 1,
    verify_passed: 1,
    restarts: 0,
    family_bans: 0,
    novelty_rate: 1,
    duplicate_rate: 0,
    stall_rate: 0,
    false_claim_rate: 0,
    verify_pass_rate: 1,
    commitment_rate: 1,
    facts_per_intent: 1,
    health: 90,
    frontier_ready: 0,
    frontier_blocked: 0,
    coverage_n: 4,
    ...overrides,
  };
}

function makeState(overrides: Partial<SapperState> = {}): SapperState {
  const base: SapperState = {
    scope: "task-1",
    mode: "shadow",
    paused: false,
    task_id: "task-1",
    task_name: "边界验证",
    graph: {
      facts: [
        {
          id: "f1",
          kind: "recon",
          title: "登录接口暴露",
          verified: true,
          novel: true,
          hash: "h1",
          ts: "2026-12-18T08:01:00Z",
        },
      ],
      intents: [
        {
          id: "i1",
          desc: "探测登录接口",
          family: "web",
          gain: 1,
          cost: 1,
          state: "running",
          strikes: 0,
          created: "2026-12-18T08:00:00Z",
          updated: "2026-12-18T08:02:00Z",
        },
      ],
      nodes: [],
      edges: [],
    },
    frontier: { ready: [], blocked: [], banned_families: [], limit: 100 },
    metrics: makeMetrics(),
    convergence: {
      converged: false,
      frontier_empty: false,
      running: 1,
      budget_spent: 6,
      budget_total: 80,
      budget_left: 74,
      coverage_n: 4,
      coverage: {},
      reason: "",
    },
    guard: { bans: {}, banned_list: [], stalled: [], restarts: 0, stall_streak: 0 },
    trace: [
      { ts: "2026-12-18T08:01:00Z", epoch: 1, step: 1, event: "admit", intent: "i1" },
      { ts: "2026-12-18T08:02:00Z", epoch: 1, step: 2, event: "verify", intent: "i1", code: "pass" },
    ],
    trace_total: 2,
    trace_truncated: false,
    has_sidecar: true,
    denied: [],
    families: [],
    policy: {
      max_strikes: 3,
      family_ban_rounds: 1,
      coverage_n: 4,
      budget_steps: 80,
      budget_cost: 0,
      max_intents_per_round: 3,
      require_commitment: true,
      stall_threshold: 8,
      require_scope_check: true,
    },
  };
  return { ...base, ...overrides };
}

function stateFromSidecar(name: string): SapperState {
  const raw = JSON.parse(readFileSync(resolve(process.cwd(), `../data/sapper/${name}`), "utf8")) as {
    scope?: string;
    facts?: Record<string, unknown>;
    intents?: Record<string, unknown>;
    order?: string[];
    trace?: SapperState["trace"];
    policy?: SapperState["policy"];
    step?: number;
  };
  const facts = Object.values(raw.facts ?? {}) as SapperState["graph"]["facts"];
  const intents = (raw.order ?? []).map(
    (id) => (raw.intents as Record<string, unknown>)[id],
  ) as SapperState["graph"]["intents"];
  const steps = Number(raw.step ?? 0);
  const budgetSteps = Number(raw.policy?.budget_steps ?? 0);
  return makeState({
    scope: raw.scope ?? name,
    graph: { facts, intents, nodes: [], edges: [] },
    metrics: makeMetrics({ steps, facts: facts.length, intents: intents.length }),
    convergence: {
      converged: false,
      frontier_empty: true,
      running: 0,
      budget_spent: steps,
      budget_total: budgetSteps,
      budget_left: budgetSteps > 0 ? Math.max(0, budgetSteps - steps) : 0,
      coverage_n: 4,
      coverage: {},
      reason: "",
    },
    trace: raw.trace ?? [],
    trace_total: (raw.trace ?? []).length,
    trace_truncated: false,
    denied: (raw.trace ?? []).filter((entry) => entry.event === "deny"),
    policy: raw.policy ?? makeState().policy,
  });
}

describe("operations overview projection", () => {
  it("summarizes task statuses and counts only today's completions", () => {
    const now = new Date(2026, 11, 18, 12, 0, 0);
    const tasks = [
      makeTask({ id: "t1", status: "running" }),
      makeTask({ id: "t2", status: "running" }),
      makeTask({ id: "t3", status: "queued" }),
      makeTask({ id: "t4", status: "failed" }),
      makeTask({ id: "t5", status: "paused" }),
      makeTask({ id: "t6", status: "done", completed_at: new Date(2026, 11, 17, 9, 0, 0).toISOString() }),
      makeTask({ id: "t7", status: "done", completed_at: new Date(2026, 11, 18, 9, 0, 0).toISOString() }),
      makeTask({ id: "t8", status: "done", completed_unix: Math.floor(new Date(2026, 11, 18, 10, 0, 0).getTime() / 1000) }),
    ];

    expect(summarizeTasks(tasks, now)).toEqual({
      total: 8,
      running: 2,
      queued: 1,
      failed: 1,
      paused: 1,
      done: 3,
      doneToday: 2,
    });
    expect(summarizeTasks([], now)).toEqual({
      total: 0,
      running: 0,
      queued: 0,
      failed: 0,
      paused: 0,
      done: 0,
      doneToday: 0,
    });
  });

  it("orders recent tasks by last activity, falls back to completion/creation and respects the limit", () => {
    const base = 1_700_000_000;
    const tasks = [
      makeTask({ id: "a", status: "done", last_activity_unix: base + 100 }),
      makeTask({ id: "b", status: "done", last_activity_unix: base + 400 }),
      makeTask({ id: "c", status: "done", completed_unix: base + 300 }),
      makeTask({ id: "d", status: "done", created_at: "2020-01-01T00:00:00Z" }),
      makeTask({ id: "e", status: "running", last_activity_unix: base + 200 }),
      makeTask({ id: "f", status: "queued", last_activity_unix: base + 500 }),
    ];

    const ordered = recentTasks(tasks);
    expect(ordered).toHaveLength(OVERVIEW_RECENT_TASK_LIMIT);
    expect(ordered.map((task) => task.id).slice(0, 3)).toEqual(["f", "b", "c"]);
    expect(ordered.map((task) => task.id)).toContain("a");
    expect(recentTasks(tasks, 2).map((task) => task.id)).toEqual(["f", "b"]);
  });

  it("picks the current task from running, then active, then queued, then most recent", () => {
    const done = makeTask({ id: "done", status: "done", last_activity_unix: 900 });
    const queued = makeTask({ id: "queued", status: "queued", last_activity_unix: 10 });
    const running = makeTask({ id: "running", status: "running", last_activity_unix: 20 });

    expect(pickCurrentTask([done, queued, running], "done")?.id).toBe("running");
    expect(pickCurrentTask([done, queued], "done")?.id).toBe("done");
    expect(pickCurrentTask([queued], "")?.id).toBe("queued");
    expect(pickCurrentTask([done], "")?.id).toBe("done");
    expect(pickCurrentTask([], "")).toBeNull();
  });

  it("reports the updated timestamp only from fields the task actually carries", () => {
    expect(taskUpdatedAt(makeTask({ id: "x", status: "done", last_activity: "2026-12-18T08:00:00Z" }))).toBe(
      "2026-12-18T08:00:00Z",
    );
    expect(taskUpdatedAt(makeTask({ id: "x", status: "done", completed_at: "2026-12-18T09:00:00Z" }))).toBe(
      "2026-12-18T09:00:00Z",
    );
    expect(taskUpdatedAt(makeTask({ id: "x", status: "done", created_at: "" }))).toBeUndefined();
  });

  it("builds a non-empty overview from the real sidecar snapshot and limits the timeline", () => {
    const state = stateFromSidecar("1.json");
    const tasks = [makeTask({ id: "1", name: "边界验证", status: "running", goal: "验证登录接口" })];
    const fullTimeline = buildIntentBudgetTimeline({ snapshot: state, activity: state.trace, metrics: state.metrics });

    const model = buildOperationsOverview({ tasks, state });

    expect(model.timelineTotal).toBe(fullTimeline.length);
    expect(model.timeline).toHaveLength(OVERVIEW_TIMELINE_LIMIT);
    expect(model.timeline).toEqual(fullTimeline.slice(-OVERVIEW_TIMELINE_LIMIT));
    expect(model.timeline.at(-1)?.kind).toBe("budget");
    expect(model.budget).toMatchObject({
      provenance: "policy",
      total: 80,
      spent: 6,
      left: 74,
      explicitZero: false,
      evidenceRef: "policy:budget_steps",
      noSidecar: false,
    });
    expect(model.trace).toEqual({
      shown: state.trace.length,
      total: state.trace.length,
      truncated: false,
    });
    // The real fixture carries deny traces and a strike-ban trace; those are
    // aggregated with their evidence refs, not hidden.
    expect(model.attention.map((item) => item.kind)).toEqual(["denied", "banned"]);
  });

  it("reports no attention items for a healthy snapshot with no failed tasks", () => {
    const state = makeState();
    const tasks = [makeTask({ id: "t1", status: "running" })];

    const model = buildOperationsOverview({ tasks, state });

    expect(model.attention).toEqual([]);
  });

  it("keeps explicit budget_steps=0 as policy 0/0 instead of defaulting to 80", () => {
    const state = makeState({
      metrics: makeMetrics({ steps: 0 }),
      convergence: {
        converged: false,
        frontier_empty: false,
        running: 0,
        budget_spent: 0,
        budget_total: 0,
        budget_left: 0,
        coverage_n: 4,
        coverage: {},
        reason: "",
      },
      policy: { ...makeState().policy, budget_steps: 0 },
    });
    const tasks = [makeTask({ id: "t1", status: "running" })];

    const model = buildOperationsOverview({ tasks, state });

    expect(model.budget).toMatchObject({
      provenance: "policy",
      total: 0,
      spent: 0,
      left: 0,
      explicitZero: true,
      evidenceRef: "policy:budget_steps",
    });
    expect(model.timeline.at(-1)).toMatchObject({ kind: "budget", status: "unbounded", label: "0/0" });
    expect(model.attention.some((item) => item.kind.startsWith("budget"))).toBe(false);
  });

  it("keeps a no-sidecar snapshot untracked and flags it for attention instead of inventing budget", () => {
    const state = makeState({ has_sidecar: false, policy: { ...makeState().policy, budget_steps: 0 } });
    const tasks = [makeTask({ id: "t1", status: "running" })];

    const model = buildOperationsOverview({ tasks, state });

    expect(model.budget).toMatchObject({
      provenance: "untracked",
      total: 0,
      spent: 0,
      left: 0,
      explicitZero: false,
      evidenceRef: "sidecar:absent",
      noSidecar: true,
    });
    const untracked = model.attention.find((item) => item.kind === "budgetUntracked");
    expect(untracked).toMatchObject({ count: 1, refs: ["sidecar:absent"] });
  });

  it("keeps trace truncation and reports shown vs total in attention", () => {
    const state = makeState({ trace_truncated: true, trace_total: 65 });
    const tasks = [makeTask({ id: "t1", status: "running" })];

    const model = buildOperationsOverview({ tasks, state });

    expect(model.trace).toEqual({ shown: 2, total: 65, truncated: true });
    expect(model.attention.find((item) => item.kind === "traceTruncated")).toMatchObject({
      count: 1,
      value: "2/65",
      refs: ["trace:truncated"],
    });

    const derived = buildOperationsOverview({
      tasks,
      state: makeState({ trace_total: 9, trace_truncated: false }),
    });
    expect(derived.trace?.truncated).toBe(true);
  });

  it("aggregates failed tasks, blocked intents, denied proposals and guard bans with evidence refs", () => {
    const blockedState = makeState({
      frontier: {
        ready: [],
        banned_families: [],
        limit: 100,
        blocked: [
          {
            intent: {
              id: "i-blocked",
              desc: "等待前置事实",
              family: "web",
              gain: 1,
              cost: 1,
              state: "open",
              strikes: 0,
            },
            missing: ["f-missing"],
          },
        ],
      },
      denied: [{ ts: "2026-12-18T08:03:00Z", epoch: 1, step: 3, event: "deny", intent: "i9", code: "dup" }],
      guard: { bans: { auth: 1 }, banned_list: ["auth"], stalled: [], restarts: 0, stall_streak: 0 },
    });
    const tasks = [
      makeTask({ id: "t-fail", status: "failed" }),
      makeTask({ id: "t-ok", status: "running" }),
    ];

    const model = buildOperationsOverview({ tasks, state: blockedState });

    expect(model.attention.find((item) => item.kind === "failedTask")).toMatchObject({
      count: 1,
      refs: ["task:t-fail"],
    });
    expect(model.attention.find((item) => item.kind === "blocked")).toMatchObject({
      count: 1,
      refs: ["intent:i-blocked"],
    });
    const denied = model.attention.find((item) => item.kind === "denied");
    expect(denied?.count).toBe(1);
    expect(denied?.refs[0]).toMatch(/^trace:deny:/);
    expect(model.attention.find((item) => item.kind === "banned")).toMatchObject({
      count: 1,
      refs: ["guard:ban:auth"],
    });
    expect(model.frontier).toEqual({ ready: 0, blocked: 1 });
    expect(model.guard).toEqual({ stalled: 0, banned: 1, restarts: 0 });
  });

  it("keeps task-level attention when sapper state is missing and never fakes budget values", () => {
    const tasks = [makeTask({ id: "t-fail", status: "failed" }), makeTask({ id: "t-run", status: "running" })];

    const model = buildOperationsOverview({ tasks, state: null });

    expect(model.budget).toBeNull();
    expect(model.trace).toBeNull();
    expect(model.frontier).toBeNull();
    expect(model.guard).toBeNull();
    expect(model.steps).toBeNull();
    expect(model.mode).toBeNull();
    expect(model.timeline).toEqual([]);
    expect(model.timelineTotal).toBe(0);
    expect(model.attention).toEqual([
      { key: "failedTask", kind: "failedTask", count: 1, refs: ["task:t-fail"] },
    ]);
  });
});
