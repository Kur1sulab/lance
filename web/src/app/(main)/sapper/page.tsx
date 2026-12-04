"use client";

// 循环控制台 · 第一步：指定目标
//
// 事实图是「交战中的东西」，没有目标就没有事实图。所以这一页只做三件事：
// 定目标 → 建任务（后端开始跑）→ 进运行页看事实图怎么长出来。
import * as React from "react";

import Link from "next/link";
import { useRouter } from "next/navigation";

import {
  ActivityIcon,
  ArrowRightIcon,
  CrosshairIcon,
  GlobeIcon,
  Loader2Icon,
  NetworkIcon,
  PlusIcon,
  RefreshCwIcon,
  ServerIcon,
  ShieldCheckIcon,
  TimerIcon,
} from "lucide-react";
import { useTranslations } from "next-intl";
import { toast } from "sonner";

import { PageShell } from "@/components/shell/page-shell";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Progress } from "@/components/ui/progress";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import { toneClasses, toneDot } from "@/lib/status";
import type { SapperTarget } from "@/lib/types";
import { cn } from "@/lib/utils";

const KINDS = ["web", "intranet", "host", "other"] as const;
type Kind = (typeof KINDS)[number];

const KIND_ICON: Record<Kind, React.ReactNode> = {
  web: <GlobeIcon className="size-3.5" />,
  intranet: <NetworkIcon className="size-3.5" />,
  host: <ServerIcon className="size-3.5" />,
  other: <CrosshairIcon className="size-3.5" />,
};

function goalTemplate(kind: Kind, target: string, note: string) {
  const base =
    kind === "web"
      ? `对 ${target} 做授权渗透测试：先测绘攻击面，再按 Web 应用面验证（认证/注入/上传/越权），产出可复现的发现。`
      : kind === "intranet"
        ? `对 ${target} 网段做授权内网渗透：先存活与端口，再服务枚举与凭据，最后横向与提权。`
        : kind === "host"
          ? `对主机 ${target} 做授权渗透测试：端口/服务→漏洞→提权→凭据收集。`
          : `对 ${target} 做授权安全测试。`;
  return note.trim() ? `${base}\n补充要求：${note.trim()}` : base;
}

export default function SapperTargetsPage() {
  const t = useTranslations("sapper");
  const router = useRouter();

  const [list, setList] = React.useState<SapperTarget[] | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [target, setTarget] = React.useState("");
  const [name, setName] = React.useState("");
  const [kind, setKind] = React.useState<Kind>("web");
  const [budget, setBudget] = React.useState("80");
  const [note, setNote] = React.useState("");
  const [creating, setCreating] = React.useState(false);

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const rows = await api.sapperTargets();
      setList(rows);
    } catch (e) {
      toast.error(t("toast.failed", { msg: e instanceof Error ? e.message : String(e) }));
      setList([]);
    } finally {
      setLoading(false);
    }
  }, [t]);

  React.useEffect(() => {
    void load();
  }, [load]);

  async function start() {
    const tgt = target.trim();
    if (!tgt) {
      toast.error(t("target.needTarget"));
      return;
    }
    setCreating(true);
    try {
      const task = await api.createTask({
        name: name.trim() || tgt,
        description: tgt,
        goal: goalTemplate(kind, tgt, note),
      });
      // 预算落在控制面 sidecar 上（默认 80 步，这里按用户填的覆盖）。
      const steps = Number(budget);
      if (Number.isFinite(steps) && steps > 0) {
        try {
          await api.sapperPolicy(task.id, { budget_steps: Math.round(steps) });
        } catch {
          /* 预算没写进去不阻塞开跑：默认策略仍是 80 步 */
        }
      }
      toast.success(t("target.started"));
      router.push(`/sapper/run?id=${task.id}`);
    } catch (e) {
      toast.error(t("toast.failed", { msg: e instanceof Error ? e.message : String(e) }));
    } finally {
      setCreating(false);
    }
  }

  return (
    <PageShell
      title={t("target.title")}
      description={t("target.desc")}
      actions={
        <Button variant="outline" size="sm" onClick={() => void load()} disabled={loading}>
          <RefreshCwIcon className={cn("size-3.5", loading && "animate-spin")} />
          {t("refresh")}
        </Button>
      }
    >
      <div className="h-full min-h-0 overflow-auto">
        <div className="grid gap-3 p-3 pb-8 xl:grid-cols-[minmax(0,430px)_minmax(0,1fr)]">
          {/* 新建目标 */}
          <Card className="h-fit gap-3 py-3">
            <CardHeader className="px-4">
              <CardTitle className="flex items-center gap-2 text-sm">
                <PlusIcon className="size-4" />
                {t("target.new")}
              </CardTitle>
              <CardDescription className="text-[11px]">{t("target.newHint")}</CardDescription>
            </CardHeader>
            <CardContent className="space-y-3 px-4">
              <div className="space-y-1">
                <Label className="text-xs">{t("target.target")}</Label>
                <Textarea
                  value={target}
                  onChange={(e) => setTarget(e.target.value)}
                  rows={2}
                  className="text-xs"
                  placeholder={t("target.targetPlaceholder")}
                />
              </div>

              <div className="space-y-1">
                <Label className="text-xs">{t("target.name")}</Label>
                <Input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="h-8 text-xs"
                  placeholder={t("target.namePlaceholder")}
                />
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div className="space-y-1">
                  <Label className="text-xs">{t("target.kind")}</Label>
                  <Select value={kind} onValueChange={(v) => setKind(v as Kind)}>
                    <SelectTrigger className="h-8 text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {KINDS.map((k) => (
                        <SelectItem key={k} value={k}>
                          <span className="flex items-center gap-1.5">
                            {KIND_ICON[k]}
                            {t(`target.kindOption.${k}`)}
                          </span>
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="space-y-1">
                  <Label className="flex items-center gap-1 text-xs">
                    <TimerIcon className="size-3" />
                    {t("target.budget")}
                  </Label>
                  <Input
                    value={budget}
                    onChange={(e) => setBudget(e.target.value)}
                    className="h-8 text-xs"
                    inputMode="numeric"
                  />
                </div>
              </div>

              <div className="space-y-1">
                <Label className="text-xs">{t("target.note")}</Label>
                <Textarea
                  value={note}
                  onChange={(e) => setNote(e.target.value)}
                  rows={2}
                  className="text-xs"
                  placeholder={t("target.notePlaceholder")}
                />
              </div>

              <Button className="w-full" size="sm" onClick={() => void start()} disabled={creating}>
                {creating ? <Loader2Icon className="size-3.5 animate-spin" /> : <CrosshairIcon className="size-3.5" />}
                {t("target.start")}
              </Button>
              <p className="text-[11px] leading-4 text-muted-foreground">{t("target.consent")}</p>
            </CardContent>
          </Card>

          {/* 交战列表 */}
          <div className="space-y-3">
            <div className="flex items-center gap-2 px-1 text-xs text-muted-foreground">
              <ActivityIcon className="size-3.5" />
              {t("target.list")}
              <span className="tabular-nums">({list?.length ?? 0})</span>
            </div>
            {loading && !list ? (
              <div className="grid gap-3 md:grid-cols-2">
                <Skeleton className="h-32" />
                <Skeleton className="h-32" />
              </div>
            ) : (list?.length ?? 0) === 0 ? (
              <Card>
                <CardContent className="py-10 text-center text-xs text-muted-foreground">
                  {t("target.empty")}
                </CardContent>
              </Card>
            ) : (
              <div className="grid gap-3 md:grid-cols-2">
                {(list ?? []).map((row) => (
                  <TargetCard key={row.id} row={row} />
                ))}
              </div>
            )}
          </div>

          {/* 流程说明：目标 → 事实图 → 收敛/报告，三段式，避免把控制台摊成一页 */}
          <div className="grid gap-3 md:grid-cols-3 xl:col-span-2">
            {[
              { n: "01", k: "target.flow1", d: "target.flow1d", icon: <CrosshairIcon className="size-3.5" /> },
              { n: "02", k: "target.flow2", d: "target.flow2d", icon: <ActivityIcon className="size-3.5" /> },
              { n: "03", k: "target.flow3", d: "target.flow3d", icon: <ShieldCheckIcon className="size-3.5" /> },
            ].map((step) => (
              <Card key={step.n} className="gap-1 py-3">
                <CardContent className="px-3">
                  <div className="flex items-center gap-2 text-[11px] text-muted-foreground">
                    <span className="font-mono">{step.n}</span>
                    {step.icon}
                    <span className="font-medium text-foreground">{t(step.k)}</span>
                  </div>
                  <p className="mt-1 text-[11px] leading-4 text-muted-foreground">{t(step.d)}</p>
                </CardContent>
              </Card>
            ))}
          </div>
        </div>
      </div>
    </PageShell>
  );
}

function TargetCard({ row }: { row: SapperTarget }) {
  const t = useTranslations("sapper");
  const running = !row.paused && row.status !== "done" && row.status !== "failed" && row.status !== "timeout";
  return (
    <Card className="gap-2 py-3 transition-colors hover:border-foreground/20">
      <CardContent className="space-y-2 px-3">
        <div className="flex items-start gap-2">
          <div className="min-w-0 flex-1">
            <div className="truncate text-sm font-medium">{row.name || row.id}</div>
            <div className="mt-0.5 line-clamp-1 text-[11px] text-muted-foreground">{row.goal}</div>
          </div>
          <span
            className={cn(
              "inline-flex shrink-0 items-center gap-1.5 rounded-[2px] border px-1.5 py-0.5 text-[11px] leading-4",
              row.converged ? toneClasses.green : running ? toneClasses.blue : toneClasses.slate,
            )}
          >
            <span
              className={cn(
                "size-[4px] rounded-full",
                row.converged
                  ? toneDot.green
                  : running
                    ? "bg-[var(--brand-blue)]"
                    : "border border-dashed border-[color:var(--line-strong)]",
              )}
            />
            {row.converged ? t("target.stateConverged") : running ? t("target.stateRunning") : t("target.statePaused")}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-muted-foreground tabular-nums">
          <span>
            {t("kpi.facts")} {row.facts}
          </span>
          <span>
            {t("target.intents")} {row.intents}
          </span>
          <span>
            {t("frontier.ready")} {row.ready}
          </span>
          {row.banned > 0 && <span className="text-[var(--fringe-red)]">禁族 {row.banned}</span>}
        </div>

        <div className="flex items-center gap-2">
          <Progress value={Math.max(0, Math.min(100, row.health))} className="h-1.5 flex-1" />
          <span className="w-8 text-right text-[11px] text-muted-foreground tabular-nums">{Math.round(row.health)}</span>
        </div>

        <Button asChild size="sm" variant="outline" className="h-7 w-full text-xs">
          <Link href={`/sapper/run?id=${row.id}`}>
            {t("target.open")}
            <ArrowRightIcon className="size-3.5" />
          </Link>
        </Button>
      </CardContent>
    </Card>
  );
}
