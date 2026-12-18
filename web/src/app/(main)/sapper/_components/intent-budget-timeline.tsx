"use client";

import * as React from "react";

import { useTranslations } from "next-intl";

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { buildIntentBudgetTimeline, type IntentBudgetTimelineEntry } from "@/lib/intent-budget-timeline";
import type { SapperState } from "@/lib/types";

const MAX_ROWS = 200;

export interface IntentBudgetTimelinePanelProps {
  state: SapperState | null;
  error?: string | null;
  loading?: boolean;
  /** 最多展示最近 N 条；总览页用它收成紧凑时间线。默认 200。 */
  maxRows?: number;
}

/**
 * 任务运行页的预算时间线：输入真实 /api/sapper/state（graph/trace/denied/
 * metrics/convergence/policy），不写死任何数字。刷新或切换到另一个任务/快照时
 * state 引用变化，投影与 UI 随之重算。
 *
 * 所有标题、列名、kind/status、guard/budget 标签都走 sapper.timeline.* 四语言键；
 * 事件正文保留后端事实/意图的真实文本，不在这里翻译。
 */
export function IntentBudgetTimelinePanel({ state, error, loading = false, maxRows }: IntentBudgetTimelinePanelProps) {
  const t = useTranslations("sapper");

  const entries = React.useMemo<IntentBudgetTimelineEntry[]>(() => {
    if (!state) return [];
    return buildIntentBudgetTimeline({ snapshot: state, activity: state.trace, metrics: state.metrics });
  }, [state]);

  const budget = React.useMemo(() => {
    for (let i = entries.length - 1; i >= 0; i -= 1) {
      if (entries[i].kind === "budget") return entries[i];
    }
    return null;
  }, [entries]);

  const rowLimit =
    typeof maxRows === "number" && Number.isFinite(maxRows) && maxRows >= 1
      ? Math.min(MAX_ROWS, Math.floor(maxRows))
      : MAX_ROWS;
  const shown = entries.length > rowLimit ? entries.slice(-rowLimit) : entries;
  const traceShown = state?.trace?.length ?? 0;
  const traceTotal = typeof state?.trace_total === "number" ? state.trace_total : traceShown;
  const traceTruncated = Boolean(state?.trace_truncated) || traceTotal > traceShown;

  const kindLabel = (kind: string): string => {
    const key = `timeline.kinds.${kind}`;
    return t.has(key) ? t(key) : kind;
  };

  const statusLabel = (status: string): string => {
    const key = `timeline.statuses.${status}`;
    return t.has(key) ? t(key) : status;
  };

  const displayLabel = (entry: IntentBudgetTimelineEntry): string => {
    if (entry.kind === "budget") {
      if (entry.status === "untracked") return t("timeline.budgetUntracked");
      if (entry.status === "unbounded") return t("timeline.budgetUnbounded");
      if (entry.evidence_ref.startsWith("convergence:")) {
        return t("timeline.budgetConvergence", { value: entry.label });
      }
      if (entry.status === "exhausted") return t("timeline.budgetExhausted", { value: entry.label });
      return t("timeline.budgetValue", { value: entry.label });
    }
    if (entry.evidence_ref.startsWith("guard:ban:")) {
      return t("timeline.guardBan", { family: entry.label });
    }
    return entry.label;
  };

  const budgetSummary = budget
    ? displayLabel(budget)
    : entries.length === 0
      ? t("timeline.budgetUntracked")
      : t("timeline.budgetUntracked");

  return (
    <Card className="timeline-panel gap-2 py-3" data-testid="intent-budget-timeline">
      <CardHeader className="px-3">
        <CardTitle className="flex items-center justify-between gap-2 text-sm">
          <span>{t("timeline.title")}</span>
          <span className="text-[11px] font-normal text-muted-foreground tabular-nums">
            {t("timeline.rowCount", { shown: entries.length ? shown.length : 0, total: entries.length })}
          </span>
        </CardTitle>
        <CardDescription className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px]">
          <span>{budgetSummary}</span>
          {traceTruncated && (
            <span data-testid="timeline-truncated" className="text-[var(--glass-warn)]">
              {t("timeline.truncated", { shown: traceShown, total: traceTotal })}
            </span>
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className="px-0">
        {error ? (
          <div role="alert" className="timeline-error px-3" data-testid="timeline-error">
            {t("timeline.error")} · {error}
          </div>
        ) : loading && !state ? (
          <div className="timeline-empty px-3">{t("timeline.loading")}</div>
        ) : entries.length === 0 ? (
          <div className="timeline-empty px-3" data-testid="timeline-empty">
            {t("timeline.empty")}
          </div>
        ) : (
          <div className="timeline-scroll">
            <table className="timeline-table">
              <thead>
                <tr>
                  <th className="px-2">{t("timeline.columns.ts")}</th>
                  <th className="px-2">{t("timeline.columns.kind")}</th>
                  <th className="px-2">{t("timeline.columns.label")}</th>
                  <th className="px-2">{t("timeline.columns.status")}</th>
                  <th className="px-2 text-right">{t("timeline.columns.budgetLeft")}</th>
                  <th className="px-2">{t("timeline.columns.evidenceRef")}</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((entry, index) => (
                  <tr
                    key={`${entry.kind}-${entry.evidence_ref}-${entry.ts}-${index}`}
                    data-testid="timeline-row"
                    data-kind={entry.kind}
                  >
                    <td className="whitespace-nowrap px-2 font-mono text-[10px] text-muted-foreground" title={entry.ts}>
                      {entry.ts || "—"}
                    </td>
                    <td className="px-2">
                      <span className="timeline-kind">{kindLabel(entry.kind)}</span>
                    </td>
                    <td className="px-2">{displayLabel(entry)}</td>
                    <td className="whitespace-nowrap px-2">{statusLabel(entry.status)}</td>
                    <td className="timeline-num px-2">{entry.budget_left}</td>
                    <td className="timeline-ref px-2">{entry.evidence_ref}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CardContent>
    </Card>
  );
}