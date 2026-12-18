"use client";

import * as React from "react";

import { Loader2Icon, TriangleAlertIcon } from "lucide-react";
import { useTranslations } from "next-intl";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ScrollArea } from "@/components/ui/scroll-area";
import {
  actionGroupCounts,
  canonicalActionCount,
  coverageNumbers,
  uncoveredSet,
  type ActionCoverage,
  type ActionGroup,
  type ActionSpec,
} from "@/lib/action-space";
import { api } from "@/lib/api";
import { cn } from "@/lib/utils";

type LoadState =
  | { state: "loading" }
  | { state: "error"; message: string }
  | { state: "ready"; actions: ActionSpec[]; coverage?: ActionCoverage };

// 动作清单来自 GET /api/sapper/actions（Go 侧 specs 表）。
// 前端不保存 kind 副本：接口读不到就明确报错，不拿硬编码清单顶替。
//
// 视觉（设计语言 §7）：颜色只活在两处 —— 蓝点 = 只读/正常，红点 = 需人工放行。
// 未实装不是错误，是「未知」：ink-3 文字 + 虚线，不上红色。
export function ActionSpacePanel() {
  const t = useTranslations("sapper");
  const [group, setGroup] = React.useState<ActionGroup | "all">("all");
  const [load, setLoad] = React.useState<LoadState>({ state: "loading" });

  React.useEffect(() => {
    let alive = true;
    api
      .sapperActions()
      .then((res) => {
        if (alive) setLoad({ state: "ready", actions: res.actions ?? [], coverage: res.coverage });
      })
      .catch((error: unknown) => {
        if (alive) {
          setLoad({ state: "error", message: error instanceof Error ? error.message : String(error) });
        }
      });
    return () => {
      alive = false;
    };
  }, []);

  const actions = load.state === "ready" ? load.actions : [];
  const counts = React.useMemo(() => actionGroupCounts(actions), [actions]);
  const canonical = React.useMemo(() => canonicalActionCount(actions), [actions]);
  // 覆盖度只读后端给的数，前端不重算；接口没给就显示「—」而不是 0/0。
  const coverage = load.state === "ready" ? coverageNumbers(load.coverage) : null;
  const uncovered = React.useMemo(
    () => uncoveredSet(load.state === "ready" ? load.coverage : undefined),
    [load],
  );
  const visible = group === "all" ? actions : actions.filter((item) => item.group === group);

  return (
    <Card className="min-h-0 gap-2 py-3">
      <CardHeader className="px-3">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <CardTitle className="flex items-center gap-2 text-sm font-medium">
              {t("actionSpace.title")}
              <Badge variant="outline" className="stat text-[10px] tracking-normal normal-case">
                {coverage ? t("actionSpace.coverage", { have: coverage.have, total: coverage.total }) : "—"}
              </Badge>
            </CardTitle>
            <CardDescription className="mt-1 text-[11px] leading-4">{t("actionSpace.hint")}</CardDescription>
          </div>
          <div className="stat shrink-0 text-right text-[10px] text-muted-foreground">
            <div>{t("actionSpace.canonical", { count: load.state === "ready" ? canonical : "—" })}</div>
            <div>{t("actionSpace.compat", { count: load.state === "ready" ? actions.length - canonical : "—" })}</div>
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-2 px-3">
        {/* 动作族分组标题：11px 大写 --ink-3，选中才回到 --ink + 1px 蓝刻线 */}
        <div className="flex h-7 flex-wrap items-center gap-1 border-b border-[color:var(--line)]" role="toolbar" aria-label={t("actionSpace.filterLabel")}>
          <Button
            size="sm"
            variant="ghost"
            className={cn(
              "stat h-full rounded-none border-0 border-b border-transparent px-2 text-[10px] uppercase tracking-[.12em]",
              group === "all"
                ? "border-b-[var(--brand-blue)] text-foreground"
                : "text-muted-foreground",
            )}
            onClick={() => setGroup("all")}
            disabled={load.state !== "ready"}
          >
            {t("actionSpace.all")}
          </Button>
          {counts.map((item) => (
            <Button
              key={item.group}
              size="sm"
              variant="ghost"
              className={cn(
                "stat h-full gap-1.5 rounded-none border-0 border-b border-transparent px-2 text-[10px] uppercase tracking-[.12em]",
                group === item.group
                  ? "border-b-[var(--brand-blue)] text-foreground"
                  : "text-muted-foreground",
              )}
              onClick={() => setGroup(item.group)}
              disabled={load.state !== "ready"}
            >
              {t(`actionSpace.groups.${item.group}`)}
              <span className="text-[10px] text-muted-foreground">{item.count}</span>
            </Button>
          ))}
        </div>
        <ScrollArea className="h-[176px] pr-2">
          <div>
            {load.state === "loading" && (
              <div className="flex items-center justify-center gap-1.5 py-6 text-[11px] text-muted-foreground">
                <Loader2Icon className="size-3 animate-spin" />
                {t("actionSpace.loading")}
              </div>
            )}
            {load.state === "error" && (
              <div className="flex items-start gap-1.5 rounded-[2px] border border-dashed border-[color:var(--line-strong)] px-2 py-1.5 text-[11px]">
                <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" />
                <div className="min-w-0">
                  <div>{t("actionSpace.unavailable")}</div>
                  <div className="truncate text-[10px] text-muted-foreground" title={load.message}>
                    {load.message}
                  </div>
                </div>
              </div>
            )}
            {load.state === "ready" && !visible.length && (
              <div className="py-5 text-center text-[11px] text-muted-foreground">{t("actionSpace.empty")}</div>
            )}
            {load.state === "ready" &&
              visible.map((item) => {
                const compatibility = Boolean(item.alias_of);
                const unimplemented = uncovered.has(item.kind);
                return (
                  <div
                    key={item.kind}
                    className={cn(
                      "flex h-[34px] items-center gap-2 border-b border-[color:var(--line)] px-1 text-[11px] last:border-b-0",
                      unimplemented && "text-muted-foreground",
                    )}
                  >
                    {/* 状态只给点：实心红 = 会改变目标（需放行）；空心 = 只读；虚线 = 未实装 */}
                    {item.mutating ? (
                      <span
                        aria-label={t("actionSpace.mutating")}
                        title={t("actionSpace.mutating")}
                        className="size-[4px] shrink-0 rounded-full bg-[var(--glass-danger)]"
                      />
                    ) : (
                      <span
                        aria-label={t("actionSpace.readOnly")}
                        title={t("actionSpace.readOnly")}
                        className={cn(
                          "size-[4px] shrink-0 rounded-full",
                          unimplemented
                            ? "border border-dashed border-[var(--text-3)]"
                            : "border border-[var(--ink-2)]",
                        )}
                      />
                    )}
                    <span className="min-w-0 flex-1 truncate font-mono">{item.kind}</span>
                    <span className="stat shrink-0 text-[10px] text-[var(--text-3)]">{item.executor}</span>
                    {unimplemented && (
                      <span
                        className="shrink-0 rounded-[2px] border border-dashed border-[color:var(--line-strong)] px-1 text-[9px] text-muted-foreground"
                        title={t("actionSpace.uncoveredCount", { count: uncovered.size })}
                      >
                        {t("actionSpace.notImplemented")}
                      </span>
                    )}
                    {compatibility && (
                      <span className="shrink-0 text-[10px] text-muted-foreground">
                        {t("actionSpace.compatShort")} {item.alias_of}
                      </span>
                    )}
                  </div>
                );
              })}
          </div>
        </ScrollArea>
        <div className="flex flex-wrap items-center justify-between gap-1.5 border-t border-[color:var(--line)] pt-2 text-[10px] text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <span className="size-[5px] rounded-full border border-[var(--ink-2)]" aria-hidden="true" />
            <span className="size-[5px] rounded-full bg-[var(--glass-danger)]" aria-hidden="true" />
            {t("actionSpace.footer")}
          </span>
          {uncovered.size > 0 && (
            <span className="stat shrink-0">{t("actionSpace.uncoveredCount", { count: uncovered.size })}</span>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
