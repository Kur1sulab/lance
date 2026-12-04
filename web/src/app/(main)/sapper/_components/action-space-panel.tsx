"use client";

import * as React from "react";

import {
  ActivityIcon,
  ChevronRightIcon,
  CircleDotIcon,
  Loader2Icon,
  ShieldAlertIcon,
  ShieldCheckIcon,
  TriangleAlertIcon,
} from "lucide-react";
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

const GROUP_TONE: Record<ActionGroup, string> = {
  recon: "text-slate-500",
  scan: "text-blue-500",
  verify: "text-emerald-500",
  mutate: "text-amber-500",
  post: "text-orange-500",
  meta: "text-violet-500",
};

type LoadState =
  | { state: "loading" }
  | { state: "error"; message: string }
  | { state: "ready"; actions: ActionSpec[]; coverage?: ActionCoverage };

// 动作清单来自 GET /api/sapper/actions（Go 侧 specs 表）。
// 前端不保存 kind 副本：接口读不到就明确报错，不拿硬编码清单顶替。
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
            <CardTitle className="flex items-center gap-2 text-sm">
              <ActivityIcon className="size-4 text-emerald-500" />
              {t("actionSpace.title")}
              <Badge variant="secondary" className="font-mono text-[10px]">
                {coverage ? t("actionSpace.coverage", { have: coverage.have, total: coverage.total }) : "—"}
              </Badge>
            </CardTitle>
            <CardDescription className="mt-1 text-[11px]">{t("actionSpace.hint")}</CardDescription>
          </div>
          <div className="shrink-0 text-right text-[10px] text-muted-foreground">
            <div>{t("actionSpace.canonical", { count: load.state === "ready" ? canonical : "—" })}</div>
            <div>{t("actionSpace.compat", { count: load.state === "ready" ? actions.length - canonical : "—" })}</div>
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-2 px-3">
        <div className="flex flex-wrap gap-1" role="toolbar" aria-label={t("actionSpace.filterLabel")}>
          <Button
            size="sm"
            variant={group === "all" ? "secondary" : "ghost"}
            className="h-6 px-2 text-[10px]"
            onClick={() => setGroup("all")}
            disabled={load.state !== "ready"}
          >
            {t("actionSpace.all")}
          </Button>
          {counts.map((item) => (
            <Button
              key={item.group}
              size="sm"
              variant={group === item.group ? "secondary" : "ghost"}
              className="h-6 gap-1 px-2 text-[10px]"
              onClick={() => setGroup(item.group)}
              disabled={load.state !== "ready"}
            >
              <span className={cn("size-1.5 rounded-full bg-current", GROUP_TONE[item.group])} />
              {t(`actionSpace.groups.${item.group}`)}
              <span className="font-mono tabular-nums">{item.count}</span>
            </Button>
          ))}
        </div>
        <ScrollArea className="h-[176px] pr-2">
          <div className="space-y-1">
            {load.state === "loading" && (
              <div className="flex items-center justify-center gap-1.5 py-6 text-[11px] text-muted-foreground">
                <Loader2Icon className="size-3 animate-spin" />
                {t("actionSpace.loading")}
              </div>
            )}
            {load.state === "error" && (
              <div className="flex items-start gap-1.5 rounded-md border border-amber-500/40 px-2 py-1.5 text-[11px] text-amber-500">
                <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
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
                      "flex items-center gap-2 rounded-md border border-border/60 px-2 py-1.5 text-[11px]",
                      unimplemented && "border-dashed text-muted-foreground",
                    )}
                  >
                    {item.mutating ? (
                      <ShieldAlertIcon className="size-3.5 shrink-0 text-amber-500" aria-label={t("actionSpace.mutating")} />
                    ) : (
                      <ShieldCheckIcon
                        className={cn("size-3.5 shrink-0", unimplemented ? "text-muted-foreground/60" : "text-emerald-500")}
                        aria-label={t("actionSpace.readOnly")}
                      />
                    )}
                    <span className={cn("min-w-0 flex-1 truncate font-mono", unimplemented && "text-muted-foreground")}>
                      {item.kind}
                    </span>
                    <span className="shrink-0 text-muted-foreground/70">{item.executor}</span>
                    {unimplemented && (
                      <span
                        className="shrink-0 rounded-sm border border-border px-1 text-[9px] text-muted-foreground"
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
                    <ChevronRightIcon className="size-3 shrink-0 text-muted-foreground/50" />
                  </div>
                );
              })}
          </div>
        </ScrollArea>
        <div className="flex flex-wrap items-center justify-between gap-1.5 border-t border-border/60 pt-2 text-[10px] text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <CircleDotIcon className="size-3 text-emerald-500" />
            {t("actionSpace.footer")}
          </span>
          {uncovered.size > 0 && (
            <span className="shrink-0 tabular-nums">{t("actionSpace.uncoveredCount", { count: uncovered.size })}</span>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
