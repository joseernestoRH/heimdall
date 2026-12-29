"use client";

import { useState } from "react";
import type { ApmSelection } from "@/api/client";
import type { TimeWindow } from "@/api/schemas";
import { Freshness } from "@/components/states/Freshness";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { ApmValue } from "./ApmValue";
import { useApmDatabase } from "./hooks";
import { TraceSpans } from "./TraceSamples";

export default function DatabaseView({ selection, window }: { selection: ApmSelection; window: TimeWindow }) {
  const query = useApmDatabase(selection, window);
  const [traceId, setTraceId] = useState("");
  if (query.isPending) return <PanelSkeleton rows={4} className="p-4" label="Loading database calls" />;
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
  if (items.length === 0 && !traceId) {
    return (
      <>
        {freshness}
        <EmptyState title="No database calls stored">No stored span of this service called a database in this window.</EmptyState>
      </>
    );
  }
  return (
    <>
      {freshness}
      <div className="overflow-x-auto">
        <table className="w-full text-sm">
          <caption className="sr-only">Database statements by total time, counted from stored spans</caption>
          <thead>
            <tr className="border-b text-left text-xs text-muted-foreground">
              <th scope="col" className="py-2 pr-3 pl-4 font-medium">Statement</th>
              <th scope="col" className="px-3 py-2 font-medium">Calls</th>
              <th scope="col" className="px-3 py-2 font-medium">Errors</th>
              <th scope="col" className="px-3 py-2 font-medium">Average</th>
              <th scope="col" className="px-3 py-2 font-medium">Slowest</th>
              <th scope="col" className="py-2 pr-4 pl-3 font-medium">Trace</th>
            </tr>
          </thead>
          <tbody>
            {items.map((item) => (
              <tr key={JSON.stringify([item.system, item.operation, item.statement])} className="border-b align-top last:border-0">
                <th scope="row" className="py-2 pr-3 pl-4 text-left font-normal">
                  <span className="block font-mono text-xs break-all">{item.statement || "Statement not stored"}</span>
                  <span className="text-xs text-muted-foreground">
                    {[item.system, item.operation !== item.system && item.operation].filter(Boolean).join(" · ")}
                  </span>
                </th>
                <td className="tabular px-3 py-2">{item.count}</td>
                <td className="tabular px-3 py-2">{item.errors}</td>
                <td className="px-3 py-2 whitespace-nowrap"><ApmValue value={item.averageDuration} unit="seconds" /></td>
                <td className="px-3 py-2 whitespace-nowrap"><ApmValue value={item.maxDuration} unit="seconds" /></td>
                <td className="py-2 pr-4 pl-3">
                  <Button
                    size="sm"
                    variant="link"
                    className="h-auto p-0"
                    aria-pressed={item.traceId === traceId}
                    onClick={() => setTraceId(item.traceId)}
                  >
                    View slowest
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {truncated && (
        <p className="border-t px-4 py-2 text-xs text-muted-foreground">
          Only the {items.length} statements with most total time are listed.
        </p>
      )}
      {traceId && <TraceSpans key={traceId} traceId={traceId} />}
    </>
  );
}
