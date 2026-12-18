"use client";

// 事实图控制面 · 循环控制台
//
// 这一页看的是「谁在做决策」而不是「做了什么」：原生平台 的 planner 仍然负责想方向，
// 但它只是提案方——前置事实齐全、承诺三件套完整的提案才进前沿（sapper gate）。
// 页面上每个数字都能在后端 sidecar（data/sapper/<task>.json）里逐条核对。
import * as React from "react";

import dynamic from "next/dynamic";
import Link from "next/link";

import {
  ActivityIcon,
  AlertTriangleIcon,
  ArrowLeftIcon,
  BanIcon,
  DownloadIcon,
  FileWarningIcon,
  GitBranchIcon,
  HeartPulseIcon,
  PauseIcon,
  PlayIcon,
  PlusIcon,
  RefreshCwIcon,
  RotateCcwIcon,
  ShieldCheckIcon,
  TargetIcon,
} from "lucide-react";
import { useTranslations } from "next-intl";
import { toast } from "sonner";

import { PageShell } from "@/components/shell/page-shell";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Skeleton } from "@/components/ui/skeleton";
import { type Tone, toneClasses } from "@/lib/status";
import { api } from "@/lib/api";
import type { SapperIntent, SapperState } from "@/lib/types";
import { cn } from "@/lib/utils";

import { ActionSpacePanel } from "../_components/action-space-panel";
import { EvidenceGatePanel } from "../_components/evidence-gate-panel";
import { IntentBudgetTimelinePanel } from "../_components/intent-budget-timeline";
import { ProposalDialog } from "../_components/proposal-dialog";

// react-flow 必须只在客户端跑（静态导出下 SSR 会碰到 window）。
const FactGraph = dynamic(() => import("../_components/fact-graph").then((m) => m.FactGraph), {
  ssr: false,
  loading: () => <Skeleton className="h-[520px] w-full" />,
});

// 原生平台 原生的探索图（资产/目标/意图/事实/发现），与事实图并列成一个 Tab。
const NativeGraph = dynamic(() => import("../_components/native-graph").then((m) => m.NativeGraph), {
  ssr: false,
  loading: () => <Skeleton className="h-[520px] w-full" />,
});

// 族别不靠颜色区分：统一 ink-2 + 1px 边，靠文字与位置读。
const FAMILY_TONE: Record<string, Tone> = {
  recon: "slate",
  auth: "slate",
  web: "slate",
  inject: "slate",
  post: "slate",
  cred: "slate",
  pivot: "slate",
};

function Chip({ tone, children, className }: { tone: Tone; children: React.ReactNode; className?: string }) {
  return (
    <span
      className={cn(
        "inline-flex items-center rounded-[2px] border px-1.5 py-0.5 font-mono text-[10px] leading-4 tracking-[.08em] uppercase whitespace-nowrap",
        toneClasses[tone],
        className,
      )}
    >
      {children}
    </span>
  );
}

function Kpi({
  icon,
  label,
  value,
  hint,
  tone,
}: {
  icon: React.ReactNode;
  label: string;
  value: React.ReactNode;
  hint?: string;
  tone?: Tone;
}) {
  return (
    <Card className="gap-1 py-3">
      <CardContent className="px-3">
        <div className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
          {icon}
          <span className="truncate">{label}</span>
          {tone && tone !== "neutral" && (
            <span
              aria-hidden="true"
              className={cn(
                "ml-auto size-[4px] shrink-0 rounded-full",
                tone === "green" && "bg-[var(--glass-ok)]",
                tone === "red" && "bg-[var(--glass-danger)]",
                tone === "amber" && "border border-dashed border-[var(--ink-3)]",
              )}
            />
          )}
        </div>
        <div className="stat mt-1 text-xl leading-6 font-semibold text-foreground">{value}</div>
        {hint && <div className="mt-0.5 truncate text-[11px] text-muted-foreground">{hint}</div>}
      </CardContent>
    </Card>
  );
}

function pct(v: number) {
  return `${Math.round((Number.isFinite(v) ? v : 0) * 100)}%`;
}

export default function SapperPage() {
  const t = useTranslations("sapper");
  // 静态导出没有动态路由，任务 id 走 ?id=；在 effect 里读 location，
  // 避免 useSearchParams 在 prerender 阶段要求 Suspense 边界。
  const [taskID, setTaskID] = React.useState("");
  React.useEffect(() => {
    const id = new URLSearchParams(window.location.search).get("id") ?? "";
    setTaskID(id);
  }, []);
  const [state, setState] = React.useState<SapperState | null>(null);
  // 后端在 mock / 退化态下可能只给部分字段（实际踩到：graph 缺失导致 run 页白屏）。
  // 在这里补齐默认结构，页面各处就不用到处写 ?. ——缺的是数据，不该是崩溃。
  const normalizeState = React.useCallback((s: SapperState): SapperState => {
    const raw = s as unknown as Record<string, unknown>;
    const obj = (v: unknown) => (v && typeof v === "object" ? (v as Record<string, unknown>) : {});
    return {
      ...s,
      graph: {
        ...obj(raw.graph),
        facts: Array.isArray(obj(raw.graph).facts) ? (obj(raw.graph).facts as unknown[]) : [],
        intents: Array.isArray(obj(raw.graph).intents) ? (obj(raw.graph).intents as unknown[]) : [],
      },
      guard: {
        ...obj(raw.guard),
        stalled: Array.isArray(obj(raw.guard).stalled) ? (obj(raw.guard).stalled as unknown[]) : [],
        banned_list: Array.isArray(obj(raw.guard).banned_list) ? (obj(raw.guard).banned_list as unknown[]) : [],
      },
      policy: { stall_threshold: 0, max_strikes: 3, ...obj(raw.policy) },
      frontier: {
        ready: Array.isArray(obj(raw.frontier).ready) ? (obj(raw.frontier).ready as unknown[]) : [],
        blocked: Array.isArray(obj(raw.frontier).blocked) ? (obj(raw.frontier).blocked as unknown[]) : [],
      },
      families: Array.isArray(raw.families) ? raw.families : [],
      denied: Array.isArray(raw.denied) ? raw.denied : [],
    } as unknown as SapperState;
  }, []);
  const [paused, setPaused] = React.useState(false);
  const [loading, setLoading] = React.useState(true);
  const [err, setErr] = React.useState<string | null>(null);
  const [proposalOpen, setProposalOpen] = React.useState(false);
  const [busy, setBusy] = React.useState(false);

  const load = React.useCallback(
    async (id: string, quiet = false) => {
      if (!quiet) setLoading(true);
      try {
        const s = await api.sapperState(id || undefined);
        setState(normalizeState(s));
        setPaused(Boolean((s as unknown as { paused?: boolean }).paused));
        setErr(null);
      } catch (e) {
        setErr(e instanceof Error ? e.message : String(e));
      } finally {
        setLoading(false);
      }
    },
    [],
  );

  React.useEffect(() => {
    void load(taskID);
    // 8 秒轮询：控制面状态由 worker/planner 在后台推进，页面要能自己跟上。
    const timer = setInterval(() => {
      if (typeof document !== "undefined" && document.hidden) return;
      void load(taskID, true);
    }, 8000);
    return () => clearInterval(timer);
  }, [taskID, load]);

  const m = state?.metrics;
  const conv = state?.convergence;
  const coveredCount = conv?.covered?.length ?? 0;
  const totalClasses = coveredCount + (conv?.untested?.length ?? 0);

  async function onRestart() {
    setBusy(true);
    try {
      const r = await api.sapperRestart(taskID || undefined, t("restartReason"));
      toast.success(t("toast.restarted", { epoch: r.restart.epoch }));
      await load(taskID, true);
    } catch (e) {
      toast.error(t("toast.failed", { msg: e instanceof Error ? e.message : String(e) }));
    } finally {
      setBusy(false);
    }
  }

  async function onExport() {
    try {
      const r = await api.sapperExport(taskID || undefined);
      const blob = new Blob([r.markdown], { type: "text/markdown;charset=utf-8" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `sapper-${r.scope}.md`;
      a.click();
      URL.revokeObjectURL(url);
      toast.success(t("toast.exported"));
    } catch (e) {
      toast.error(t("toast.failed", { msg: e instanceof Error ? e.message : String(e) }));
    }
  }

  async function onTogglePause() {
    setBusy(true);
    try {
      await api.controlTask(taskID, paused ? "resume" : "pause");
      setPaused((v) => !v);
      toast.success(paused ? t("run.resumed") : t("run.pausedToast"));
      await load(taskID, true);
    } catch (e) {
      toast.error(t("toast.failed", { msg: e instanceof Error ? e.message : String(e) }));
    } finally {
      setBusy(false);
    }
  }

  async function onMode(mode: string) {
    try {
      await api.sapperMode(mode);
      toast.success(t("toast.modeChanged", { mode: t(`mode.${mode}`) }));
      await load(taskID, true);
    } catch (e) {
      toast.error(t("toast.failed", { msg: e instanceof Error ? e.message : String(e) }));
    }
  }

  return (
    <PageShell
      title={state?.task_name ? `${t("title")} · ${state.task_name}` : t("title")}
      description={state?.goal || t("desc")}
      actions={
        <div className="flex items-center gap-2">
          <Button asChild variant="ghost" size="sm" className="h-8">
            <Link href="/sapper">
              <ArrowLeftIcon className="size-3.5" />
              {t("run.back")}
            </Link>
          </Button>
          <Button variant="outline" size="sm" className="h-8" onClick={() => void onTogglePause()} disabled={busy}>
            {paused ? <PlayIcon className="size-3.5" /> : <PauseIcon className="size-3.5" />}
            {paused ? t("run.resume") : t("run.pause")}
          </Button>
          <Select value={state?.mode ?? "shadow"} onValueChange={onMode}>
            <SelectTrigger className="h-8 w-[132px] text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="off">{t("mode.off")}</SelectItem>
              <SelectItem value="shadow">{t("mode.shadow")}</SelectItem>
              <SelectItem value="gate">{t("mode.gate")}</SelectItem>
            </SelectContent>
          </Select>
          <Button variant="outline" size="sm" className="h-8" onClick={() => void load(taskID)} disabled={loading}>
            <RefreshCwIcon className={cn("size-3.5", loading && "animate-spin")} />
            {t("refresh")}
          </Button>
        </div>
      }
    >
      <div className="h-full min-h-0 overflow-auto">
        <div className="flex flex-col gap-3 p-3 pb-6">
          {err && (
            <Card className="border-destructive/40">
              <CardContent className="flex items-center gap-2 py-3 text-sm text-destructive">
                <AlertTriangleIcon className="size-4" />
                {err}
              </CardContent>
            </Card>
          )}

          {/* KPI 行：健康分是唯一综合指标，其余都可逐条回源 */}
          <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
            <Kpi
              icon={<HeartPulseIcon className="size-3.5" />}
              label={t("kpi.health")}
              value={m ? `${Math.round(m.health)}` : "—"}
              hint={m ? `${t("kpi.steps")} ${m.steps}/${state?.policy.budget_steps ?? 0}` : undefined}
              tone={m ? (m.health >= 70 ? "green" : m.health >= 45 ? "amber" : "red") : "neutral"}
            />
            <Kpi
              icon={<GitBranchIcon className="size-3.5" />}
              label={t("kpi.facts")}
              value={m?.facts ?? "—"}
              hint={m ? `${t("kpi.novelty")} ${pct(m.novelty_rate)}` : undefined}
            />
            <Kpi
              icon={<TargetIcon className="size-3.5" />}
              label={t("kpi.frontier")}
              value={m ? `${m.frontier_ready} / ${m.frontier_blocked}` : "—"}
              hint={t("kpi.frontierHint")}
            />
            <Kpi
              icon={<BanIcon className="size-3.5" />}
              label={t("kpi.strikes")}
              value={m ? `${state?.guard.stalled.length ?? 0} / ${state?.guard.banned_list.length ?? 0}` : "—"}
              hint={m ? `${t("kpi.restarts")} ${m.restarts}` : undefined}
              tone={m && m.family_bans > 0 ? "red" : "neutral"}
            />
            <Kpi
              icon={<FileWarningIcon className="size-3.5" />}
              label={t("kpi.falseClaim")}
              value={m ? pct(m.false_claim_rate) : "—"}
              hint={m ? `${m.false_claims}/${m.verify_calls} ${t("kpi.verifies")}` : undefined}
              tone={m && m.false_claim_rate > 0.3 ? "red" : "neutral"}
            />
            <Kpi
              icon={<ShieldCheckIcon className="size-3.5" />}
              label={t("kpi.coverage")}
              value={m ? `${coveredCount}/${totalClasses || 0}` : "—"}
              hint={m ? `${t("kpi.commitment")} ${pct(m.commitment_rate)}` : undefined}
              tone={conv?.converged ? "green" : "neutral"}
            />
          </div>

          <IntentBudgetTimelinePanel state={state} error={err} loading={loading} />

          <div className="grid min-h-0 gap-3 xl:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
            <Card className="gap-2 py-3">
              <CardHeader className="px-3">
                <CardTitle className="flex items-center gap-2 text-sm">
                  <GitBranchIcon className="size-4" />
                  {t("graph.title")}
                  <span className="text-[11px] font-normal text-muted-foreground">
                    {state?.graph.facts.length ?? 0} facts · {state?.graph.intents.length ?? 0} intents
                  </span>
                </CardTitle>
                <CardDescription className="text-[11px]">{t("graph.hint")}</CardDescription>
              </CardHeader>
              <CardContent className="px-0">
                <Tabs defaultValue="facts" className="gap-0">
                  <div className="flex items-center justify-between px-3 pb-2">
                    <TabsList className="h-7">
                      <TabsTrigger value="facts" className="text-xs">
                        {t("graph.tabFacts")}
                      </TabsTrigger>
                      <TabsTrigger value="native" className="text-xs">
                        {t("graph.tabNative")}
                      </TabsTrigger>
                    </TabsList>
                    <span className="text-[11px] text-muted-foreground">
                      {t("graph.nativeHint")}
                    </span>
                  </div>
                  <TabsContent value="facts">
                    {state ? (
                      <FactGraph nodes={state.graph.nodes} edges={state.graph.edges} />
                    ) : (
                      <Skeleton className="h-[520px] w-full" />
                    )}
                  </TabsContent>
                  <TabsContent value="native">
                    {taskID ? <NativeGraph taskId={taskID} /> : <Skeleton className="h-[520px] w-full" />}
                  </TabsContent>
                </Tabs>
              </CardContent>
            </Card>

            <div className="flex min-h-0 flex-col gap-3">
              <Card className="gap-2 py-3">
                <CardHeader className="px-3">
                  <CardTitle className="flex items-center gap-2 text-sm">
                    <ShieldCheckIcon className="size-4" />
                    {t("guard.title")}
                  </CardTitle>
                  <CardDescription className="text-[11px]">{t("guard.hint")}</CardDescription>
                </CardHeader>
                <CardContent className="space-y-2 px-3">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="text-[11px] text-muted-foreground">{t("guard.bans")}</span>
                    {state?.guard.banned_list.length ? (
                      state.guard.banned_list.map((fam) => (
                        <Chip key={fam} tone="red">
                          <BanIcon className="mr-1 size-3" />
                          {fam}
                        </Chip>
                      ))
                    ) : (
                      <span className="text-[11px] text-muted-foreground">{t("guard.noBans")}</span>
                    )}
                  </div>
                  <Separator />
                  <div className="grid grid-cols-2 gap-2 text-[11px] text-muted-foreground">
                    <div>
                      {t("guard.stallStreak")}
                      <span className="ml-1.5 font-semibold text-foreground tabular-nums">
                        {state?.guard.stall_streak ?? 0}/{state?.policy.stall_threshold ?? 0}
                      </span>
                    </div>
                    <div>
                      {t("guard.restarts")}
                      <span className="ml-1 font-semibold text-foreground tabular-nums">{state?.guard.restarts ?? 0}</span>
                    </div>
                  </div>
                  <Separator />
                  <div className="space-y-1">
                    {state?.guard.stalled.length ? (
                      state.guard.stalled.slice(0, 5).map((it) => (
                        <div key={it.id} className="flex items-center gap-2 text-[11px]">
                          <Chip tone={it.strikes >= (state?.policy.max_strikes ?? 3) ? "red" : "amber"}>
                            {it.strikes} {t("frontier.strikes")}
                          </Chip>
                          <span className="truncate text-muted-foreground">{it.desc}</span>
                        </div>
                      ))
                    ) : (
                      <div className="text-[11px] text-muted-foreground">{t("guard.empty")}</div>
                    )}
                  </div>
                  <div className="flex gap-2 pt-1">
                    <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => void onRestart()} disabled={busy}>
                      <RotateCcwIcon className="size-3.5" />
                      {t("restart")}
                    </Button>
                    <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => void onExport()}>
                      <DownloadIcon className="size-3.5" />
                      {t("export")}
                    </Button>
                    <Button size="sm" className="h-7 text-xs" onClick={() => setProposalOpen(true)}>
                      <PlusIcon className="size-3.5" />
                      {t("propose")}
                    </Button>
                  </div>
                </CardContent>
              </Card>

              <Card className="min-h-0 flex-1 gap-2 py-3">
                <CardHeader className="px-3">
                  <CardTitle className="flex items-center gap-2 text-sm">
                    <ActivityIcon className="size-4" />
                    {t("families.title")}
                  </CardTitle>
                </CardHeader>
                <CardContent className="px-3">
                  <div className="space-y-1">
                    {(state?.families ?? []).map((f) => (
                      <div key={f.family} className="flex items-center gap-2 text-[11px]">
                        <Chip tone={FAMILY_TONE[f.family] ?? "slate"}>{f.family}</Chip>
                        <span className="text-muted-foreground tabular-nums">
                          {f.intents} · ✓{f.done} · ✗{f.abandoned} · {f.strikes}振
                        </span>
                        <span className="ml-auto">
                          {f.banned ? (
                            <Chip tone="red">{t("families.banned")}</Chip>
                          ) : (
                            <Chip tone="green">{t("families.active")}</Chip>
                          )}
                        </span>
                      </div>
                    ))}
                    {(state?.families ?? []).length === 0 && (
                      <div className="text-[11px] text-muted-foreground">{t("empty.families")}</div>
                    )}
                  </div>
                </CardContent>
              </Card>
            </div>
          </div>

          <div className="grid gap-3 xl:grid-cols-2">
            <Card className="gap-2 py-3">
              <CardHeader className="px-3">
                <CardTitle className="flex items-center gap-2 text-sm">
                  <TargetIcon className="size-4" />
                  {t("frontier.title")}
                  <span className="text-[11px] font-normal text-muted-foreground">
                    {t("frontier.ready")} {state?.frontier.ready.length ?? 0} · {t("frontier.blocked")}{" "}
                    {state?.frontier.blocked.length ?? 0}
                  </span>
                </CardTitle>
              </CardHeader>
              <CardContent className="px-0">
                <ScrollArea className="h-[240px] px-3">
                  <div className="space-y-1.5">
                    {(state?.frontier.ready ?? []).map((it) => (
                      <IntentRow key={it.id} it={it} maxStrikes={state?.policy.max_strikes ?? 3} />
                    ))}
                    {(state?.frontier.blocked ?? []).map((b) => (
                      <div key={b.intent.id} className="rounded-md border border-dashed px-2 py-1.5">
                        <div className="flex items-center gap-2">
                          <Chip tone="slate">{t("frontier.blocked")}</Chip>
                          <span className="truncate text-xs">{b.intent.desc}</span>
                        </div>
                        <div className="mt-1 text-[11px] text-muted-foreground">
                          {t("frontier.pre")}: {b.missing?.join(", ") || b.reason}
                        </div>
                      </div>
                    ))}
                    {!state?.frontier.ready.length && !state?.frontier.blocked.length && (
                      <div className="py-6 text-center text-xs text-muted-foreground">{t("frontier.empty")}</div>
                    )}
                  </div>
                </ScrollArea>
              </CardContent>
            </Card>

            <Card className="gap-2 py-3">
              <CardHeader className="px-3">
                <CardTitle className="flex items-center gap-2 text-sm">
                  <BanIcon className="size-4" />
                  {t("denied.title")}
                </CardTitle>
                <CardDescription className="text-[11px]">{t("denied.hint")}</CardDescription>
              </CardHeader>
              <CardContent className="px-0">
                <ScrollArea className="h-[240px] px-3">
                  <div className="space-y-1">
                    {(state?.denied ?? [])
                      .slice()
                      .reverse()
                      .map((d, i) => (
                        <div key={`${d.ts}-${i}`} className="flex items-start gap-2 border-l border-[var(--glass-danger)] pl-2 text-[11px]">
                          <span className="stat shrink-0 text-[10px] text-muted-foreground">{d.code || "deny"}</span>
                          <span className="min-w-0 flex-1 text-muted-foreground">{d.detail}</span>
                          <span className="shrink-0 text-muted-foreground/60 tabular-nums">#{d.step}</span>
                        </div>
                      ))}
                    {!state?.denied.length && (
                      <div className="py-6 text-center text-xs text-muted-foreground">{t("denied.empty")}</div>
                    )}
                  </div>
                </ScrollArea>
              </CardContent>
            </Card>
          </div>

          <div className="grid gap-3 xl:grid-cols-2">
            <EvidenceGatePanel facts={state?.graph.facts ?? []} />
            <ActionSpacePanel />
          </div>

          <Card className="gap-2 py-3">
            <CardHeader className="px-3">
              <CardTitle className="flex items-center gap-2 text-sm">
                <ShieldCheckIcon className="size-4" />
                {t("converge.title")}
                <Badge variant={conv?.converged ? "default" : "secondary"} className="ml-1">
                  {conv?.converged ? t("converge.done") : t("converge.running")}
                </Badge>
              </CardTitle>
              <CardDescription className="text-[11px]">{conv?.reason}</CardDescription>
            </CardHeader>
            <CardContent className="grid gap-3 px-3 md:grid-cols-3">
              <div className="space-y-1">
                <div className="flex items-center justify-between text-[11px] text-muted-foreground">
                  <span>{t("converge.budget")}</span>
                  <span className="tabular-nums">
                    {conv?.budget_spent ?? 0}/{conv?.budget_total ?? 0}
                  </span>
                </div>
                <Progress
                  value={
                    conv && conv.budget_total > 0
                      ? Math.min(100, Math.round((conv.budget_spent / conv.budget_total) * 100))
                      : 0
                  }
                />
              </div>
              <div className="space-y-1">
                <div className="text-[11px] text-muted-foreground">{t("converge.covered")}</div>
                <div className="flex flex-wrap gap-1">
                  {(conv?.covered ?? []).map((c) => (
                    <Chip key={c} tone="green">
                      {c}
                    </Chip>
                  ))}
                  {!(conv?.covered ?? []).length && <span className="text-[11px] text-muted-foreground">—</span>}
                </div>
              </div>
              <div className="space-y-1">
                <div className="flex items-center gap-1 text-[11px] text-muted-foreground">
                  <AlertTriangleIcon className="size-3 text-amber-500" />
                  {t("converge.untested")}
                </div>
                <div className="flex flex-wrap gap-1">
                  {(conv?.untested ?? []).map((u) => (
                    <Chip key={u} tone="amber">
                      {u}
                    </Chip>
                  ))}
                  {!(conv?.untested ?? []).length && <span className="text-[11px] text-muted-foreground">—</span>}
                </div>
              </div>
            </CardContent>
          </Card>
        </div>
      </div>

      <ProposalDialog
        open={proposalOpen}
        onOpenChange={setProposalOpen}
        taskID={taskID}
        facts={state?.graph.facts ?? []}
        onDone={() => void load(taskID, true)}
      />
    </PageShell>
  );
}

function IntentRow({ it, maxStrikes }: { it: SapperIntent; maxStrikes: number }) {
  const t = useTranslations("sapper");
  return (
    <div className="rounded-md border px-2 py-1.5">
      <div className="flex items-center gap-2">
        <Chip tone={FAMILY_TONE[it.family] ?? "slate"}>{it.family}</Chip>
        <span className="truncate text-xs">{it.desc}</span>
        <span className="ml-auto shrink-0 text-[11px] text-muted-foreground tabular-nums">{it.id}</span>
      </div>
      <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
        <span>
          {t("frontier.gain")} {it.gain.toFixed(1)}/{it.cost.toFixed(1)}
        </span>
        <span>·</span>
        <span>
          {t("frontier.pre")}: {it.pre?.length ? it.pre.join(", ") : t("frontier.noPre")}
        </span>
        {it.strikes > 0 && (
          <Chip tone={it.strikes >= maxStrikes ? "red" : "amber"}>
            {it.strikes} {t("frontier.strikes")}
          </Chip>
        )}
        {it.hypothesis && (
          <span className="truncate" title={it.hypothesis}>
            · {t("frontier.hypothesis")}: {it.hypothesis}
          </span>
        )}
      </div>
    </div>
  );
}
