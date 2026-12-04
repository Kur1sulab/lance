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

// 节点不着色：颜色只留给状态（设计语言 §7）。kind 用 ink-3，正文 ink，
// 蓝 = 进行/前沿，绿 = 完成，红 = 放弃，虚线 = 阻塞。
const KIND_META: Record<string, { icon: React.ReactNode; w: number }> = {
  intent: { icon: <CrosshairIcon className="size-3" />, w: 268 },
  finding: { icon: <BugIcon className="size-3" />, w: 210 },
  vuln: { icon: <ShieldAlertIcon className="size-3" />, w: 210 },
  cred: { icon: <KeyRoundIcon className="size-3" />, w: 210 },
  service: { icon: <WaypointsIcon className="size-3" />, w: 210 },
  host: { icon: <ServerIcon className="size-3" />, w: 210 },
  note: { icon: <WaypointsIcon className="size-3" />, w: 210 },
};

function metaOf(kind: string) {
  return KIND_META[kind] ?? KIND_META.note;
}

function StateMark({ state }: { state: string }) {
  if (state === "done") {
    return (
      <span className="ml-auto flex items-center gap-1 text-[10px] text-[var(--fringe-green)]">
        <span className="size-[4px] rounded-full bg-current" />
        {state}
      </span>
    );
  }
  if (state === "frontier") {
    return (
      <span className="ml-auto flex items-center gap-1 text-[10px] text-foreground">
        <span className="size-[4px] rounded-full bg-[var(--brand-blue)]" />
        {state}
      </span>
    );
  }
  if (state === "abandoned") {
    return (
      <span className="ml-auto flex items-center gap-1 text-[10px] text-[var(--fringe-red)]">
        <span className="size-[4px] rounded-full bg-current" />
        {state}
      </span>
    );
  }
  if (state === "running") {
    // 进行中：1px 方头细线，不做转圈
    return (
      <span className="ml-auto flex flex-col items-end gap-1 text-[10px] text-muted-foreground">
        {state}
        <span className="h-px w-8 bg-foreground/60" />
      </span>
    );
  }
  return (
    <span className="ml-auto rounded-[2px] border border-dashed border-[color:var(--line-strong)] px-1 text-[10px] text-muted-foreground">
      {state || "—"}
    </span>
  );
}

function SapperNodeView({ data }: NodeProps) {
  const d = data as unknown as SapperNodeData;
  const s = metaOf(d.kind);
  const dim = d.state === "abandoned";
  return (
    <div
      className={cn(
        "rounded-[6px] border border-[color:var(--line)] bg-[var(--surface-2)] px-2.5 py-1.5",
        dim && "opacity-60",
      )}
      style={{ width: s.w }}
    >
      <Handle type="target" position={Position.Left} className="!size-1.5 !border-0 !bg-[var(--line-strong)]" />
      <div className="flex items-center gap-1.5">
        <span className="flex size-4 items-center justify-center text-muted-foreground">{s.icon}</span>
        <span className="text-[10px] font-medium tracking-[.12em] uppercase text-muted-foreground">{d.kind}</span>
        {d.kind === "intent" && <StateMark state={d.state} />}
      </div>
      <div className="mt-0.5 line-clamp-2 text-[11px] leading-4 text-foreground/90">{d.label || "—"}</div>
      <Handle type="source" position={Position.Right} className="!size-1.5 !border-0 !bg-[var(--line-strong)]" />
    </div>
  );
}

const nodeTypes = { sapper: SapperNodeView };

const REL_COLOR: Record<string, string> = {
  derived_from: "#a8b0be",
  yields: "#6b7385",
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
          <Background variant={BackgroundVariant.Dots} gap={18} size={1} className="text-[var(--line)]" />
          <Controls
            showInteractive={false}
            className="!rounded-[6px] !border !border-[color:var(--line)] !shadow-none [&>button]:!border-[color:var(--line)] [&>button]:!bg-[var(--surface-1)] [&>button:hover]:!bg-[var(--surface-2)] [&_svg]:!fill-foreground"
          />
        </ReactFlow>
      </ReactFlowProvider>
    </div>
  );
}
