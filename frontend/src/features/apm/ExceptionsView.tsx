"use client";

import { useState } from "react";
import type { ApmSelection } from "@/api/client";
import type { TimeWindow } from "@/api/schemas";
import { Freshness } from "@/components/states/Freshness";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { formatUtc } from "@/lib/format";
import { useApmExceptions } from "./hooks";
import { TraceSpans } from "./TraceSamples";

export default function ExceptionsView({ selection, window }: { selection: ApmSelection; window: TimeWindow }) {
  const query = useApmExceptions(selection, window);
  const [traceId, setTraceId] = useState("");
  if (query.isPending) return <PanelSkeleton rows={4} className="p-4" label="Loading exceptions" />;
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
        <EmptyState title="No exceptions stored">No stored span of this service recorded an exception in this window.</EmptyState>
      </>
    );
  }
  return (
    <>
      {freshness}
      <ul className="divide-y" aria-label="Exceptions">
        {items.map((item) => (
          <li key={JSON.stringify([item.type, item.message])} className="space-y-1 px-4 py-3 text-sm">
            <div className="flex flex-wrap items-baseline gap-x-3">
              <span className="font-mono text-xs font-medium break-all">{item.type || "Unknown type"}</span>
              <span className="min-w-0 break-words">
                {item.message || <span className="text-muted-foreground">Message not stored</span>}
              </span>
            </div>
            <div className="flex flex-wrap items-center gap-x-3 text-xs text-muted-foreground">
              <span>
                {item.count} {item.count === 1 ? "span" : "spans"} · last {formatUtc(item.lastSeenAt)}
              </span>
              <Button
                size="sm"
                variant="link"
                className="h-auto p-0"
                aria-pressed={item.traceId === traceId}
                onClick={() => setTraceId(item.traceId)}
              >
                View latest trace
              </Button>
            </div>
            {item.stackTrace && (
              <details>
                <summary className="cursor-pointer text-xs text-muted-foreground">Stack trace of the latest one</summary>
                <pre className="mt-1 max-h-64 overflow-auto rounded-md bg-muted p-2 text-xs">{item.stackTrace}</pre>
              </details>
            )}
          </li>
        ))}
      </ul>
      {truncated && (
        <p className="border-t px-4 py-2 text-xs text-muted-foreground">Only the {items.length} most frequent are listed.</p>
      )}
      {traceId && <TraceSpans key={traceId} traceId={traceId} />}
    </>
  );
}
