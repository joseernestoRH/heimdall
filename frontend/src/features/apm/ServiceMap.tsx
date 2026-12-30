"use client";

import { ReactFlow, Background, Controls, type Edge, type Node } from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import Link from "next/link";
import { useMemo } from "react";
import type { ApmService, ApmServiceMap, TimeWindow } from "@/api/schemas";
import { PageHeader, Panel } from "@/components/layout/Panel";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { useQuery } from "@tanstack/react-query";
import { useIdentity } from "@/identity/identity";
import { WINDOW_LABELS, withWindow, WINDOW_MS } from "@/lib/timeWindow";
import { UnsupportedWindow } from "./ApmValue";
import { useApmWindow } from "./hooks";

function identity(service: ApmService): string {
  return JSON.stringify([service.namespace, service.name, service.environment]);
}

function edgeIdentity(from: ApmService, to: ApmService): string {
  return JSON.stringify([
    [from.namespace, from.name, from.environment],
    [to.namespace, to.name, to.environment],
  ]);
}

function label(service: ApmService): string {
  const name = service.namespace ? `${service.namespace}/${service.name}` : service.name;
  return service.environment ? `${name} · ${service.environment}` : name;
}

function href(service: ApmService, window: TimeWindow): string {
  const params = new URLSearchParams({ service: service.name });
  if (service.namespace) params.set("namespace", service.namespace);
  if (service.environment) params.set("environment", service.environment);
  return withWindow(`/apm/service?${params.toString()}`, window);
}

function graph(data: ApmServiceMap): { nodes: Node[]; edges: Edge[] } {
  return {
    nodes: data.nodes.map((node, index) => ({
      id: identity(node),
      position: { x: (index % 4) * 220, y: Math.floor(index / 4) * 120 },
      data: { label: label(node) },
    })),
    edges: data.edges.map((edge) => ({
      id: edgeIdentity(edge.from, edge.to),
      source: identity(edge.from),
      target: identity(edge.to),
      label: String(edge.observations),
    })),
  };
}

export default function ServiceMap() {
  const { ownerId, api, switching } = useIdentity();
  const [window, setWindow] = useApmWindow();
  const query = useQuery({
    queryKey: ["owner", ownerId, "apm", "service-map", window],
    queryFn: ({ signal }) => {
      const to = Date.now();
      return api.getApmServiceMap({ from: new Date(to - WINDOW_MS[window]).toISOString(), to: new Date(to).toISOString() }, signal);
    },
    enabled: !switching && window !== "7d",
    retry: false,
  });
  const drawn = useMemo(() => (query.data ? graph(query.data) : { nodes: [], edges: [] }), [query.data]);

  return (
    <div className="space-y-5">
      <PageHeader
        title="Service map"
        description="Dependencies drawn only from stored parent and child spans. Coverage is unknown, so observed counts are not total traffic."
        actions={
          <Button asChild size="sm" variant="ghost">
            <Link href={withWindow("/apm", window)}>All services</Link>
          </Button>
        }
      />
      {window === "7d" ? (
        <UnsupportedWindow onSelect={setWindow} />
      ) : query.isPending ? (
        <PanelSkeleton rows={6} label="Loading service map" />
      ) : !query.data ? (
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      ) : query.data.nodes.length === 0 ? (
        <EmptyState title="No services">No stored span identifies a service in this window. Producers can sample traces.</EmptyState>
      ) : (
        <>
          <p className="text-xs text-muted-foreground">
            Coverage is {query.data.coverage}. Window: {WINDOW_LABELS[window]}.
            {query.data.truncated && " The graph is truncated."}
            {query.data.incomplete && " The map is incomplete."}
          </p>
          <Panel title="Observed services" bodyClassName="p-0">
            <div className="h-80" aria-label="Service map graph">
              <ReactFlow nodes={drawn.nodes} edges={drawn.edges} fitView nodesDraggable={false} nodesConnectable={false} elementsSelectable>
                <Background />
                <Controls showInteractive={false} />
              </ReactFlow>
            </div>
            <ul className="divide-y border-t" aria-label="Service map nodes">
              {query.data.nodes.map((node) => (
                <li key={identity(node)} className="px-4 py-2 text-sm">
                  <Link href={href(node, window)}>{label(node)}</Link>
                </li>
              ))}
            </ul>
          </Panel>
          <Panel title="Observed edges" bodyClassName="p-0">
            {query.data.edges.length === 0 ? (
              <p className="px-4 py-3 text-sm">No stored parent-child span crosses two services.</p>
            ) : (
              <ul className="divide-y" aria-label="Service map edges">
                {query.data.edges.map((edge) => (
                  <li key={edgeIdentity(edge.from, edge.to)} className="px-4 py-2 text-sm">
                    {label(edge.from)} → {label(edge.to)} · {edge.observations} observation{edge.observations === 1 ? "" : "s"}
                  </li>
                ))}
              </ul>
            )}
          </Panel>
          <p className="text-sm">
            <Link href="/incidents">Open incidents</Link>
            {" "}
            is navigation only. A trace is not shown as the cause of an incident.
          </p>
        </>
      )}
    </div>
  );
}
