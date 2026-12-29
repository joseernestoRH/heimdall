"use client";

import { useState } from "react";
import type { ApmSelection } from "@/api/client";
import type { ApmSpanStatus, ApmTrace, TimeWindow } from "@/api/schemas";
import { Freshness } from "@/components/states/Freshness";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { formatUtc } from "@/lib/format";
import { cn } from "@/lib/utils";
import { ApmValue } from "./ApmValue";
import { useApmSamples, useApmTrace } from "./hooks";

const STATUS_LABELS: Record<ApmSpanStatus, string> = { ok: "OK", error: "Error", unset: "Not set" };
const MAX_INDENT = 8;

function Status({ status }: { status: ApmSpanStatus }) {
  return <span className={cn(status === "error" ? "font-medium text-unhealthy-fg" : "text-muted-foreground")}>{STATUS_LABELS[status]}</span>;
}

type Span = ApmTrace["spans"][number];
interface Row {
  span: Span;
  depth: number;
  parent?: Span;
}

/**
 * Parents followed by their children, siblings by start time. Spans with a
 * missing parent are roots; spans only reachable through a cycle stay listed.
 */
function treeRows(spans: Span[]): Row[] {
  const byId = new Map(spans.map((s) => [s.spanId, s]));
  const children = new Map<string, Span[]>();
  const roots: Span[] = [];
  for (const span of spans) {
    if (span.parentSpanId !== span.spanId && byId.has(span.parentSpanId)) {
      const siblings = children.get(span.parentSpanId);
      if (siblings) siblings.push(span);
      else children.set(span.parentSpanId, [span]);
    } else {
      roots.push(span);
    }
  }
  const rows: Row[] = [];
  const seen = new Set<string>();
  const walk = (start: Span) => {
    const stack: Row[] = [{ span: start, depth: 0 }];
    for (let row = stack.pop(); row; row = stack.pop()) {
      if (seen.has(row.span.spanId)) continue;
      seen.add(row.span.spanId);
      rows.push(row);
      for (const child of [...(children.get(row.span.spanId) ?? [])].reverse()) {
        stack.push({ span: child, depth: row.depth + 1, parent: row.span });
      }
    }
  };
  roots.forEach(walk);
  spans.filter((s) => !seen.has(s.spanId)).forEach(walk);
  return rows;
}

export function TraceSpans({ traceId }: { traceId: string }) {
  const query = useApmTrace(traceId);
  if (query.isPending) return <PanelSkeleton rows={4} className="p-4" label="Loading spans" />;
  if (!query.data) {
    return (
      <div className="p-4">
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      </div>
    );
  }
  const { spans, truncated } = query.data;
  return (
    <div className="overflow-x-auto border-t">
      <table className="w-full text-sm">
        <caption className="px-4 py-2 text-left text-xs text-muted-foreground">
          Spans of trace <span className="font-mono">{traceId}</span>, children under their parent
          {truncated && `. Only the first ${spans.length} spans are shown.`}
        </caption>
        <thead>
          <tr className="border-b text-left text-xs text-muted-foreground">
            <th scope="col" className="py-2 pr-3 pl-4 font-medium">Span</th>
            <th scope="col" className="px-3 py-2 font-medium">Service</th>
            <th scope="col" className="px-3 py-2 font-medium">Kind</th>
            <th scope="col" className="px-3 py-2 font-medium">Duration</th>
            <th scope="col" className="py-2 pr-4 pl-3 font-medium">Status</th>
          </tr>
        </thead>
        <tbody>
          {treeRows(spans).map(({ span, depth, parent }) => (
            <tr key={span.spanId} className="border-b last:border-0">
              <td className="py-2 pr-3 pl-4 font-mono text-xs" style={{ paddingLeft: `${1 + Math.min(depth, MAX_INDENT)}rem` }}>
                {span.name}
                {parent && <span className="sr-only">, child of {parent.name}</span>}
              </td>
              <td className="px-3 py-2">{span.service}</td>
              <td className="px-3 py-2 text-muted-foreground">{span.kind || "not set"}</td>
              <td className="px-3 py-2 whitespace-nowrap"><ApmValue value={span.duration} unit="seconds" /></td>
              <td className="py-2 pr-4 pl-3"><Status status={span.status} /></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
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
