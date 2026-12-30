"use client";

import { ChevronLeft } from "lucide-react";
import Link from "next/link";
import type { ApmSelection } from "@/api/client";
import type { TimeWindow } from "@/api/schemas";
import { PageHeader, Panel } from "@/components/layout/Panel";
import { Freshness } from "@/components/states/Freshness";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useIdentity } from "@/identity/identity";
import { formatUtc } from "@/lib/format";
import { useUrlSearchParams } from "@/lib/searchParams";
import { WINDOW_LABELS, withWindow } from "@/lib/timeWindow";
import { cn } from "@/lib/utils";
import { ApmValue, UnsupportedWindow, type ApmUnit } from "./ApmValue";
import DatabaseView from "./DatabaseView";
import ExceptionsView from "./ExceptionsView";
import { useApmEndpoints, useApmRed, useApmWindow } from "./hooks";
import { RedCharts } from "./RedCharts";
import RuntimeView from "./RuntimeView";
import { TraceSamples } from "./TraceSamples";

const VIEWS = [
  { id: "requests", label: "Requests" },
  { id: "runtime", label: "Runtime" },
  { id: "exceptions", label: "Exceptions" },
  { id: "database", label: "Database" },
] as const;

const SUMMARY = [
  { key: "requests", label: "Requests", unit: "count" },
  { key: "errors", label: "Errors", unit: "count" },
  { key: "rate", label: "Request rate", unit: "rate" },
  { key: "errorRatio", label: "Error ratio", unit: "ratio" },
  { key: "p50", label: "p50", unit: "seconds" },
  { key: "p95", label: "p95", unit: "seconds" },
  { key: "p99", label: "p99", unit: "seconds" },
] as const satisfies readonly { key: string; label: string; unit: ApmUnit }[];

function RedSummary({ selection, window }: { selection: ApmSelection; window: TimeWindow }) {
  const query = useApmRed(selection, window);
  if (query.isPending) return <PanelSkeleton rows={6} label="Loading request metrics" />;
  if (!query.data) return <ErrorState error={query.error} onRetry={() => void query.refetch()} />;
  const { summary, series, lastSampleAt } = query.data;
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
        <span>
          {WINDOW_LABELS[window]}
          {lastSampleAt && ` · latest sample ${formatUtc(lastSampleAt)}`}
        </span>
        <Freshness updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} refreshFailed={query.isRefetchError} />
      </div>
      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4 xl:grid-cols-7">
        {SUMMARY.map((item) => (
          <div key={item.key} className="rounded-md border px-3 py-2">
            <dt className="text-xs text-muted-foreground">{item.label}</dt>
            <dd className="mt-1 text-base font-semibold">
              <ApmValue value={summary[item.key]} unit={item.unit} />
            </dd>
          </div>
        ))}
      </dl>
      <RedCharts series={series} />
    </div>
  );
}

function Endpoints({
  selection,
  window,
  onSelect,
}: {
  selection: ApmSelection;
  window: TimeWindow;
  onSelect: (method: string, route: string) => void;
}) {
  const query = useApmEndpoints(selection, window);
  if (query.isPending) return <PanelSkeleton rows={4} className="p-4" label="Loading endpoints" />;
  if (!query.data) {
    return (
      <div className="p-4">
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      </div>
    );
  }
  const { items, truncated } = query.data;
  const freshness = (
    <div className="flex justify-end border-b px-4 py-1">
      <Freshness updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} refreshFailed={query.isRefetchError} />
    </div>
  );
  if (items.length === 0) {
    return (
      <>
        {freshness}
        <EmptyState title="No endpoints">No request duration metric was received for this service in this window.</EmptyState>
      </>
    );
  }
  return (
    <div className="overflow-x-auto">
      {freshness}
      <table className="w-full text-sm">
        <caption className="sr-only">Endpoints by request count; select one to filter the page</caption>
        <thead>
          <tr className="border-b text-left text-xs text-muted-foreground">
            <th scope="col" className="py-2 pr-3 pl-4 font-medium">Endpoint</th>
            <th scope="col" className="px-3 py-2 font-medium">Request rate</th>
            <th scope="col" className="px-3 py-2 font-medium">Error ratio</th>
            <th scope="col" className="py-2 pr-4 pl-3 font-medium">p95</th>
          </tr>
        </thead>
        <tbody>
          {items.map((item) => {
            const selected = item.route === selection.route && item.method === (selection.method ?? "");
            return (
              <tr key={JSON.stringify([item.protocol, item.method, item.route])} className={cn("border-b last:border-0", selected && "bg-primary/10")}>
                <th scope="row" className="py-2.5 pr-3 pl-4 text-left font-normal">
                  <button
                    type="button"
                    aria-pressed={selected}
                    onClick={() => onSelect(item.method, item.route)}
                    className="text-left font-mono text-xs text-primary hover:underline"
                  >
                    {item.method} {item.route}
                  </button>
                </th>
                <td className="px-3 py-2.5 whitespace-nowrap"><ApmValue value={item.summary.rate} unit="rate" /></td>
                <td className="px-3 py-2.5 whitespace-nowrap"><ApmValue value={item.summary.errorRatio} unit="ratio" /></td>
                <td className="py-2.5 pr-4 pl-3 whitespace-nowrap"><ApmValue value={item.summary.p95} unit="seconds" /></td>
              </tr>
            );
          })}
        </tbody>
      </table>
      {truncated && (
        <p className="border-t px-4 py-2 text-xs text-muted-foreground">
          Only the {items.length} endpoints with most requests are listed.
        </p>
      )}
    </div>
  );
}

export default function ServiceDetail() {
  const { ownerId } = useIdentity();
  const [window, setWindow] = useApmWindow();
  const [params, setParams] = useUrlSearchParams();
  const selection: ApmSelection = {
    service: params.get("service") ?? "",
    namespace: params.get("namespace") ?? "",
    environment: params.get("environment") ?? "",
    method: params.get("method") ?? undefined,
    route: params.get("route") ?? undefined,
  };
  const endpoint = selection.route === undefined ? "" : `${selection.method ?? ""} ${selection.route}`.trim();
  const key = JSON.stringify([ownerId, window, selection]);
  // Only the open view queries: an owner has few queries in flight.
  const view = VIEWS.find((item) => item.id === params.get("view"))?.id ?? "requests";
  const viewKey = JSON.stringify([ownerId, window, selection.service, selection.namespace, selection.environment]);

  function selectView(next: string) {
    if (!next) return; // a single selection cannot be cleared
    setParams((prev) => {
      const copy = new URLSearchParams(prev);
      if (next === "requests") copy.delete("view");
      else copy.set("view", next);
      return copy;
    });
  }

  function selectEndpoint(method: string, route: string | undefined) {
    setParams((prev) => {
      const next = new URLSearchParams(prev);
      if (route === undefined) {
        next.delete("method");
        next.delete("route");
      } else {
        next.set("method", method);
        next.set("route", route);
      }
      return next;
    });
  }

  const back = (
    <Button asChild size="sm" variant="ghost">
      <Link href={withWindow("/apm", window)}>
        <ChevronLeft aria-hidden /> All services
      </Link>
    </Button>
  );

  if (!selection.service) {
    return (
      <EmptyState title="No service selected" action={back}>
        Choose a service from the APM inventory.
      </EmptyState>
    );
  }

  const name = selection.namespace ? `${selection.namespace}/${selection.service}` : selection.service;
  return (
    <div className="space-y-5">
      <PageHeader
        title={name}
        description={`Environment: ${selection.environment || "not set"}${endpoint ? ` · endpoint ${endpoint}` : ""}`}
        actions={
          <>
            {back}
            <Button asChild size="sm" variant="outline">
              <Link href={withWindow("/apm/map", window)}>Service map</Link>
            </Button>
          </>
        }
      />
      {window === "7d" ? (
        <UnsupportedWindow onSelect={setWindow} />
      ) : (
        <>
          <ToggleGroup
            type="single"
            variant="outline"
            size="sm"
            aria-label="Service view"
            value={view}
            onValueChange={selectView}
          >
            {VIEWS.map((item) => (
              <ToggleGroupItem key={item.id} value={item.id}>
                {item.label}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
          {view === "requests" && (
            <>
              <Panel
                title={endpoint ? `Requests to ${endpoint}` : "Requests"}
                actions={
                  endpoint ? (
                    <Button size="sm" variant="outline" onClick={() => selectEndpoint("", undefined)}>
                      All endpoints
                    </Button>
                  ) : undefined
                }
              >
                <RedSummary selection={selection} window={window} />
              </Panel>
              <Panel title="Endpoints" bodyClassName="p-0">
                <Endpoints selection={selection} window={window} onSelect={selectEndpoint} />
              </Panel>
              <Panel title="Sample traces" description="Failed requests first, then the slowest. At most 20, one per trace." bodyClassName="p-0">
                <TraceSamples key={key} selection={selection} window={window} />
              </Panel>
            </>
          )}
          {view === "runtime" && (
            <Panel title="Runtime" description="Latest, minimum and maximum of the reported runtime metrics." bodyClassName="p-0">
              <RuntimeView selection={selection} window={window} />
            </Panel>
          )}
          {view === "exceptions" && (
            <Panel title="Exceptions" description="From stored spans of the whole service. Messages are sanitized." bodyClassName="p-0">
              <ExceptionsView key={viewKey} selection={selection} window={window} />
            </Panel>
          )}
          {view === "database" && (
            <Panel title="Database" description="From stored spans of the whole service. Literals are replaced." bodyClassName="p-0">
              <DatabaseView key={viewKey} selection={selection} window={window} />
            </Panel>
          )}
        </>
      )}
    </div>
  );
}
