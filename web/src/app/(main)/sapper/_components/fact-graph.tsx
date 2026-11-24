"use client";

// 事实图视图：左列事实、右列意图，边表示「意图由事实派生」或「意图产出事实」。
// 布局是确定性的（按数组顺序分列），不引 dagre —— 控制面图的规模是几十个节点，
// 稳定可预测的位置比自动布局更好读。
import * as React from "react";

import {
  Background,
  BackgroundVariant,
  Controls,
  Handle,
  MarkerType,
  type NodeProps,
  Position,
  ReactFlow,
  ReactFlowProvider,
  type Edge as RFEdge,
  type Node as RFNode,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";

import { BugIcon, CrosshairIcon, KeyRoundIcon, ServerIcon, ShieldAlertIcon, WaypointsIcon } from "lucide-react";

import type { SapperEdge, SapperNode } from "@/lib/types";
import { cn } from "@/lib/utils";

type SapperNodeData = {
  label: string;
  kind: string;
  state: string;
  note?: string;
};

const KIND_STYLE: Record<string, { ring: string; bg: string; fg: string; icon: React.ReactNode; w: number }> = {
  intent: { ring: "ring-blue-500/50", bg: "bg-blue-500/10", fg: "text-blue-600 dark:text-blue-300", icon: <CrosshairIcon className="size-3" />, w: 268 },
  finding: { ring: "ring-rose-500/50", bg: "bg-rose-500/10", fg: "text-rose-600 dark:text-rose-300", icon: <BugIcon className="size-3" />, w: 210 },
  vuln: { ring: "ring-rose-500/50", bg: "bg-rose-500/10", fg: "text-rose-600 dark:text-rose-300", icon: <ShieldAlertIcon className="size-3" />, w: 210 },
  cred: { ring: "ring-emerald-500/50", bg: "bg-emerald-500/10", fg: "text-emerald-600 dark:text-emerald-300", icon: <KeyRoundIcon className="size-3" />, w: 210 },
  service: { ring: "ring-violet-500/50", bg: "bg-violet-500/10", fg: "text-violet-600 dark:text-violet-300", icon: <WaypointsIcon className="size-3" />, w: 210 },
  host: { ring: "ring-slate-500/50", bg: "bg-slate-500/10", fg: "text-slate-600 dark:text-slate-300", icon: <ServerIcon className="size-3" />, w: 210 },
  note: { ring: "ring-slate-500/40", bg: "bg-slate-500/10", fg: "text-slate-600 dark:text-slate-300", icon: <WaypointsIcon className="size-3" />, w: 210 },
};

function styleOf(kind: string) {
  return KIND_STYLE[kind] ?? KIND_STYLE.note;
}

function SapperNodeView({ data }: NodeProps) {
  const d = data as unknown as SapperNodeData;
  const s = styleOf(d.kind);
  const dim = d.state === "abandoned";
  return (
    <div
      className={cn(
        "rounded-lg border border-border/70 bg-card/95 px-2.5 py-1.5 shadow-sm ring-1 backdrop-blur",
        s.ring,
        dim && "opacity-60",
      )}
      style={{ width: s.w }}
    >
      <Handle type="target" position={Position.Left} className="!size-1.5 !border-0 !bg-border" />
      <div className="flex items-center gap-1.5">
        <span className={cn("flex size-4 items-center justify-center rounded", s.bg, s.fg)}>{s.icon}</span>
        <span className="text-[10px] font-semibold tracking-wide uppercase opacity-70">{d.kind}</span>
        {d.kind === "intent" && (
          <span
            className={cn(
              "ml-auto rounded px-1 text-[10px]",
              d.state === "done" && "bg-emerald-500/15 text-emerald-600 dark:text-emerald-300",
              d.state === "frontier" && "bg-blue-500/15 text-blue-600 dark:text-blue-300",
              d.state === "running" && "bg-amber-500/15 text-amber-600 dark:text-amber-300",
              d.state === "abandoned" && "bg-red-500/15 text-red-600 dark:text-red-300",
              d.state === "blocked" && "bg-slate-500/15 text-slate-500",
            )}
          >
            {d.state}
          </span>
        )}
      </div>
      <div className="mt-0.5 line-clamp-2 text-[11px] leading-4 text-foreground/90">{d.label || "—"}</div>
      <Handle type="source" position={Position.Right} className="!size-1.5 !border-0 !bg-border" />
    </div>
  );
}

const nodeTypes = { sapper: SapperNodeView };

const REL_COLOR: Record<string, string> = {
  derived_from: "#6366f1",
  yields: "#f59e0b",
};

function buildFlow(nodes: SapperNode[], edges: SapperEdge[]): { nodes: RFNode[]; edges: RFEdge[] } {
  const facts = nodes.filter((n) => n.kind !== "intent");
  const intents = nodes.filter((n) => n.kind === "intent");
  const rfNodes: RFNode[] = [];
  facts.forEach((n, i) => {
    rfNodes.push({
      id: n.id,
      type: "sapper",
      position: { x: 0, y: i * 68 },
      data: { label: n.label, kind: n.kind, state: n.state, note: n.note } satisfies SapperNodeData,
      draggable: true,
    });
  });
  intents.forEach((n, i) => {
    rfNodes.push({
      id: n.id,
      type: "sapper",
      position: { x: 400, y: i * 84 + 16 },
      data: { label: n.label, kind: "intent", state: n.state, note: n.note } satisfies SapperNodeData,
      draggable: true,
    });
  });
  const known = new Set(rfNodes.map((n) => n.id));
  const rfEdges: RFEdge[] = [];
  for (const e of edges) {
    if (!known.has(e.from) || !known.has(e.to)) continue;
    const color = REL_COLOR[e.rel] ?? "#94a3b8";
    rfEdges.push({
      id: `${e.from}->${e.to}:${e.rel}`,
      source: e.from,
      target: e.to,
      animated: e.rel === "derived_from",
      style: { stroke: color, strokeWidth: 1.2, opacity: 0.7 },
      markerEnd: { type: MarkerType.ArrowClosed, color, width: 12, height: 12 },
    });
  }
  return { nodes: rfNodes, edges: rfEdges };
}

export function FactGraph({ nodes, edges }: { nodes: SapperNode[]; edges: SapperEdge[] }) {
  const flow = React.useMemo(() => buildFlow(nodes, edges), [nodes, edges]);
  if (!nodes.length) {
    return (
      <div className="flex h-[520px] items-center justify-center text-xs text-muted-foreground">
        还没有事实——worker 记录的每条 fact / finding 都会出现在这里
      </div>
    );
  }
  return (
    <div className="h-[520px] w-full">
      <ReactFlowProvider>
        <ReactFlow
          nodes={flow.nodes}
          edges={flow.edges}
          nodeTypes={nodeTypes}
          fitView
          fitViewOptions={{ padding: 0.25 }}
          proOptions={{ hideAttribution: true }}
          onlyRenderVisibleElements
          minZoom={0.35}
          maxZoom={1.6}
          nodesConnectable={false}
          className="!bg-transparent"
        >
          <Background variant={BackgroundVariant.Dots} gap={18} size={1} className="text-border" />
          <Controls
            showInteractive={false}
            className="!rounded-lg !border !shadow-sm [&>button]:!border-border [&>button]:!bg-card [&>button:hover]:!bg-accent [&_svg]:!fill-foreground"
          />
        </ReactFlow>
      </ReactFlowProvider>
    </div>
  );
}
