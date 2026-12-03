"use client";

// 提交提案对话框：这是操作员直接跟事实图对话的入口。
// 提交后立刻显示准入判决（放行 / 拒绝码 / 缺哪条前置）——不做二次解释。
import * as React from "react";

import { AlertTriangleIcon, CheckCircle2Icon, PlusIcon } from "lucide-react";
import { useTranslations } from "next-intl";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import type { SapperFact, SapperVerdict } from "@/lib/types";
import { cn } from "@/lib/utils";

const FAMILIES = ["recon", "auth", "web", "inject", "post", "cred", "pivot"];

export function ProposalDialog({
  open,
  onOpenChange,
  taskID,
  facts,
  onDone,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  taskID: string;
  facts: SapperFact[];
  onDone: () => void;
}) {
  const t = useTranslations("sapper");
  const [desc, setDesc] = React.useState("");
  const [family, setFamily] = React.useState("recon");
  const [pre, setPre] = React.useState("");
  const [gain, setGain] = React.useState("3");
  const [hypothesis, setHypothesis] = React.useState("");
  const [expected, setExpected] = React.useState("");
  const [abandonIf, setAbandonIf] = React.useState("");
  const [busy, setBusy] = React.useState(false);
  const [verdict, setVerdict] = React.useState<SapperVerdict | null>(null);

  function reset() {
    setDesc("");
    setPre("");
    setHypothesis("");
    setExpected("");
    setAbandonIf("");
    setVerdict(null);
  }

  async function submit() {
    if (!desc.trim()) {
      toast.error(t("proposal.needDesc"));
      return;
    }
    setBusy(true);
    try {
      const r = await api.sapperIntent({
        task: taskID || undefined,
        desc: desc.trim(),
        family,
        pre: pre
          .split(",")
          .map((s) => s.trim())
          .filter(Boolean),
        gain: Number(gain) || 1,
        cost: 1,
        hypothesis: hypothesis.trim() || undefined,
        expected: expected.trim() || undefined,
        abandon_if: abandonIf.trim() || undefined,
        origin: "operator",
      });
      setVerdict(r.verdict);
      if (r.verdict.allow) {
        toast.success(t("proposal.accepted", { id: r.verdict.intent_id ?? "" }));
        onDone();
        reset();
        onOpenChange(false);
      }
    } catch (e) {
      toast.error(t("toast.failed", { msg: e instanceof Error ? e.message : String(e) }));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-[560px]">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2 text-base">
            <PlusIcon className="size-4" />
            {t("proposal.title")}
          </DialogTitle>
          <DialogDescription className="text-xs">{t("proposal.desc")}</DialogDescription>
        </DialogHeader>

        <div className="space-y-3">
          <div className="space-y-1">
            <Label className="text-xs">{t("proposal.description")}</Label>
            <Textarea
              value={desc}
              onChange={(e) => setDesc(e.target.value)}
              rows={2}
              className="text-xs"
              placeholder={t("proposal.descPlaceholder")}
            />
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1">
              <Label className="text-xs">{t("proposal.family")}</Label>
              <Select value={family} onValueChange={setFamily}>
                <SelectTrigger className="h-8 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {FAMILIES.map((f) => (
                    <SelectItem key={f} value={f}>
                      {f}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1">
              <Label className="text-xs">{t("proposal.gain")}</Label>
              <Input value={gain} onChange={(e) => setGain(e.target.value)} className="h-8 text-xs" inputMode="decimal" />
            </div>
          </div>

          <div className="space-y-1">
            <Label className="text-xs">{t("proposal.pre")}</Label>
            <Input
              value={pre}
              onChange={(e) => setPre(e.target.value)}
              className="h-8 text-xs"
              placeholder={facts.slice(0, 3).map((f) => f.id).join(", ") || "f001, f002"}
            />
            {facts.length > 0 && (
              <div className="flex flex-wrap gap-1 pt-1">
                {facts.slice(0, 8).map((f) => (
                  <button
                    key={f.id}
                    type="button"
                    onClick={() => setPre((cur) => (cur ? `${cur}, ${f.id}` : f.id))}
                    className="rounded border px-1.5 py-0.5 text-[10px] text-muted-foreground hover:bg-accent"
                    title={f.title}
                  >
                    {f.id} · {f.title || f.kind}
                  </button>
                ))}
              </div>
            )}
          </div>

          <div className="grid gap-3 sm:grid-cols-3">
            <div className="space-y-1">
              <Label className="text-xs">{t("proposal.hypothesis")}</Label>
              <Textarea value={hypothesis} onChange={(e) => setHypothesis(e.target.value)} rows={2} className="text-xs" />
            </div>
            <div className="space-y-1">
              <Label className="text-xs">{t("proposal.expected")}</Label>
              <Textarea value={expected} onChange={(e) => setExpected(e.target.value)} rows={2} className="text-xs" />
            </div>
            <div className="space-y-1">
              <Label className="text-xs">{t("proposal.abandon")}</Label>
              <Textarea value={abandonIf} onChange={(e) => setAbandonIf(e.target.value)} rows={2} className="text-xs" />
            </div>
          </div>

          {verdict && !verdict.allow && (
            <div className={cn("rounded-md border border-destructive/40 bg-destructive/5 p-2 text-xs")}>
              <div className="flex items-center gap-1.5 font-medium text-destructive">
                <AlertTriangleIcon className="size-3.5" />
                {verdict.code}
              </div>
              <div className="mt-0.5 text-muted-foreground">{verdict.reason}</div>
            </div>
          )}
          {verdict?.allow && (
            <div className="flex items-center gap-1.5 rounded-md border border-emerald-500/40 bg-emerald-500/5 p-2 text-xs text-emerald-600 dark:text-emerald-300">
              <CheckCircle2Icon className="size-3.5" />
              {t("proposal.accepted", { id: verdict.intent_id ?? "" })}
            </div>
          )}
        </div>

        <DialogFooter className="gap-2">
          <Button variant="outline" size="sm" onClick={() => onOpenChange(false)} disabled={busy}>
            {t("proposal.cancel")}
          </Button>
          <Button size="sm" onClick={() => void submit()} disabled={busy}>
            {t("proposal.submit")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
