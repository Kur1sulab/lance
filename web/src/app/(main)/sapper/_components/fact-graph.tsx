"use client";

// 事实图视图：左列事实、右列意图，边表示「意图由事实派生」或「意图产出事实」。
// 布局是确定性的（按数组顺序分列），不引 dagre —— 控制面图的规模是几十个节点，
// 稳定可预测的位置比自动布局更好读。
//
// 视觉（BRAND-LANGUAGE §3/§7）：节点一律 ink 灰阶，kind 不配色；
// 状态只靠「实心点 / 空心点 / 虚线」区分，边同为 1px ink 线，不做流动动画。
import * as React from "react";

import {
  Background,
  BackgroundVariant,
  Controls,
  Handle,
  MarkerType,
  type NodeProps,
  Panel,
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

const KIND_META: Record<string, { icon: React.ReactNode; w: number }> = {
  intent: { icon: <CrosshairIcon className="size-3" />, w: 252 },
  finding: { icon: <BugIcon className="size-3" />, w: 196 },
  vuln: { icon: <ShieldAlertIcon className="size-3" />, w: 196 },
  cred: { icon: <KeyRoundIcon className="size-3" />, w: 196 },
  service: { icon: <WaypointsIcon className="size-3" />, w: 196 },
  host: { icon: <ServerIcon className="size-3" />, w: 196 },
  note: { icon: <WaypointsIcon className="size-3" />, w: 196 },
};

function metaOf(kind: string) {
  return KIND_META[kind] ?? KIND_META.note;
}

// 状态字形：实心 = 已验证；空心 = 前沿/进行中；虚线环 = 阻塞/未知。
// 不用红/绿：颜色在这张图里只属于品牌蓝一处。
function StateGlyph({ state }: { state: string }) {
  if (state === "done" || state === "verified") {
    return <span aria-hidden="true" className="size-[5px] shrink-0 rounded-full bg-[var(--ink)]" />;
  }
  if (state === "frontier" || state === "running") {
    return <span aria-hidden="true" className="size-[5px] shrink-0 rounded-full border border-[var(--ink-2)]" />;
  }
  if (state === "blocked" || state === "abandoned") {
    return <span aria-hidden="true" className="size-[5px] shrink-0 rounded-full border border-dashed border-[var(--text-3)]" />;
  }
  return <span aria-hidden="true" className="size-[3px] shrink-0 bg-[var(--text-3)]" />;
}

function SapperNodeView({ data }: NodeProps) {
  const d = data as unknown as SapperNodeData;
  const s = metaOf(d.kind);
  const dim = d.state === "abandoned";
  return (
    <div
      data-node-state={d.state || "observed"}
      className={cn(
        "rounded-[2px] border border-[var(--line)] bg-[var(--surface-1)] px-2 py-1",
        d.state === "blocked" && "border-dashed",
        dim && "opacity-60",
      )}
      style={{ width: s.w }}
    >
      <Handle type="target" position={Position.Left} className="!size-1 !border-0 !bg-[var(--text-3)]" />
      <div className="flex items-center gap-1.5">
        <StateGlyph state={d.state} />
        <span className="flex size-3.5 items-center justify-center text-muted-foreground">{s.icon}</span>
        <span className="font-mono text-[9px] tracking-[.12em] text-muted-foreground uppercase">{d.kind}</span>
        <span className="stat ml-auto text-[9px] text-[var(--text-3)]">{d.state || "—"}</span>
      </div>
      <div className="mt-0.5 line-clamp-2 text-[11px] leading-4 text-foreground/85">{d.label || "—"}</div>
      <Handle type="source" position={Position.Right} className="!size-1 !border-0 !bg-[var(--text-3)]" />
    </div>
  );
}

const nodeTypes = { sapper: SapperNodeView };

// 派生 = 虚线（事实 → 意图），产出 = 实线（意图 → 事实）。两种关系都用 ink。
const EDGE_STYLE: Record<string, { stroke: string; dash?: string }> = {
  derived_from: { stroke: "var(--ink-3)", dash: "3 3" },
  yields: { stroke: "var(--ink-2)" },
};

function buildFlow(nodes: SapperNode[] = [], edges: SapperEdge[] = []): { nodes: RFNode[]; edges: RFEdge[] } {
  const facts = nodes.filter((n) => n.kind !== "intent");
  const intents = nodes.filter((n) => n.kind === "intent");
  const rfNodes: RFNode[] = [];
  // 事实分两列排，避免几十条事实把画布拉成一条越缩越小的竖线；
  // 列序固定（偶数列/奇数列），位置仍可预测。
  facts.forEach((n, i) => {
    const col = i % 2;
    const row = Math.floor(i / 2);
    rfNodes.push({
      id: n.id,
      type: "sapper",
      position: { x: col * 224, y: row * 58 },
      data: { label: n.label, kind: n.kind, state: n.state, note: n.note } satisfies SapperNodeData,
      draggable: true,
    });
  });
  intents.forEach((n, i) => {
    rfNodes.push({
      id: n.id,
      type: "sapper",
      position: { x: 500, y: i * 66 + 12 },
      data: { label: n.label, kind: "intent", state: n.state, note: n.note } satisfies SapperNodeData,
      draggable: true,
    });
  });
  const known = new Set(rfNodes.map((n) => n.id));
  const rfEdges: RFEdge[] = [];
  for (const e of edges) {
    if (!known.has(e.from) || !known.has(e.to)) continue;
    const style = EDGE_STYLE[e.rel] ?? { stroke: "var(--ink-3)", dash: "3 3" };
    rfEdges.push({
      id: `${e.from}->${e.to}:${e.rel}`,
      source: e.from,
      target: e.to,
      animated: false,
      style: { stroke: style.stroke, strokeWidth: 1, strokeDasharray: style.dash, opacity: 0.75 },
      markerEnd: { type: MarkerType.ArrowClosed, color: style.stroke, width: 10, height: 10 },
    });
  }
  return { nodes: rfNodes, edges: rfEdges };
}

export function FactGraph({
  nodes = [],
  edges = [],
}: {
  nodes?: SapperNode[];
  edges?: SapperEdge[];
}) {
  const flow = React.useMemo(() => buildFlow(nodes, edges), [nodes, edges]);
  if (!nodes.length) {
    return (
      <div className="lance-halftone flex h-[520px] items-center justify-center border border-dashed border-[color:var(--line)] text-xs text-muted-foreground">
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
          fitViewOptions={{ padding: 0.18 }}
          proOptions={{ hideAttribution: true }}
          onlyRenderVisibleElements
          minZoom={0.35}
          maxZoom={1.6}
          nodesConnectable={false}
          className="!bg-transparent"
        >
          <Background variant={BackgroundVariant.Dots} gap={20} size={1} className="text-[var(--line)]" />
          <Panel position="bottom-center">
            <div className="flex items-center gap-3 border border-[color:var(--line)] bg-[var(--surface-0)] px-2 py-1 font-mono text-[9px] tracking-[.06em] text-muted-foreground uppercase">
              <span className="flex items-center gap-1">
                <span className="size-[5px] rounded-full bg-[var(--ink)]" />
                已验证
              </span>
              <span className="flex items-center gap-1">
                <span className="size-[5px] rounded-full border border-[var(--ink-2)]" />
                前沿
              </span>
              <span className="flex items-center gap-1">
                <span className="size-[5px] rounded-full border border-dashed border-[var(--text-3)]" />
                阻塞
              </span>
            </div>
          </Panel>
          <Controls
            showInteractive={false}
            className="!rounded-[2px] !border !border-[color:var(--line)] !shadow-none [&>button]:!rounded-none [&>button]:!border-[color:var(--line)] [&>button]:!bg-[var(--surface-1)] [&>button:hover]:!bg-[var(--surface-2)] [&_svg]:!fill-foreground"
          />
        </ReactFlow>
      </ReactFlowProvider>
    </div>
  );
}
