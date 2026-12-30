"use client";

import { ChevronLeft, ChevronRight, Gauge } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import type { ApmServices, TimeWindow } from "@/api/schemas";
import { PageHeader, Panel } from "@/components/layout/Panel";
import { Freshness } from "@/components/states/Freshness";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { useIdentity } from "@/identity/identity";
import { formatUtc } from "@/lib/format";
import { WINDOW_LABELS, withWindow } from "@/lib/timeWindow";
import { ApmValue, UnsupportedWindow } from "./ApmValue";
import { useApmServices, useApmWindow } from "./hooks";
import { TraceSearch } from "./TraceSearch";

export function serviceHref(service: ApmServices["items"][number], window: TimeWindow): string {
  const params = new URLSearchParams({ service: service.name });
  if (service.namespace) params.set("namespace", service.namespace);
  if (service.environment) params.set("environment", service.environment);
  return withWindow(`/apm/service?${params.toString()}`, window);
}

function ServiceInventory({ window }: { window: TimeWindow }) {
  const [cursors, setCursors] = useState<string[]>([""]);
  const query = useApmServices(window, cursors.at(-1) ?? "");

  if (query.isPending) return <PanelSkeleton rows={6} className="p-4" label="Loading services" />;
  const nextCursor = query.data?.nextCursor;
  // Outside the data, so a page that fails can still be left.
  const pager = (
    <div className="flex items-center justify-end gap-2 border-t px-4 py-2">
      <Button size="sm" variant="outline" disabled={cursors.length === 1} onClick={() => setCursors((c) => c.slice(0, -1))}>
        <ChevronLeft aria-hidden /> Previous
      </Button>
      <Button size="sm" variant="outline" disabled={!nextCursor} onClick={() => setCursors((c) => [...c, nextCursor ?? ""])}>
        Next <ChevronRight aria-hidden />
      </Button>
    </div>
  );
  if (!query.data) {
    return (
      <>
        <div className="p-4">
          <ErrorState error={query.error} onRetry={() => void query.refetch()} />
        </div>
        {cursors.length > 1 && pager}
      </>
    );
  }
  const { items, lastSampleAt, unidentifiedRecords } = query.data;

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2 text-xs text-muted-foreground">
        <span>
          Page {cursors.length} · {WINDOW_LABELS[window].toLowerCase()}
          {lastSampleAt && ` · latest sample ${formatUtc(lastSampleAt)}`}
        </span>
        <Freshness updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} refreshFailed={query.isRefetchError} />
      </div>
      {unidentifiedRecords > 0 && (
        <p className="border-b px-4 py-2 text-sm">{unidentifiedRecords} unidentified records</p>
      )}
      {items.length === 0 ? (
        <EmptyState icon={<Gauge aria-hidden className="size-5" />} title={cursors.length > 1 ? "No more services" : unidentifiedRecords > 0 ? "No identified services" : "No services"}>
          {unidentifiedRecords > 0
            ? "Telemetry without a service name is counted separately and is not listed as a service."
            : "No service sent telemetry in this window. Send OpenTelemetry data with an ingest credential of this owner."}
        </EmptyState>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <caption className="sr-only">Services with request rate, error ratio and latency</caption>
            <thead>
              <tr className="border-b text-left text-xs text-muted-foreground">
                <th scope="col" className="py-2 pr-3 pl-4 font-medium">Service</th>
                <th scope="col" className="px-3 py-2 font-medium">Environment</th>
                <th scope="col" className="px-3 py-2 font-medium">Request rate</th>
                <th scope="col" className="px-3 py-2 font-medium">Error ratio</th>
                <th scope="col" className="px-3 py-2 font-medium">p50</th>
                <th scope="col" className="px-3 py-2 font-medium">p95</th>
                <th scope="col" className="py-2 pr-4 pl-3 font-medium">p99</th>
              </tr>
            </thead>
            <tbody>
              {items.map((item) => (
                <tr key={JSON.stringify([item.namespace, item.name, item.environment])} className="border-b last:border-0">
                  <th scope="row" className="py-2.5 pr-3 pl-4 text-left font-medium">
                    <Link href={serviceHref(item, window)} className="text-primary hover:underline">
                      {item.namespace ? `${item.namespace}/${item.name}` : item.name}
                    </Link>
                  </th>
                  <td className="px-3 py-2.5 font-mono text-xs">{item.environment || "not set"}</td>
                  <td className="px-3 py-2.5 whitespace-nowrap"><ApmValue value={item.summary.rate} unit="rate" /></td>
                  <td className="px-3 py-2.5 whitespace-nowrap"><ApmValue value={item.summary.errorRatio} unit="ratio" /></td>
                  <td className="px-3 py-2.5 whitespace-nowrap"><ApmValue value={item.summary.p50} unit="seconds" /></td>
                  <td className="px-3 py-2.5 whitespace-nowrap"><ApmValue value={item.summary.p95} unit="seconds" /></td>
                  <td className="py-2.5 pr-4 pl-3 whitespace-nowrap"><ApmValue value={item.summary.p99} unit="seconds" /></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {pager}
    </>
  );
}

export default function ApmPage() {
  const { ownerId } = useIdentity();
  const [window, setWindow] = useApmWindow();
  return (
    <div className="space-y-5">
      <PageHeader title="APM" description="Request rate, errors and latency of the services that send telemetry for this owner." />
      <Panel bodyClassName="p-0">
        {window === "7d" ? (
          <UnsupportedWindow onSelect={setWindow} />
        ) : (
          <ServiceInventory key={`${ownerId}:${window}`} window={window} />
        )}
      </Panel>
      {window !== "7d" && (
        <Panel title="Trace search" bodyClassName="p-0">
          <TraceSearch key={`${ownerId}:${window}`} window={window} />
        </Panel>
      )}
    </div>
  );
}
