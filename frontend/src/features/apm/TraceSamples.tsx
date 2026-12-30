"use client";

import { useState } from "react";
import type { ApmSelection } from "@/api/client";
import type { ApmSpanStatus, TimeWindow } from "@/api/schemas";
import { Freshness } from "@/components/states/Freshness";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { formatUtc } from "@/lib/format";
import { cn } from "@/lib/utils";
import { ApmValue } from "./ApmValue";
import { useApmSamples } from "./hooks";
import { TraceWaterfall } from "./TraceWaterfall";

const STATUS_LABELS: Record<ApmSpanStatus, string> = { ok: "OK", error: "Error", unset: "Not set" };

function Status({ status }: { status: ApmSpanStatus }) {
  return <span className={cn(status === "error" ? "font-medium text-unhealthy-fg" : "text-muted-foreground")}>{STATUS_LABELS[status]}</span>;
}

export function TraceSpans({ traceId }: { traceId: string }) {
  return <TraceWaterfall traceId={traceId} />;
}

export function TraceSamples({ selection, window }: { selection: ApmSelection; window: TimeWindow }) {
  const query = useApmSamples(selection, window);
  const [traceId, setTraceId] = useState("");

  if (query.isPending) return <PanelSkeleton rows={4} className="p-4" label="Loading sample traces" />;
  if (!query.data) {
    return (
      <div className="p-4">
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      </div>
    );
  }
  const { items } = query.data;
  const freshness = (
    <div className="flex justify-end border-b px-4 py-1">
      <Freshness updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} refreshFailed={query.isRefetchError} />
    </div>
  );
  if (items.length === 0 && !traceId) {
    return (
      <>
        {freshness}
        <EmptyState title="No sample available">
          No stored trace matches this selection. Producers can sample traces, so metrics can exist without one.
        </EmptyState>
      </>
    );
  }
  return (
    <>
      {freshness}
      <ul className="divide-y" aria-label="Sample traces">
        {items.map((item) => (
          <li key={item.traceId}>
            <button
              type="button"
              aria-pressed={item.traceId === traceId}
              onClick={() => setTraceId(item.traceId)}
              className={cn(
                "flex w-full flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2.5 text-left text-sm hover:bg-muted/50",
                item.traceId === traceId && "bg-primary/10",
              )}
            >
              <span className="min-w-0 flex-1 truncate font-mono text-xs">{item.name}</span>
              <Status status={item.status} />
              <ApmValue value={item.duration} unit="seconds" />
              <span className="font-mono text-xs text-muted-foreground tabular">{formatUtc(item.startedAt)}</span>
            </button>
          </li>
        ))}
      </ul>
      {traceId && <TraceSpans key={traceId} traceId={traceId} />}
    </>
  );
}
