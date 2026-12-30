"use client";

import Link from "next/link";
import { useState } from "react";
import type { ApmTrace } from "@/api/schemas";
import { withWindow } from "@/lib/timeWindow";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { formatUtc } from "@/lib/format";
import { cn } from "@/lib/utils";
import { ApmValue } from "./ApmValue";
import { useApmTrace } from "./hooks";

const STATUS_LABELS = { ok: "OK", error: "Error", unset: "Not set" } as const;
const PARENT_LABELS = {
  root: "root",
  resolved: "child",
  missing: "missing parent",
  cycle: "cycle",
} as const;

type Span = ApmTrace["spans"][number];

function resolvedParent(span: Span, byId: Map<string, Span>): boolean {
  if (span.parentStatus) return span.parentStatus === "resolved" && byId.has(span.parentSpanId);
  return span.parentSpanId !== "" && byId.has(span.parentSpanId);
}

function parentStatusOf(span: Span, byId: Map<string, Span>): NonNullable<Span["parentStatus"]> {
  if (span.parentStatus) return span.parentStatus;
  if (!span.parentSpanId) return "root";
  return byId.has(span.parentSpanId) ? "resolved" : "missing";
}

function treeOrder(spans: Span[]): Span[] {
  const byId = new Map(spans.map((span) => [span.spanId, span]));
  const children = new Map<string, Span[]>();
  const roots: Span[] = [];
  for (const span of spans) {
    if (resolvedParent(span, byId)) {
      const siblings = children.get(span.parentSpanId);
      if (siblings) siblings.push(span);
      else children.set(span.parentSpanId, [span]);
    } else {
      roots.push(span);
    }
  }
  const ordered: Span[] = [];
  const seen = new Set<string>();
  const walk = (span: Span) => {
    if (seen.has(span.spanId)) return;
    seen.add(span.spanId);
    ordered.push(span);
    for (const child of children.get(span.spanId) ?? []) walk(child);
  };
  roots.forEach(walk);
  spans.filter((span) => !seen.has(span.spanId)).forEach(walk);
  return ordered;
}

function spanStart(span: Span): number {
  return Date.parse(span.startedAt);
}

function bar(span: Span, origin: number, spanMs: number): { left: string; width: string } {
  const duration = span.duration.value;
  if (duration === null || spanMs <= 0) return { left: "0%", width: "0%" };
  const left = Math.max(0, ((spanStart(span) - origin) / spanMs) * 100);
  const width = Math.max(0.5, (duration * 1000 * 100) / spanMs);
  return { left: `${Math.min(left, 100)}%`, width: `${Math.min(width, 100 - Math.min(left, 100))}%` };
}

export function TraceWaterfall({ traceId }: { traceId: string }) {
  const query = useApmTrace(traceId);
  const [selected, setSelected] = useState("");
  if (query.isPending) return <PanelSkeleton rows={4} className="p-4" label="Loading spans" />;
  if (!query.data) {
    return (
      <div className="p-4">
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      </div>
    );
  }
  const { spans, truncated, incomplete, reasons, coverage } = query.data;
  if (spans.length === 0) {
    return <EmptyState title="No spans">This trace has no stored spans for the current owner.</EmptyState>;
  }
  const origin = Math.min(...spans.map(spanStart));
  const ends = spans.map((span) => spanStart(span) + (span.duration.value ?? 0) * 1000);
  const spanMs = Math.max(...ends) - origin;
  const current = spans.find((span) => span.spanId === selected) ?? spans[0];
  if (!current) {
    return <EmptyState title="No spans">This trace has no stored spans for the current owner.</EmptyState>;
  }

  return (
    <div className="border-t">
      <p className="px-4 py-2 text-xs text-muted-foreground">
        Waterfall of trace <span className="font-mono">{traceId}</span>. Coverage is {coverage}.
        {incomplete && ` Incomplete: ${reasons.join(", ") || "partial evidence"}.`}
        {truncated && ` Only the first ${spans.length} spans are shown.`}
      </p>
      <p className="px-4 pb-2 text-sm">
        <Link href={withWindow("/logs", "1h", { traceId })} className="underline-offset-4 hover:underline">
          Logs of this trace
        </Link>
        {current.spanId && (
          <>
            {" · "}
            <Link href={withWindow("/logs", "1h", { traceId, spanId: current.spanId })} className="underline-offset-4 hover:underline">
              Logs of this span
            </Link>
          </>
        )}
      </p>
      <div className="overflow-x-auto">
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
              <th scope="col" className="px-3 py-2 font-medium">Timing</th>
              <th scope="col" className="px-3 py-2 font-medium">Duration</th>
              <th scope="col" className="py-2 pr-4 pl-3 font-medium">Status</th>
            </tr>
          </thead>
          <tbody>
            {treeOrder(spans).map((span) => {
              const place = bar(span, origin, spanMs);
              const byId = new Map(spans.map((item) => [item.spanId, item]));
              const parentStatus = parentStatusOf(span, byId);
              return (
                <tr key={span.spanId} className={cn("border-b last:border-0", span.spanId === current.spanId && "bg-primary/10")}>
                  <td className="py-2 pr-3 pl-4 font-mono text-xs" style={{ paddingLeft: `${1 + Math.min(span.depth, 8)}rem` }}>
                    <button type="button" className="text-left" onClick={() => setSelected(span.spanId)}>
                      {span.name}
                    </button>
                    {parentStatus === "resolved" && (
                      <span className="sr-only">, child of {byId.get(span.parentSpanId)?.name ?? span.parentSpanId}</span>
                    )}
                    {parentStatus !== "resolved" && parentStatus !== "root" && (
                      <span className="sr-only">, {PARENT_LABELS[parentStatus]}</span>
                    )}
                    {span.clockSkew && <span className="sr-only">, clock skew</span>}
                  </td>
                  <td className="px-3 py-2">{span.service}</td>
                  <td className="px-3 py-2 text-muted-foreground">{span.kind || "not set"}</td>
                  <td className="px-3 py-2">
                    <div className="relative h-2 w-40 rounded bg-muted" aria-hidden>
                      <div className="absolute h-2 rounded bg-primary" style={{ left: place.left, width: place.width }} />
                    </div>
                  </td>
                  <td className="px-3 py-2 whitespace-nowrap">
                    <ApmValue value={span.duration} unit="seconds" />
                  </td>
                  <td className="py-2 pr-4 pl-3">{STATUS_LABELS[span.status]}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <dl className="grid gap-1 px-4 py-3 text-sm">
        <div>
          <dt className="text-xs text-muted-foreground">Selected span</dt>
          <dd className="font-mono text-xs">{current.name}</dd>
        </div>
        <div>
          <dt className="text-xs text-muted-foreground">Parent</dt>
          <dd>{PARENT_LABELS[parentStatusOf(current, new Map(spans.map((item) => [item.spanId, item])))]}</dd>
        </div>
        <div>
          <dt className="text-xs text-muted-foreground">Started</dt>
          <dd>{formatUtc(current.startedAt)}</dd>
        </div>
        {current.clockSkew && <p>This span starts before its parent. Durations stay those of each span.</p>}
        {parentStatusOf(current, new Map(spans.map((item) => [item.spanId, item]))) === "missing" && (
          <p>The parent span is not stored. No parent was inferred.</p>
        )}
        {parentStatusOf(current, new Map(spans.map((item) => [item.spanId, item]))) === "cycle" && (
          <p>This span is part of a cycle. The walk stopped.</p>
        )}
        {current.peerService && (
          <div>
            <dt className="text-xs text-muted-foreground">Peer service</dt>
            <dd>{current.peerService}</dd>
          </div>
        )}
        {current.serverAddress && (
          <div>
            <dt className="text-xs text-muted-foreground">Server address</dt>
            <dd>{current.serverAddress}</dd>
          </div>
        )}
      </dl>
    </div>
  );
}
