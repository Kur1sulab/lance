"use client";

// 脉序 Maixu · 作战总览
//
// 登录后的默认工作台：先给真实运行结论，再让人进入任务/运行页处理细节。
// 所有数字来自 GET /api/tasks 与 GET /api/sapper/state；预算、时间线复用
// lib/intent-budget-timeline 的投影与 IntentBudgetTimelinePanel 组件。
// 缺失来源、无 sidecar、显式 budget_steps=0、trace 截断都按原样呈现，
// 不用默认 80 或推测数字补齐。

import * as React from "react";

import Link from "next/link";

import {
  AlertTriangleIcon,
  ArrowRightIcon,
  ChevronRightIcon,
  InfoIcon,
  ListChecksIcon,
  LoaderCircle,
  PlusIcon,
  RefreshCwIcon,
} from "lucide-react";
import { useTranslations } from "next-intl";

import { PageShell } from "@/components/shell/page-shell";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { api } from "@/lib/api";
import {
  OVERVIEW_TIMELINE_LIMIT,
  buildOperationsOverview,
  pickCurrentTask,
  taskUpdatedAt,
  type OperationsOverviewModel,
  type OverviewAttentionItem,
  type OverviewAttentionKind,
  type OverviewBudget,
  type OverviewTaskSummary,
} from "@/lib/operations-overview";
import type { SapperState, Task } from "@/lib/types";
import { cn } from "@/lib/utils";

import { IntentBudgetTimelinePanel } from "../../sapper/_components/intent-budget-timeline";

type LoadPhase = "loading" | "ready" | "empty" | "error";
type StatePhase = "idle" | "loading" | "ready" | "error";

const SUMMARY_CARDS = ["running", "queued", "failed", "doneToday", "paused"] as const;
type SummaryCardKey = (typeof SUMMARY_CARDS)[number];

function formatClock(date: Date): string {
  const pad = (value: number) => String(value).padStart(2, "0");
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

function formatUpdatedAt(task: Task): string {
  const value = taskUpdatedAt(task);
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  // 纯本地时间字段拼装：不依赖 Intl/locale，避免静态导出预渲染与水合不一致。
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function summaryDotClass(key: SummaryCardKey): string {
  switch (key) {
    case "running":
      return "bg-[var(--glass-accent)]";
    case "failed":
      return "bg-[var(--glass-danger)]";
    case "doneToday":
      return "bg-[var(--glass-ok)]";
    default:
      return "bg-[var(--ink-3)]";
  }
}

function taskStatusDotClass(status: Task["status"]): string {
  switch (status) {
    case "running":
      return "bg-[var(--glass-accent)]";
    case "done":
      return "bg-[var(--glass-ok)]";
    case "failed":
      return "bg-[var(--glass-danger)]";
    case "queued":
    case "paused":
    case "timeout":
      return "bg-[var(--glass-warn)]";
    default:
      return "bg-[var(--ink-3)]";
  }
}

function attentionDotClass(kind: OverviewAttentionKind): string {
  switch (kind) {
    case "failedTask":
    case "denied":
    case "budgetExhausted":
      return "bg-[var(--glass-danger)]";
    default:
      return "bg-[var(--glass-warn)]";
  }
}

function errorText(error: unknown, fallback: string): string {
  if (error instanceof Error && error.message) return error.message;
  if (typeof error === "string" && error) return error;
  return fallback;
}

function LoadingPanel() {
  const t = useTranslations("overview");
  return (
    <div
      role="status"
      data-testid="overview-loading"
      className="flex items-center gap-2 rounded-[var(--radius-control)] border border-border bg-[var(--glass-panel)] px-3 py-2.5 text-[12px] leading-5 text-muted-foreground"
    >
      <LoaderCircle className="size-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
      <span>{t("loading")}</span>
    </div>
  );
}

function ErrorPanel({ message, onRetry }: { message: string | null; onRetry: () => void }) {
  const t = useTranslations("overview");
  return (
    <div
      role="alert"
      data-testid="overview-error"
      className="flex flex-col gap-2.5 rounded-[var(--radius-panel)] border border-[var(--glass-danger)] bg-[var(--glass-panel)] p-4"
    >
      <div className="flex items-start gap-2">
        <AlertTriangleIcon className="mt-0.5 size-4 shrink-0 text-[var(--glass-danger)]" aria-hidden="true" />
        <div className="min-w-0 flex-1">
          <p className="text-[13px] leading-5 font-medium text-foreground">{t("error.title")}</p>
          <p className="mt-0.5 break-words font-mono text-[11px] leading-4 text-muted-foreground">
            {message ?? t("error.detail")}
          </p>
        </div>
      </div>
      <div>
        <Button type="button" variant="outline" size="sm" onClick={onRetry} data-testid="overview-retry">
          <RefreshCwIcon className="size-3.5" aria-hidden="true" />
          {t("error.retry")}
        </Button>
      </div>
    </div>
  );
}

function EmptyPanel() {
  const t = useTranslations("overview");
  return (
    <div
      data-testid="overview-empty"
      className="flex flex-col items-center justify-center gap-2 rounded-[var(--radius-panel)] border border-dashed border-border bg-[var(--glass-panel)] px-6 py-14 text-center"
    >
      <InfoIcon className="size-5 text-muted-foreground" aria-hidden="true" />
      <h2 className="text-base font-medium text-foreground">{t("emptyTitle")}</h2>
      <p className="max-w-md text-[12px] leading-5 text-muted-foreground">{t("emptyDesc")}</p>
      <Button asChild size="sm" variant="outline" className="mt-1">
        <Link href="/function/tasks" prefetch={false}>
          <PlusIcon className="size-3.5" aria-hidden="true" />
          {t("newTask")}
        </Link>
      </Button>
    </div>
  );
}

function SummaryCards({
  summary,
  lastRefreshed,
}: {
  summary: OverviewTaskSummary;
  lastRefreshed: Date | null;
}) {
  const t = useTranslations("overview");
  return (
    <section data-testid="overview-summary" className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2 px-0.5 text-[11px] leading-4 text-muted-foreground">
        <span className="tabular-nums">{t("summary.total", { count: summary.total })}</span>
        {lastRefreshed ? (
          <span data-testid="overview-last-refreshed" className="font-mono tabular-nums">
            {t("lastRefreshed", { time: formatClock(lastRefreshed) })}
          </span>
        ) : null}
      </div>
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 xl:grid-cols-5">
        {SUMMARY_CARDS.map((key) => (
          <Card key={key} className="gap-0.5 py-2.5">
            <CardContent className="px-4">
              <div className="flex items-center justify-between gap-2 text-[11px] leading-4 text-muted-foreground">
                <span>{t(`summary.${key}`)}</span>
                <span
                  className={cn("size-1.5 shrink-0 rounded-full", summaryDotClass(key))}
                  aria-hidden="true"
                />
              </div>
              <div
                data-testid={`overview-summary-${key}`}
                className="stat mt-1 text-2xl leading-7 font-semibold text-foreground"
              >
                {summary[key]}
              </div>
            </CardContent>
          </Card>
        ))}
      </div>
    </section>
  );
}

function BudgetBlock({ budget }: { budget: OverviewBudget | null }) {
  const t = useTranslations("overview");
  if (!budget) {
    return (
      <div
        data-testid="overview-budget"
        data-provenance="unavailable"
        className="min-w-0 rounded-[var(--radius-control)] border border-border bg-[var(--glass-panel-solid)] p-2.5"
      >
        <p className="text-[11px] leading-4 text-muted-foreground">{t("budget.title")}</p>
        <p className="mt-1 text-[12px] leading-5 text-muted-foreground">{t("budget.unavailable")}</p>
      </div>
    );
  }

  const provenanceLabel =
    budget.provenance === "policy"
      ? t("budget.policy")
      : budget.provenance === "convergence"
        ? t("budget.convergence")
        : t("budget.untracked");
  const untracked = budget.provenance === "untracked";

  return (
    <div
      data-testid="overview-budget"
      data-provenance={budget.provenance}
      className="min-w-0 rounded-[var(--radius-control)] border border-border bg-[var(--glass-panel-solid)] p-2.5"
    >
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className="text-[11px] leading-4 text-muted-foreground">{t("budget.title")}</span>
        <span
          data-testid="overview-budget-provenance"
          className="inline-flex items-center gap-1 rounded-[var(--radius-tag)] border border-border px-1.5 py-0.5 text-[11px] leading-4 text-foreground"
        >
          {provenanceLabel}
        </span>
        {budget.explicitZero ? (
          <span className="text-[11px] leading-4 text-muted-foreground">{t("budget.explicitZero")}</span>
        ) : null}
      </div>
      {untracked ? (
        <p data-testid="overview-budget-untracked" className="mt-2 text-[12px] leading-5 text-foreground">
          {budget.noSidecar ? t("budget.noSidecar") : t("budget.untrackedNote")}
        </p>
      ) : (
        <dl className="mt-2 grid grid-cols-3 gap-2">
          <div className="min-w-0">
            <dt className="text-[11px] leading-4 text-muted-foreground">{t("budget.left")}</dt>
            <dd
              data-testid="overview-budget-left"
              className="stat mt-0.5 text-xl leading-6 font-semibold text-foreground"
            >
              {budget.left}
            </dd>
          </div>
          <div className="min-w-0">
            <dt className="text-[11px] leading-4 text-muted-foreground">{t("budget.total")}</dt>
            <dd
              data-testid="overview-budget-total"
              className="stat mt-0.5 text-xl leading-6 font-semibold text-foreground"
            >
              {budget.total}
            </dd>
          </div>
          <div className="min-w-0">
            <dt className="text-[11px] leading-4 text-muted-foreground">{t("budget.spent")}</dt>
            <dd
              data-testid="overview-budget-spent"
              className="stat mt-0.5 text-xl leading-6 font-semibold text-foreground"
            >
              {budget.spent}
            </dd>
          </div>
        </dl>
      )}
      <p className="mt-2 flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[10px] leading-4 text-muted-foreground">
        <span>{t("budget.evidence")}</span>
        <code data-testid="overview-budget-evidence" className="break-all">
          {budget.evidenceRef}
        </code>
      </p>
    </div>
  );
}

function RunField({
  label,
  testId,
  children,
}: {
  label: string;
  testId?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="min-w-0">
      <dt className="truncate text-[11px] leading-4 text-muted-foreground">{label}</dt>
      <dd data-testid={testId} className="stat mt-0.5 text-[12px] leading-5 text-foreground">
        {children}
      </dd>
    </div>
  );
}

function CurrentRunCard({
  model,
  state,
  stateError,
  stateLoading,
}: {
  model: OperationsOverviewModel;
  state: SapperState | null;
  stateError: string | null;
  stateLoading: boolean;
}) {
  const t = useTranslations("overview");
  const ts = useTranslations("sapper");
  const tStatus = useTranslations("status");
  const task = model.currentTask;
  if (!task) return null;

  const title = task.name?.trim() || task.description?.trim() || t("recent.untitled");
  const pausedByState = Boolean(state?.paused);
  const statusKey = pausedByState ? "task.paused" : `task.${task.status}`;
  const statusLabel = tStatus.has(statusKey) ? tStatus(statusKey) : task.status;
  const modeKey = model.mode ? `mode.${model.mode}` : "";
  const modeLabel = model.mode ? (modeKey && ts.has(modeKey) ? ts(modeKey) : model.mode) : "—";
  const converged = state?.convergence?.converged;
  const convergenceLabel = state ? (converged ? ts("converge.done") : ts("converge.running")) : "—";
  const stepsLabel = model.steps === null ? "—" : String(model.steps);
  const frontierLabel = model.frontier ? `${model.frontier.ready} / ${model.frontier.blocked}` : "—";
  const stalledLabel = model.guard ? String(model.guard.stalled) : "—";
  const bannedLabel = model.guard ? String(model.guard.banned) : "—";
  const restartsLabel = model.guard ? String(model.guard.restarts) : "—";
  const traceLabel = model.trace ? `${model.trace.shown} / ${model.trace.total}` : "—";
  const traceTruncated = Boolean(model.trace?.truncated);
  const showMissing =
    !state && !stateLoading && !stateError;

  return (
    <section aria-labelledby="overview-current-heading" data-testid="overview-current">
      <Card className="gap-2.5 py-3">
        <CardHeader className="px-4">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <CardTitle id="overview-current-heading" className="text-sm">
              {t("current.title")}
            </CardTitle>
            <span
              data-testid="overview-current-status"
              className="inline-flex items-center gap-1.5 text-[11px] leading-4 whitespace-nowrap text-foreground"
            >
              <span
                className={cn("size-1.5 shrink-0 rounded-full", taskStatusDotClass(task.status))}
                aria-hidden="true"
              />
              {statusLabel}
            </span>
            <span className="font-mono text-[10px] leading-4 text-muted-foreground">#{task.id}</span>
          </div>
          <div className="min-w-0">
            <p className="truncate text-[13px] leading-5 font-medium text-foreground">{title}</p>
            {task.goal ? (
              <p className="mt-0.5 line-clamp-1 text-[11px] leading-4 text-muted-foreground">{task.goal}</p>
            ) : null}
          </div>
        </CardHeader>
        <CardContent className="space-y-3 px-4">
          {stateError ? (
            <div
              role="alert"
              data-testid="overview-state-error"
              className="flex items-start gap-2 rounded-[var(--radius-control)] border border-[var(--glass-danger)] bg-[var(--glass-panel-solid)] px-3 py-2 text-[12px] leading-5 text-foreground"
            >
              <AlertTriangleIcon
                className="mt-0.5 size-4 shrink-0 text-[var(--glass-danger)]"
                aria-hidden="true"
              />
              <span className="min-w-0 break-words">
                {t("current.stateError", { message: stateError })}
              </span>
            </div>
          ) : null}
          {stateLoading ? (
            <div
              role="status"
              data-testid="overview-state-loading"
              className="flex items-center gap-2 text-[12px] leading-5 text-muted-foreground"
            >
              <LoaderCircle
                className="size-3.5 shrink-0 animate-spin motion-reduce:animate-none"
                aria-hidden="true"
              />
              <span>{t("current.stateLoading")}</span>
            </div>
          ) : null}
          {showMissing ? (
            <p data-testid="overview-state-missing" className="text-[12px] leading-5 text-muted-foreground">
              {t("current.stateMissing")}
            </p>
          ) : null}
          <div className="grid min-w-0 grid-cols-1 gap-3 xl:grid-cols-[minmax(0,0.92fr)_minmax(0,1.08fr)]">
            <BudgetBlock budget={model.budget} />
            <dl className="grid min-w-0 grid-cols-2 gap-x-4 gap-y-2 sm:grid-cols-4">
              <RunField label={t("current.mode")}>{modeLabel}</RunField>
              <RunField label={ts("converge.title")}>{convergenceLabel}</RunField>
              <RunField label={ts("kpi.steps")}>{stepsLabel}</RunField>
              <RunField label={ts("kpi.frontier")}>{frontierLabel}</RunField>
              <RunField label={ts("guard.stalled")}>{stalledLabel}</RunField>
              <RunField label={ts("guard.bans")}>{bannedLabel}</RunField>
              <RunField label={ts("guard.restarts")}>{restartsLabel}</RunField>
              <RunField label={t("current.trace")} testId="overview-trace-count">
                {traceLabel}
                {traceTruncated ? (
                  <span data-testid="overview-trace-truncated" className="ml-1.5 text-[var(--glass-warn)]">
                    {t("current.truncated")}
                  </span>
                ) : null}
              </RunField>
            </dl>
          </div>
        </CardContent>
      </Card>
    </section>
  );
}

function RecentTasksCard({ tasks }: { tasks: Task[] }) {
  const t = useTranslations("overview");
  const tStatus = useTranslations("status");
  return (
    <Card data-testid="overview-recent" className="gap-1.5 py-3">
      <CardHeader className="px-4">
        <div className="flex items-center justify-between gap-2">
          <CardTitle className="text-sm">{t("recent.title")}</CardTitle>
          <Button asChild variant="ghost" size="sm">
            <Link href="/function/tasks" prefetch={false}>
              {t("recent.viewAll")}
              <ArrowRightIcon className="size-3.5" aria-hidden="true" />
            </Link>
          </Button>
        </div>
        <CardDescription className="text-[11px] leading-4">{t("recent.desc")}</CardDescription>
      </CardHeader>
      <CardContent className="px-0">
        <ul aria-label={t("recent.title")} className="divide-y divide-border border-t border-border">
          {tasks.map((task) => {
            const title =
              task.name?.trim() || task.description?.trim() || t("recent.untitled");
            const statusKey = `task.${task.status}`;
            const statusLabel = tStatus.has(statusKey) ? tStatus(statusKey) : task.status;
            const updated = formatUpdatedAt(task);
            return (
              <li key={task.id}>
                <Link
                  href={`/function/tasks/detail?id=${encodeURIComponent(task.id)}`}
                  prefetch={false}
                  data-testid="overview-recent-row"
                  data-task-id={task.id}
                  className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 px-4 py-2 transition-colors hover:bg-[var(--glass-hover)] focus-visible:outline-2 focus-visible:outline-[var(--glass-accent)] sm:grid-cols-[minmax(0,1fr)_auto_auto]"
                >
                  <span className="min-w-0">
                    <strong className="block truncate text-[13px] leading-5 font-medium text-foreground">
                      {title}
                    </strong>
                    <span className="mt-0.5 block truncate text-[11px] leading-4 text-muted-foreground">
                      {task.goal || t("recent.noGoal")}
                    </span>
                  </span>
                  <span
                    data-status={task.status}
                    className="inline-flex items-center gap-1.5 text-[11px] leading-4 whitespace-nowrap text-foreground"
                  >
                    <span
                      className={cn("size-1.5 shrink-0 rounded-full", taskStatusDotClass(task.status))}
                      aria-hidden="true"
                    />
                    {statusLabel}
                  </span>
                  <span className="font-mono text-[11px] leading-4 text-muted-foreground tabular-nums">
                    {updated || t("recent.noTime")}
                  </span>
                </Link>
              </li>
            );
          })}
        </ul>
      </CardContent>
    </Card>
  );
}

function TimelineSection({
  state,
  error,
  loading,
  runHref,
}: {
  state: SapperState | null;
  error: string | null;
  loading: boolean;
  runHref: string;
}) {
  const t = useTranslations("overview");
  return (
    <section aria-label={t("timeline.title")} className="flex min-w-0 flex-col">
      <IntentBudgetTimelinePanel
        state={state}
        error={error}
        loading={loading}
        maxRows={OVERVIEW_TIMELINE_LIMIT}
      />
      <div className="mt-1.5 flex justify-end">
        <Link
          href={runHref}
          prefetch={false}
          data-testid="overview-view-run"
          className="inline-flex items-center gap-1 rounded-[var(--radius-tag)] px-1.5 py-1 text-[12px] leading-4 text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-[var(--glass-accent)]"
        >
          {t("timeline.viewRun")}
          <ArrowRightIcon className="size-3.5" aria-hidden="true" />
        </Link>
      </div>
    </section>
  );
}

function AttentionCard({
  items,
  currentTaskId,
}: {
  items: OverviewAttentionItem[];
  currentTaskId: string | null;
}) {
  const t = useTranslations("overview");

  const labelOf = (item: OverviewAttentionItem): string => {
    switch (item.kind) {
      case "failedTask":
        return t("attention.failedTask", { count: item.count });
      case "blocked":
        return t("attention.blocked", { count: item.count });
      case "denied":
        return t("attention.denied", { count: item.count });
      case "banned":
        return t("attention.banned", { count: item.count });
      case "budgetUntracked":
        return t("attention.budgetUntracked");
      case "budgetExhausted":
        return t("attention.budgetExhausted", { value: item.value ?? "" });
      case "traceTruncated":
        return t("attention.traceTruncated", { value: item.value ?? "" });
      default:
        return item.kind;
    }
  };

  const hrefOf = (item: OverviewAttentionItem): string => {
    switch (item.kind) {
      case "failedTask":
        return "/function/tasks";
      default:
        return currentTaskId ? `/sapper/run?id=${encodeURIComponent(currentTaskId)}` : "/sapper";
    }
  };

  return (
    <Card data-testid="overview-attention" className="gap-2 py-3">
      <CardHeader className="px-4">
        <div className="flex items-center justify-between gap-2">
          <CardTitle id="overview-attention-heading" className="flex items-center gap-1.5 text-sm">
            <ListChecksIcon className="size-4 text-muted-foreground" aria-hidden="true" />
            {t("attention.title")}
          </CardTitle>
          {items.length > 0 ? (
            <span className="stat text-[11px] text-muted-foreground">{items.length}</span>
          ) : null}
        </div>
      </CardHeader>
      <CardContent className="px-4">
        {items.length === 0 ? (
          <p data-testid="overview-attention-empty" className="text-[12px] leading-5 text-muted-foreground">
            {t("attention.empty")}
          </p>
        ) : (
          <ul className="grid gap-1.5 md:grid-cols-2">
            {items.map((item) => (
              <li
                key={item.key}
                data-testid="overview-attention-item"
                data-kind={item.kind}
                className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 rounded-[var(--radius-control)] border border-border bg-[var(--glass-panel-solid)] px-2.5 py-1.5"
              >
                <span
                  className={cn("size-1.5 shrink-0 rounded-full", attentionDotClass(item.kind))}
                  aria-hidden="true"
                />
                <strong className="text-[12px] leading-5 font-medium text-foreground">
                  {labelOf(item)}
                </strong>
                <span className="min-w-0 font-mono text-[10px] leading-4 break-all text-muted-foreground">
                  {item.refs.length > 0 ? item.refs.join(" · ") : t("attention.refMissing")}
                </span>
                <Link
                  href={hrefOf(item)}
                  prefetch={false}
                  className="ml-auto inline-flex items-center gap-0.5 rounded-[var(--radius-tag)] px-1 py-0.5 text-[11px] leading-4 text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-[var(--glass-accent)]"
                >
                  {t("attention.open")}
                  <ChevronRightIcon className="size-3" aria-hidden="true" />
                </Link>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}

export function OperationsOverview() {
  const t = useTranslations("overview");

  const [phase, setPhase] = React.useState<LoadPhase>("loading");
  const [tasks, setTasks] = React.useState<Task[]>([]);
  const [activeId, setActiveId] = React.useState("");
  const [error, setError] = React.useState<string | null>(null);
  const [state, setState] = React.useState<SapperState | null>(null);
  const [stateTaskId, setStateTaskId] = React.useState("");
  const [statePhase, setStatePhase] = React.useState<StatePhase>("idle");
  const [stateError, setStateError] = React.useState<string | null>(null);
  const [lastRefreshed, setLastRefreshed] = React.useState<Date | null>(null);
  const [refreshing, setRefreshing] = React.useState(false);
  const requestSeq = React.useRef(0);
  const stateTaskIdRef = React.useRef("");

  const load = React.useCallback(async (mode: "initial" | "refresh") => {
    const seq = requestSeq.current + 1;
    requestSeq.current = seq;
    if (mode === "refresh") setRefreshing(true);
    else setPhase("loading");
    setError(null);

    let listed: { tasks: Task[]; active: string };
    try {
      listed = await api.tasks();
    } catch (err) {
      if (seq !== requestSeq.current) return;
      setError(errorText(err, "GET /api/tasks"));
      setPhase("error");
      setTasks([]);
      setActiveId("");
      stateTaskIdRef.current = "";
      setState(null);
      setStateTaskId("");
      setStatePhase("idle");
      setStateError(null);
      setRefreshing(false);
      return;
    }
    if (seq !== requestSeq.current) return;

    const list = Array.isArray(listed.tasks) ? listed.tasks : [];
    const nextActive = typeof listed.active === "string" ? listed.active : "";
    setTasks(list);
    setActiveId(nextActive);

    if (list.length === 0) {
      setPhase("empty");
      stateTaskIdRef.current = "";
      setState(null);
      setStateTaskId("");
      setStatePhase("idle");
      setStateError(null);
      setLastRefreshed(new Date());
      setRefreshing(false);
      return;
    }

    const current = pickCurrentTask(list, nextActive);
    if (!current) {
      setPhase("ready");
      setStatePhase("idle");
      setRefreshing(false);
      return;
    }

    setPhase("ready");
    if (stateTaskIdRef.current !== current.id) {
      stateTaskIdRef.current = current.id;
      setState(null);
      setStateTaskId("");
    }
    setStatePhase("loading");
    setStateError(null);

    try {
      const nextState = await api.sapperState(current.id);
      if (seq !== requestSeq.current) return;
      stateTaskIdRef.current = current.id;
      setState(nextState);
      setStateTaskId(current.id);
      setStatePhase("ready");
    } catch (err) {
      if (seq !== requestSeq.current) return;
      stateTaskIdRef.current = "";
      setState(null);
      setStateTaskId("");
      setStatePhase("error");
      setStateError(errorText(err, "GET /api/sapper/state"));
    }

    if (seq === requestSeq.current) {
      setLastRefreshed(new Date());
      setRefreshing(false);
    }
  }, []);

  React.useEffect(() => {
    void load("initial");
  }, [load]);

  const model = React.useMemo<OperationsOverviewModel | null>(() => {
    if (phase !== "ready" || tasks.length === 0) return null;
    const current = pickCurrentTask(tasks, activeId);
    const usableState = state && current && stateTaskId === current.id ? state : null;
    return buildOperationsOverview({ tasks, state: usableState, activeId });
  }, [phase, tasks, state, stateTaskId, activeId]);

  const currentTask = model?.currentTask ?? null;
  const currentState = currentTask && state && stateTaskId === currentTask.id ? state : null;
  const stateErrorForPanel = statePhase === "error" ? stateError : null;
  const stateLoading = phase === "ready" && statePhase === "loading" && !currentState;
  const runHref = currentTask ? `/sapper/run?id=${encodeURIComponent(currentTask.id)}` : "/sapper";
  const refreshDisabled = phase === "loading" || refreshing;

  return (
    <PageShell
      title={t("title")}
      description={t("description")}
      actions={
        <>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void load("refresh")}
            disabled={refreshDisabled}
            data-testid="overview-refresh"
          >
            <RefreshCwIcon
              className={cn(
                "size-3.5",
                refreshing && "animate-spin motion-reduce:animate-none",
              )}
              aria-hidden="true"
            />
            {t("refresh")}
          </Button>
          <Button asChild size="sm">
            <Link href="/function/tasks" prefetch={false} data-testid="overview-new-task">
              <PlusIcon className="size-3.5" aria-hidden="true" />
              {t("newTask")}
            </Link>
          </Button>
        </>
      }
    >
      <div className="h-full min-h-0 overflow-auto">
        <div className="mx-auto flex w-full max-w-[1440px] flex-col gap-2.5 p-3 pb-6 md:p-4">
          {phase === "loading" ? <LoadingPanel /> : null}
          {phase === "error" ? (
            <ErrorPanel message={error} onRetry={() => void load("initial")} />
          ) : null}
          {phase === "empty" ? <EmptyPanel /> : null}
          {phase === "ready" && model ? (
            <>
              <SummaryCards summary={model.summary} lastRefreshed={lastRefreshed} />
              <CurrentRunCard
                model={model}
                state={currentState}
                stateError={stateErrorForPanel}
                stateLoading={stateLoading}
              />
              <div className="grid min-w-0 gap-3 xl:grid-cols-[minmax(0,0.95fr)_minmax(0,1.05fr)]">
                <RecentTasksCard tasks={model.recentTasks} />
                <TimelineSection
                  state={currentState}
                  error={stateErrorForPanel}
                  loading={stateLoading}
                  runHref={runHref}
                />
              </div>
              <AttentionCard items={model.attention} currentTaskId={currentTask?.id ?? null} />
            </>
          ) : null}
        </div>
      </div>
    </PageShell>
  );
}
