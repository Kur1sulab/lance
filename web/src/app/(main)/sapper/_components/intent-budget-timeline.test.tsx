import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { NextIntlClientProvider } from "next-intl";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import zh from "../../../../../messages/zh.json";
import en from "../../../../../messages/en.json";
import type { SapperState } from "@/lib/types";

import { IntentBudgetTimelinePanel } from "./intent-budget-timeline";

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
  const intents = (raw.order ?? []).map((id) => (raw.intents as Record<string, unknown>)[id]) as SapperState["graph"]["intents"];
  const steps = Number(raw.step ?? 0);
  const budgetSteps = Number(raw.policy?.budget_steps ?? 0);
  return {
    scope: raw.scope ?? name,
    mode: "shadow",
    paused: false,
    graph: { facts, intents, nodes: [], edges: [] },
    frontier: { ready: [], blocked: [], banned_families: [], limit: 100 },
    metrics: {
      steps,
      facts: facts.length,
      intents: intents.length,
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
    },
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
    guard: { bans: {}, banned_list: [], stalled: [], restarts: 0, stall_streak: 0 },
    trace: raw.trace ?? [],
    denied: (raw.trace ?? []).filter((entry) => entry.event === "deny"),
    families: [],
    policy: raw.policy ?? {
      max_strikes: 3,
      family_ban_rounds: 1,
      coverage_n: 4,
      budget_steps: budgetSteps,
      budget_cost: 0,
      max_intents_per_round: 3,
      require_commitment: true,
      stall_threshold: 8,
      require_scope_check: true,
    },
  };
}

function renderWithIntl(node: React.ReactNode, locale: "zh" | "en" = "zh") {
  return render(
    <NextIntlClientProvider locale={locale} messages={locale === "en" ? en : zh}>
      {node}
    </NextIntlClientProvider>,
  );
}

describe("IntentBudgetTimelinePanel", () => {
  afterEach(() => cleanup());

  it("renders non-empty snapshot rows and updates when the fixture changes", () => {
    const one = stateFromSidecar("1.json");
    const eleven = stateFromSidecar("11.json");
    const { rerender } = renderWithIntl(<IntentBudgetTimelinePanel state={one} />);

    const panel = screen.getByTestId("intent-budget-timeline");
    expect(panel).toBeTruthy();
    expect(screen.getAllByTestId("timeline-row").length).toBeGreaterThan(0);
    expect(panel.textContent).toContain("74/80");
    // Real snapshot evidence reaches the DOM.
    expect(panel.textContent).toContain("intent:i5");
    expect(panel.textContent).toContain("trace:verify:i7");

    rerender(
      <NextIntlClientProvider locale="zh" messages={zh}>
        <IntentBudgetTimelinePanel state={eleven} />
      </NextIntlClientProvider>,
    );
    const rerendered = screen.getByTestId("intent-budget-timeline");
    expect(rerendered.textContent).toContain("79/80");
    expect(rerendered.textContent).not.toContain("74/80");
    expect(rerendered.textContent).toContain("fact:f001");
  });

  it("shows a readable empty state for an empty snapshot", () => {
    const empty = stateFromSidecar("1.json");
    empty.graph = { facts: [], intents: [], nodes: [], edges: [] };
    empty.trace = [];
    empty.denied = [];
    empty.metrics = { ...empty.metrics, steps: 0 };
    empty.policy = { ...empty.policy, budget_steps: 0 };
    empty.convergence = { ...empty.convergence, budget_total: 0, budget_left: 0 };

    renderWithIntl(<IntentBudgetTimelinePanel state={empty} />);

    expect(screen.getByTestId("timeline-empty").textContent).toBe("这里还没有记录");
    expect(screen.queryByTestId("timeline-row")).toBeNull();
  });

  it("shows a readable error state instead of stale rows", () => {
    const state = stateFromSidecar("1.json");
    renderWithIntl(<IntentBudgetTimelinePanel state={state} error="GET /api/sapper/state: 503" />);

    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("GET /api/sapper/state: 503");
    expect(alert.textContent).toContain("时间线读取失败");
    expect(screen.queryByTestId("timeline-row")).toBeNull();
  });

  it("renders translated titles, columns, kinds, statuses, guard and budget labels per locale", () => {
    const state = stateFromSidecar("1.json");
    state.trace = [];
    state.denied = [];
    state.guard = { ...state.guard, banned_list: ["auth"] };

    const { rerender } = renderWithIntl(<IntentBudgetTimelinePanel state={state} />, "zh");
    const zhPanel = screen.getByTestId("intent-budget-timeline");
    expect(zhPanel.textContent).toContain("意图预算时间线");
    expect(zhPanel.textContent).toContain("时间");
    expect(zhPanel.textContent).toContain("剩余预算");
    expect(zhPanel.textContent).toContain("证据引用");
    expect(zhPanel.textContent).toContain("事实");
    expect(zhPanel.textContent).toContain("守卫禁用族：auth");
    expect(zhPanel.textContent).toContain("预算 74/80");
    expect(zhPanel.textContent).not.toContain("guard ban:");
    expect(zhPanel.textContent).not.toContain("IntentBudgetTimeline");

    rerender(
      <NextIntlClientProvider locale="en" messages={en}>
        <IntentBudgetTimelinePanel state={state} />
      </NextIntlClientProvider>,
    );
    const enPanel = screen.getByTestId("intent-budget-timeline");
    expect(enPanel.textContent).toContain("Intent budget timeline");
    expect(enPanel.textContent).toContain("Budget left");
    expect(enPanel.textContent).toContain("Evidence ref");
    expect(enPanel.textContent).toContain("Fact");
    expect(enPanel.textContent).toContain("Guard banned family: auth");
    expect(enPanel.textContent).toContain("Budget 74/80");
  });

  it("shows the explicit trace truncation state", () => {
    const state = stateFromSidecar("1.json");
    state.trace_truncated = true;
    state.trace_total = 65;

    renderWithIntl(<IntentBudgetTimelinePanel state={state} />);

    const truncated = screen.getByTestId("timeline-truncated");
    expect(truncated.textContent).toContain("流水已截断");
    expect(truncated.textContent).toContain("11 / 65");
  });

  it("shows untracked budget instead of a fake 80/80 for a no-sidecar snapshot", () => {
    const state = stateFromSidecar("1.json");
    state.has_sidecar = false;
    state.metrics = { ...state.metrics, steps: 0 };
    state.convergence = { ...state.convergence, budget_spent: 0, budget_left: 80 };

    renderWithIntl(<IntentBudgetTimelinePanel state={state} />);

    const panel = screen.getByTestId("intent-budget-timeline");
    expect(panel.textContent).toContain("预算未跟踪");
    expect(panel.textContent).not.toContain("80/80");
  });

  it("limits the table to the latest maxRows entries when asked for a compact overview", () => {
    const state = stateFromSidecar("1.json");

    renderWithIntl(<IntentBudgetTimelinePanel state={state} maxRows={3} />);

    const rows = screen.getAllByTestId("timeline-row");
    expect(rows).toHaveLength(3);
    const panel = screen.getByTestId("intent-budget-timeline");
    expect(panel.textContent).toMatch(/3 \/ \d+/);
    expect(rows[rows.length - 1].getAttribute("data-kind")).toBe("budget");
  });
});