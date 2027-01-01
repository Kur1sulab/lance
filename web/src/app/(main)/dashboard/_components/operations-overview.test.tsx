import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import "@testing-library/jest-dom/vitest";
import { NextIntlClientProvider } from "next-intl";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import en from "../../../../../messages/en.json";
import zh from "../../../../../messages/zh.json";
import { ApiError, api } from "@/lib/api";
import type { SapperMetrics, SapperState, Task } from "@/lib/types";

import { OperationsOverview } from "./operations-overview";

vi.mock("@/lib/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/api")>();
  return {
    ...actual,
    api: {
      tasks: vi.fn(),
      sapperState: vi.fn(),
    },
  };
});

const mockTasks = vi.mocked(api.tasks);
const mockState = vi.mocked(api.sapperState);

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
    scope: "t-run-1",
    mode: "shadow",
    paused: false,
    task_id: "t-run-1",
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

function todayNoonISO(): string {
  const now = new Date();
  return new Date(now.getFullYear(), now.getMonth(), now.getDate(), 12, 0, 0).toISOString();
}

function fixtureTasks(): Task[] {
  return [
    makeTask({
      id: "t-run-1",
      name: "边界验证",
      status: "running",
      goal: "验证登录接口",
      last_activity_unix: 1700000700,
    }),
    makeTask({
      id: "t-done-today",
      name: "今日完成",
      status: "done",
      goal: "今日收尾",
      completed_at: todayNoonISO(),
      last_activity_unix: 1700000600,
    }),
    makeTask({
      id: "t-fail-1",
      name: "失败任务",
      status: "failed",
      goal: "失败的验证目标",
      last_activity_unix: 1700000500,
    }),
    makeTask({
      id: "t-queue-1",
      name: "队列任务",
      status: "queued",
      goal: "等待执行",
      last_activity_unix: 1700000400,
    }),
    makeTask({
      id: "t-paused",
      name: "暂停任务",
      status: "paused",
      goal: "已暂停的验证",
      last_activity_unix: 1700000300,
    }),
    makeTask({
      id: "t-run-2",
      name: "内网探测",
      status: "running",
      goal: "内网服务发现",
      last_activity_unix: 1700000200,
    }),
    makeTask({
      id: "t-done-old",
      name: "历史完成",
      status: "done",
      goal: "历史目标",
      completed_at: "2026-01-02T03:04:05Z",
      last_activity_unix: 1700000100,
    }),
  ];
}

function renderOverview(locale: "zh" | "en" = "zh") {
  return render(
    <NextIntlClientProvider locale={locale} messages={locale === "en" ? en : zh}>
      <OperationsOverview />
    </NextIntlClientProvider>,
  );
}

describe("Maixu OperationsOverview", () => {
  beforeEach(() => {
    mockTasks.mockReset();
    mockState.mockReset();
  });

  afterEach(() => {
    cleanup();
  });

  it("renders the data-backed overview with summary cards, recent task deep links and real timeline", async () => {
    mockTasks.mockResolvedValue({ tasks: fixtureTasks(), active: "t-run-1" });
    mockState.mockResolvedValue(makeState());

    const { container } = renderOverview();

    await waitFor(() => {
      expect(screen.getByTestId("overview-summary-running")).toBeInTheDocument();
    });

    // PageShell / header contract: page title and one primary action.
    expect(container.querySelector('[data-slot="page-shell"]')).toBeTruthy();
    expect(screen.getByText("作战总览")).toBeInTheDocument();
    expect(screen.getByText("查看运行态、预算与待处理项")).toBeInTheDocument();

    // 5 status summary cards derived from GET /api/tasks statuses.
    expect(screen.getByTestId("overview-summary-running")).toHaveTextContent("2");
    expect(screen.getByTestId("overview-summary-queued")).toHaveTextContent("1");
    expect(screen.getByTestId("overview-summary-failed")).toHaveTextContent("1");
    expect(screen.getByTestId("overview-summary-doneToday")).toHaveTextContent("1");
    expect(screen.getByTestId("overview-summary-paused")).toHaveTextContent("1");
    expect(screen.getByText("共 7 个任务")).toBeInTheDocument();

    // Current run card comes from the sapper state for the running task.
    const current = screen.getByTestId("overview-current");
    expect(current).toHaveTextContent("边界验证");
    expect(current).toHaveTextContent("t-run-1");
    expect(within(current).getByText("影子（只记账）")).toBeInTheDocument();
    expect(within(current).getByTestId("overview-trace-count")).toHaveTextContent("2 / 2");

    // Budget provenance is derived (policy 74/80), never hardcoded.
    const budget = screen.getByTestId("overview-budget");
    expect(within(budget).getByTestId("overview-budget-provenance")).toHaveTextContent("策略预算（policy）");
    expect(within(budget).getByTestId("overview-budget-left")).toHaveTextContent("74");
    expect(within(budget).getByTestId("overview-budget-total")).toHaveTextContent("80");
    expect(within(budget).getByTestId("overview-budget-spent")).toHaveTextContent("6");
    expect(within(budget).getByTestId("overview-budget-evidence")).toHaveTextContent("policy:budget_steps");

    // Recent tasks: 3-5 rows; each row reuses the existing ?id= detail link.
    const recentRows = screen.getAllByTestId("overview-recent-row");
    expect(recentRows.length).toBeGreaterThanOrEqual(3);
    expect(recentRows.length).toBeLessThanOrEqual(5);
    expect(recentRows[0]).toHaveAttribute("href", "/function/tasks/detail?id=t-run-1");
    expect(recentRows[1]).toHaveAttribute("href", "/function/tasks/detail?id=t-done-today");
    expect(recentRows[0]).toHaveTextContent("边界验证");
    expect(recentRows[0]).toHaveTextContent("验证登录接口");
    expect(recentRows[0]).toHaveTextContent("运行中");
    const recent = screen.getByTestId("overview-recent");
    expect(within(recent).getByRole("link", { name: /全部任务/ })).toHaveAttribute("href", "/function/tasks");

    // Compact real timeline: at most 6 rows; row count is real.
    const timelineRows = screen.getAllByTestId("timeline-row");
    expect(timelineRows.length).toBeGreaterThanOrEqual(1);
    expect(timelineRows.length).toBeLessThanOrEqual(6);
    expect(screen.getByTestId("intent-budget-timeline")).toHaveTextContent("74/80");
    expect(screen.getByTestId("overview-view-run")).toHaveAttribute("href", "/sapper/run?id=t-run-1");

    // Attention strip aggregates the failed task with its evidence ref.
    const attention = screen.getByTestId("overview-attention");
    const items = within(attention).getAllByTestId("overview-attention-item");
    expect(items).toHaveLength(1);
    expect(items[0]).toHaveTextContent("失败任务 1 个");
    expect(items[0]).toHaveTextContent("task:t-fail-1");

    // Header actions: refresh (outline) + single primary new-task link.
    expect(screen.getByTestId("overview-refresh")).toBeEnabled();
    expect(screen.getByTestId("overview-new-task")).toHaveAttribute("href", "/function/tasks");
    expect(screen.getByTestId("overview-last-refreshed").textContent).toMatch(/\d{2}:\d{2}:\d{2}/);
  });

  it("shows loading without fabricating numbers while tasks are pending", () => {
    mockTasks.mockImplementation(() => new Promise(() => {}));

    renderOverview();

    expect(screen.getByTestId("overview-loading")).toHaveTextContent("正在读取任务与运行态…");
    expect(screen.queryByTestId("overview-summary-running")).toBeNull();
    expect(screen.queryByTestId("overview-recent")).toBeNull();
    expect(screen.queryByTestId("overview-current")).toBeNull();
    expect(screen.queryByTestId("overview-attention")).toBeNull();
  });

  it("shows an explicit empty state without fake zero metrics when there are no tasks", async () => {
    mockTasks.mockResolvedValue({ tasks: [], active: "" });

    renderOverview();

    const empty = await screen.findByTestId("overview-empty");
    expect(empty).toHaveTextContent("暂无任务");
    expect(empty.textContent).not.toMatch(/\d/);
    expect(screen.queryByTestId("overview-summary-running")).toBeNull();
    expect(screen.queryByTestId("overview-recent")).toBeNull();
    expect(screen.queryByTestId("overview-current")).toBeNull();
    expect(mockState).not.toHaveBeenCalled();
  });

  it("shows an error alert with the real error and retries into the overview", async () => {
    mockTasks
      .mockRejectedValueOnce(new Error("GET /api/tasks 503"))
      .mockResolvedValueOnce({ tasks: fixtureTasks(), active: "t-run-1" });
    mockState.mockResolvedValue(makeState());

    renderOverview();

    const alert = await screen.findByTestId("overview-error");
    expect(alert).toHaveTextContent("GET /api/tasks 503");
    expect(alert).toHaveTextContent("读取运行态失败");
    expect(screen.queryByTestId("overview-summary-running")).toBeNull();

    fireEvent.click(screen.getByTestId("overview-retry"));

    await waitFor(() => {
      expect(screen.queryByTestId("overview-error")).toBeNull();
      expect(screen.getByTestId("overview-summary-running")).toBeInTheDocument();
    });
    expect(mockTasks).toHaveBeenCalledTimes(2);
  });

  it("shows a timed-out request as an explicit error state and recovers on retry", async () => {
    mockTasks
      .mockRejectedValueOnce(new ApiError("请求超时", 0))
      .mockResolvedValueOnce({ tasks: fixtureTasks(), active: "t-run-1" });
    mockState.mockResolvedValue(makeState());

    renderOverview();

    const alert = await screen.findByTestId("overview-error");
    expect(alert).toHaveTextContent("请求超时");
    expect(screen.queryByTestId("overview-loading")).toBeNull();
    expect(screen.queryByTestId("overview-summary-running")).toBeNull();

    fireEvent.click(screen.getByTestId("overview-retry"));

    await waitFor(() => {
      expect(screen.queryByTestId("overview-error")).toBeNull();
      expect(screen.getByTestId("overview-summary-running")).toHaveTextContent("2");
    });
    expect(mockTasks).toHaveBeenCalledTimes(2);
  });

  it("keeps task data faithful and shows the state error instead of inventing budget when sapper state fails", async () => {
    mockTasks.mockResolvedValue({ tasks: fixtureTasks(), active: "t-run-1" });
    mockState.mockRejectedValue(new Error("GET /api/sapper/state 502"));

    renderOverview();

    await waitFor(() => {
      expect(screen.getByTestId("overview-summary-running")).toHaveTextContent("2");
    });
    const stateError = await screen.findByTestId("overview-state-error");
    expect(stateError).toHaveTextContent("GET /api/sapper/state 502");
    expect(screen.queryByTestId("overview-budget-total")).toBeNull();
    expect(screen.getByTestId("overview-budget")).toHaveTextContent("预算数据未返回");
    expect(screen.getByTestId("timeline-error")).toHaveTextContent("GET /api/sapper/state 502");
    expect(screen.getByTestId("overview-attention")).toHaveTextContent("失败任务 1 个");
  });

  it("keeps an explicit budget_steps=0 as 0/0 policy provenance instead of 80", async () => {
    mockTasks.mockResolvedValue({ tasks: fixtureTasks(), active: "t-run-1" });
    mockState.mockResolvedValue(
      makeState({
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
      }),
    );

    renderOverview();

    await waitFor(() => {
      expect(screen.getByTestId("overview-budget-provenance")).toHaveTextContent("策略预算（policy）");
    });
    const budget = screen.getByTestId("overview-budget");
    expect(within(budget).getByTestId("overview-budget-total")).toHaveTextContent("0");
    expect(within(budget).getByTestId("overview-budget-left")).toHaveTextContent("0");
    expect(within(budget).getByTestId("overview-budget-spent")).toHaveTextContent("0");
    expect(budget).toHaveTextContent("显式预算 0");
    expect(budget).not.toHaveTextContent("80");
    expect(budget).toHaveTextContent("policy:budget_steps");
    expect(screen.getByTestId("intent-budget-timeline")).toHaveTextContent("未设步数预算");
    expect(screen.getByTestId("intent-budget-timeline")).not.toHaveTextContent("80");
  });

  it("shows untracked budget for a no-sidecar snapshot and flags it in attention", async () => {
    mockTasks.mockResolvedValue({ tasks: fixtureTasks(), active: "t-run-1" });
    mockState.mockResolvedValue(
      makeState({ has_sidecar: false, policy: { ...makeState().policy, budget_steps: 0 } }),
    );

    renderOverview();

    await waitFor(() => {
      expect(screen.getByTestId("overview-budget-provenance")).toHaveTextContent("预算未跟踪");
    });
    const budget = screen.getByTestId("overview-budget");
    expect(within(budget).queryByTestId("overview-budget-total")).toBeNull();
    expect(budget).not.toHaveTextContent("80");
    expect(budget).toHaveTextContent("sidecar:absent");
    const attention = screen.getByTestId("overview-attention");
    expect(attention).toHaveTextContent("预算未跟踪");
    expect(attention).toHaveTextContent("sidecar:absent");
  });

  it("surfaces trace truncation in the current-run card, timeline and attention strip", async () => {
    mockTasks.mockResolvedValue({ tasks: fixtureTasks(), active: "t-run-1" });
    mockState.mockResolvedValue(makeState({ trace_truncated: true, trace_total: 65 }));

    renderOverview();

    await waitFor(() => {
      expect(screen.getByTestId("overview-trace-truncated")).toHaveTextContent("已截断");
    });
    expect(screen.getByTestId("overview-trace-count")).toHaveTextContent("2 / 65");
    expect(screen.getByTestId("timeline-truncated")).toHaveTextContent("流水已截断");
    expect(screen.getByTestId("timeline-truncated")).toHaveTextContent("2 / 65");
    const attention = screen.getByTestId("overview-attention");
    expect(attention).toHaveTextContent("流水已截断 2/65");
    expect(attention).toHaveTextContent("trace:truncated");
  });

  it("never shows more than six timeline rows on the overview", async () => {
    const trace = Array.from({ length: 12 }, (_, index) => ({
      ts: `2026-12-18T08:${String(index + 10).padStart(2, "0")}:00Z`,
      epoch: 1,
      step: index + 1,
      event: index % 2 === 0 ? "admit" : "verify",
      intent: "i1",
      code: index % 2 === 0 ? "" : "pass",
    }));
    mockTasks.mockResolvedValue({ tasks: fixtureTasks(), active: "t-run-1" });
    mockState.mockResolvedValue(makeState({ trace, trace_total: trace.length }));

    renderOverview();

    await waitFor(() => {
      expect(screen.getAllByTestId("timeline-row").length).toBeGreaterThan(0);
    });
    expect(screen.getAllByTestId("timeline-row")).toHaveLength(6);
  });

  it("refreshes through the existing task/state APIs and updates the last refresh clock", async () => {
    mockTasks.mockResolvedValue({ tasks: fixtureTasks(), active: "t-run-1" });
    mockState.mockResolvedValue(makeState());

    renderOverview();

    await waitFor(() => {
      expect(screen.getByTestId("overview-summary-running")).toBeInTheDocument();
    });
    expect(mockTasks).toHaveBeenCalledTimes(1);
    expect(mockState).toHaveBeenCalledTimes(1);
    expect(mockState).toHaveBeenCalledWith("t-run-1");

    fireEvent.click(screen.getByTestId("overview-refresh"));

    await waitFor(() => {
      expect(mockTasks).toHaveBeenCalledTimes(2);
      expect(mockState).toHaveBeenCalledTimes(2);
    });
    await waitFor(() => {
      expect(screen.getByTestId("overview-refresh")).toBeEnabled();
    });
    expect(screen.getByTestId("overview-last-refreshed")).toHaveTextContent("最近刷新");
  });

  it("renders the overview copy from the English message catalog", async () => {
    mockTasks.mockResolvedValue({ tasks: fixtureTasks(), active: "t-run-1" });
    mockState.mockResolvedValue(makeState());

    renderOverview("en");

    await waitFor(() => {
      expect(screen.getByText("Operations Overview")).toBeInTheDocument();
    });
    expect(within(screen.getByTestId("overview-summary")).getByText("Running")).toBeInTheDocument();
    expect(screen.getByTestId("overview-budget-provenance")).toHaveTextContent("Policy budget (policy)");
    expect(screen.getByTestId("overview-new-task")).toHaveTextContent("New task");
    expect(screen.getByTestId("overview-view-run")).toHaveTextContent("View full run");
  });

  it("uses semantic glass tokens only and reuses PageShell plus the shared timeline panel", () => {
    const source = readFileSync(
      resolve(process.cwd(), "src/app/(main)/dashboard/_components/operations-overview.tsx"),
      "utf8",
    );

    expect(source).not.toMatch(/linear-gradient|radial-gradient/);
    expect(source).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
    expect(source).toContain("--glass-");
    expect(source).toContain("motion-reduce:animate-none");
    expect(source).toContain('from "@/components/shell/page-shell"');
    expect(source).toContain('from "@/lib/operations-overview"');
    expect(source).toContain("IntentBudgetTimelinePanel");
    expect(source).not.toContain("api.createTask");
    expect(source).not.toContain("api.deleteTask");
  });
});
