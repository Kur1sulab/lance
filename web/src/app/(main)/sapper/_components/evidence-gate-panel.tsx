"use client";

import * as React from "react";

import { CheckCircle2Icon, CircleAlertIcon, FileCheck2Icon } from "lucide-react";
import { useTranslations } from "next-intl";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ScrollArea } from "@/components/ui/scroll-area";
import type { SapperFact } from "@/lib/types";
import { summarizeEvidenceGate } from "@/lib/evidence-gate";
import { cn } from "@/lib/utils";

type Filter = "all" | "verified" | "missing";

export function EvidenceGatePanel({ facts }: { facts: SapperFact[] }) {
  const t = useTranslations("sapper");
  const [filter, setFilter] = React.useState<Filter>("all");
  const summary = React.useMemo(
    () => summarizeEvidenceGate(facts.map((fact) => ({ verified: fact.verified, evidence: fact.evidence }))),
    [facts],
  );
  const visible = React.useMemo(() => {
    if (filter === "verified") return facts.filter((fact) => fact.verified && fact.evidence?.trim());
    if (filter === "missing") return facts.filter((fact) => !fact.verified || !fact.evidence?.trim());
    return facts;
  }, [facts, filter]);
  const passed = summary.state === "passed";

  return (
    <Card className="min-h-0 gap-2 py-3">
      <CardHeader className="px-3">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <CardTitle className="flex items-center gap-2 text-sm">
              {passed ? <CheckCircle2Icon className="size-4 text-emerald-500" /> : <CircleAlertIcon className="size-4 text-amber-500" />}
              {t("evidenceGate.title")}
              <Badge variant={passed ? "default" : "secondary"} className="text-[10px]">
                {passed ? t("evidenceGate.passed") : t("evidenceGate.partial")}
              </Badge>
            </CardTitle>
            <CardDescription className="mt-1 text-[11px]">{t("evidenceGate.hint")}</CardDescription>
          </div>
          <div className="shrink-0 text-right font-mono text-[10px] text-muted-foreground">
            <div>{summary.verified}/{summary.total} {t("evidenceGate.verified")}</div>
            <div>{summary.withEvidence}/{summary.total} {t("evidenceGate.referenced")}</div>
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-2 px-3">
        <div className="flex gap-1" role="toolbar" aria-label={t("evidenceGate.filterLabel")}>
          {(["all", "verified", "missing"] as const).map((value) => (
            <Button
              key={value}
              size="sm"
              variant={filter === value ? "secondary" : "ghost"}
              className="h-6 px-2 text-[10px]"
              onClick={() => setFilter(value)}
            >
              {t(`evidenceGate.filters.${value}`)}
              <span className="ml-1 font-mono tabular-nums">
                {value === "all" ? summary.total : value === "verified" ? summary.verified : summary.missingEvidence}
              </span>
            </Button>
          ))}
        </div>
        <ScrollArea className="h-[154px] pr-2">
          <div className="space-y-1">
            {visible.map((fact) => {
              const referenced = Boolean(fact.evidence?.trim());
              const ready = fact.verified && referenced;
              return (
                <div key={fact.id} className="flex items-start gap-2 rounded-md border border-border/60 px-2 py-1.5 text-[11px]">
                  {ready ? <FileCheck2Icon className="mt-0.5 size-3.5 shrink-0 text-emerald-500" /> : <CircleAlertIcon className="mt-0.5 size-3.5 shrink-0 text-amber-500" />}
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5">
                      <span className="font-mono text-muted-foreground">{fact.id}</span>
                      <span className="truncate">{fact.title || fact.kind}</span>
                    </div>
                    <div className="mt-0.5 truncate text-[10px] text-muted-foreground" title={fact.evidence || undefined}>
                      {fact.evidence?.trim() || t("evidenceGate.noReference")}
                    </div>
                  </div>
                  <span className={cn("shrink-0 text-[10px]", ready ? "text-emerald-500" : "text-amber-500")}>
                    {ready ? t("evidenceGate.ready") : t("evidenceGate.hold")}
                  </span>
                </div>
              );
            })}
            {!visible.length && <div className="py-5 text-center text-[11px] text-muted-foreground">{t("evidenceGate.empty")}</div>}
          </div>
        </ScrollArea>
      </CardContent>
    </Card>
  );
}
