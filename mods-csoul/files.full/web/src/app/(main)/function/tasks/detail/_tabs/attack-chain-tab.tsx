"use client";

import * as React from "react";

import { Crosshair } from "lucide-react";

import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { ExplorationGraph } from "@/components/exploration-graph";
import { api } from "@/lib/api";
import type { Edge, TaskNode } from "@/lib/types";

// 攻击链视图：把「起点 → 意图/事实 → 前置发现 → 目标漏洞」从探索图里自动串出来。
//
// 为什么在客户端算而不是新增后端接口：探索图一次就拉全了（findings/edges/nodes），
// 链的构成规则（漏洞节点向上回溯到 origin）是纯视图逻辑，放前端不必多一次往返，
// 也不会让后端多一个要维护的投影。
//
// 口径：对每个 finding 节点沿边反向 BFS 到「起点」（type=task/begin 或 origin=system），
// 途中的意图/事实就是这条漏洞的前置条件；多条漏洞共享的上游只渲染一次。

type Chain = {
  finding: TaskNode;
  title: string;
  hops: TaskNode[]; // 起点 → … → 漏洞（不含漏洞本身）
};

const KIND_LABEL: Record<string, string> = {
  task: "任务起点",
  begin: "起点",
  goal: "目标",
  intent: "意图",
  fact: "事实",
  finding: "漏洞",
  hint: "提示",
  digest: "摘要",
};

function payloadOf(n: TaskNode): Record<string, unknown> {
  if (!n.payload) return {};
  try {
    return JSON.parse(n.payload) as Record<string, unknown>;
  } catch {
    return {};
  }
}

function titleOf(n: TaskNode): string {
  const p = payloadOf(n);
  const raw =
    (typeof p.name === "string" && p.name) ||
    (typeof p.summary === "string" && p.summary) ||
    (typeof p.description === "string" && p.description) ||
    (typeof p.goal === "string" && p.goal) ||
    "";
  const text = String(raw).replace(/\s+/g, " ").trim();
  if (text) return text.length > 64 ? `${text.slice(0, 64)}…` : text;
  return KIND_LABEL[n.type] ?? n.type;
}

function isRoot(n: TaskNode): boolean {
  return n.type === "task" || n.type === "begin" || n.origin === "system";
}

export function AttackChainTab({ taskId }: { taskId: string }) {
  const [nodes, setNodes] = React.useState<TaskNode[]>([]);
  const [edges, setEdges] = React.useState<Edge[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [selected, setSelected] = React.useState<string | null>(null);

  React.useEffect(() => {
    let cancelled = false;
    setLoading(true);
    api
      .explorationGraph(taskId)
      .then((g) => {
        if (cancelled) return;
        setNodes(g.nodes ?? []);
        setEdges(g.edges ?? []);
      })
      .catch(() => {
        /* 保留上一次结果 */
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [taskId]);

  const { chains, subNodes, subEdges } = React.useMemo(() => {
    const byId = new Map(nodes.map((n) => [n.id, n]));
    const parents = new Map<string, string[]>();
    for (const e of edges) {
      const list = parents.get(e.dst);
      if (list) list.push(e.src);
      else parents.set(e.dst, [e.src]);
    }
    const findings = nodes.filter((n) => n.type === "finding");
    const keep = new Set<string>();
    const out: Chain[] = [];

    for (const f of findings) {
      // 反向 BFS：BFS 层序天然给出「由近到远」，反过来就是起点 → … → 漏洞
      const seen = new Set<string>();
      const order: TaskNode[] = [];
      let frontier = [f.id];
      let guard = 0;
      while (frontier.length > 0 && guard < 5000) {
        guard += 1;
        const next: string[] = [];
        for (const id of frontier) {
          for (const pid of parents.get(id) ?? []) {
            if (seen.has(pid) || pid === f.id) continue;
            seen.add(pid);
            const pn = byId.get(pid);
            if (!pn) continue;
            order.push(pn);
            keep.add(pid);
            next.push(pid);
          }
        }
        frontier = next;
      }
      keep.add(f.id);
      out.push({ finding: f, title: titleOf(f), hops: order.reverse() });
    }

    // 只保留两端都在子图里的边，避免 ExplorationGraph 拿到悬空边
    const ids = new Set(keep);
    const es = edges.filter((e) => ids.has(e.src) && ids.has(e.dst));
    return {
      chains: out.sort((a, b) => Number(b.finding.id) - Number(a.finding.id)),
      subNodes: nodes.filter((n) => ids.has(n.id)),
      subEdges: es,
    };
  }, [nodes, edges]);

  if (loading && nodes.length === 0) {
    return <Card><CardContent className="py-10 text-center text-muted-foreground text-sm">加载攻击链…</CardContent></Card>;
  }

  return (
    <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_320px]">
      <Card className="min-w-0">
        <CardHeader className="pb-2">
          <CardTitle className="flex items-center gap-2 text-sm">
            <Crosshair className="size-4" /> 攻击链（{chains.length} 条）
          </CardTitle>
        </CardHeader>
        <CardContent className="p-0">
          {subNodes.length === 0 ? (
            <div className="px-4 py-12 text-center text-muted-foreground text-sm">
              还没有已登记的漏洞，攻击链会在第一条漏洞确认后自动生成。
            </div>
          ) : (
            <ExplorationGraph nodes={subNodes} edges={subEdges} className="h-[64vh]" />
          )}
        </CardContent>
      </Card>

      <Card className="min-w-0">
        <CardHeader className="pb-2">
          <CardTitle className="text-sm">链路明细</CardTitle>
        </CardHeader>
        <CardContent className="max-h-[64vh] space-y-3 overflow-y-auto">
          {chains.length === 0 && <p className="text-muted-foreground text-xs">暂无漏洞链路。</p>}
          {chains.map((c) => {
            const active = selected === c.finding.id;
            return (
              <button
                key={c.finding.id}
                type="button"
                onClick={() => setSelected(active ? null : c.finding.id)}
                className={`w-full rounded-md border p-2 text-left transition-colors ${
                  active ? "border-primary/60 bg-primary/5" : "hover:bg-muted/60"
                }`}
              >
                <div className="mb-1 flex items-center gap-1.5">
                  <span className="rounded bg-rose-500/15 px-1.5 py-0.5 text-[10px] text-rose-600 dark:text-rose-400">
                    {KIND_LABEL[c.finding.type]} #{c.finding.id}
                  </span>
                  <span className="truncate font-medium text-xs">{c.title}</span>
                </div>
                <div className="space-y-0.5">
                  {c.hops.length === 0 && <p className="text-[11px] text-muted-foreground">（无上游节点）</p>}
                  {c.hops.map((h, i) => (
                    <p key={`${c.finding.id}-${h.id}`} className="truncate text-[11px] text-muted-foreground">
                      <span className="text-muted-foreground/60">{i + 1}.</span>{" "}
                      <span className="text-foreground/70">{KIND_LABEL[h.type] ?? h.type}</span> {titleOf(h)}
                    </p>
                  ))}
                </div>
              </button>
            );
          })}
        </CardContent>
      </Card>
    </div>
  );
}
