"use client";

// 原生平台 原生的探索图（资产/目标/意图/事实/发现 五类节点 + 血缘边）。
//
// 为什么不复用我们自己的 FactGraph：那是我按控制面语义重画的投影视图（事实→意图），
// 而这一张是平台原本那张图，节点带资产锚点、边带 spawns/proves 等原始关系。
// 两个视角都要，所以做成运行页里的第二个 Tab，数据源直接吃 /api/exploration/graph。
import * as React from "react";

import { ExplorationGraph } from "@/components/exploration-graph";
import { Skeleton } from "@/components/ui/skeleton";
import { api } from "@/lib/api";
import type { Edge, TaskNode } from "@/lib/types";

export function NativeGraph({ taskId, className = "h-[520px]" }: { taskId: string; className?: string }) {
  const [nodes, setNodes] = React.useState<TaskNode[] | null>(null);
  const [edges, setEdges] = React.useState<Edge[]>([]);
  // 上一次图数据的签名：轮询拿到相同数据时跳过 setState，避免拖动时被 20s 轮询打断。
  const sigRef = React.useRef("");

  React.useEffect(() => {
    if (!taskId) return;
    let cancelled = false;
    sigRef.current = "";
    const load = () => {
      api
        .explorationGraph(taskId)
        .then((g) => {
          if (cancelled) return;
          const ns = g.nodes ?? [];
          const es = g.edges ?? [];
          const sig = JSON.stringify([
            ns.map((n) => [n.id, n.type, n.state, n.priority, n.payload]),
            es.map((e) => [e.src, e.dst, e.rel]),
          ]);
          if (sig === sigRef.current) return;
          sigRef.current = sig;
          setNodes(ns);
          setEdges(es);
        })
        .catch(() => {
          setNodes((cur) => cur ?? []);
        });
    };
    load();
    const timer = setInterval(load, 20000);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [taskId]);

  if (nodes === null) return <Skeleton className={className + " w-full"} />;
  return <ExplorationGraph nodes={nodes} edges={edges} className={className} />;
}
