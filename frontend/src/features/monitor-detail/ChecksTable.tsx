"use client";
import { useQuery } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, RotateCcw } from "lucide-react";
import { useState } from "react";
import { queryKeys } from "@/api/queryKeys";
import type { Check, TimeWindow } from "@/api/schemas";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { useIdentity } from "@/identity/identity";
import { failureLabel, formatMs, formatUtc } from "@/lib/format";
import { WINDOW_MS } from "@/lib/timeWindow";
import { cn } from "@/lib/utils";

export const CHECKS_PAGE_SIZE = 25;

interface FixedRange {
  from: string;
  to: string;
}

function rangeFor(window: TimeWindow, now = Date.now()): FixedRange {
  return { from: new Date(now - WINDOW_MS[window]).toISOString(), to: new Date(now).toISOString() };
}

function Outcome({ c }: { c: Check }) {
  if (c.outcome === "unknown") {
    return <span className="text-unknown-fg">Unknown</span>;
  }
  if (c.failureReason === "canceled") {
    return <span className="text-neutral-fg">Canceled</span>;
  }
  return c.outcome === "healthy" ? (
    <span className="text-healthy-fg">Healthy</span>
  ) : (
    <span className="text-unhealthy-fg">Failed</span>
  );
}

/**
 * Newest-first check history inside a fixed UTC range. Prefer an explicit
 * server-anchored range (summary/overview window) so tables and charts agree.
 * Paging never moves the range; the parent remounts on window change.
 */
export function ChecksTable({
  monitorId,
  window,
  fixedRange,
}: {
  monitorId: string;
  window: TimeWindow;
  fixedRange?: FixedRange;
}) {
  const { ownerId, api, switching } = useIdentity();
  const [range, setRange] = useState<FixedRange>(() => fixedRange ?? rangeFor(window));
  const [cursors, setCursors] = useState<string[]>([""]);
  const cursor = cursors.at(-1) ?? "";

  const query = useQuery({
    queryKey: queryKeys.checks(ownerId, monitorId, range.from, range.to, cursor),
    queryFn: ({ signal }) =>
      api.listChecks(monitorId, { ...range, limit: CHECKS_PAGE_SIZE, cursor: cursor || undefined }, signal),
    enabled: !switching,
    staleTime: Infinity,
  });

  function jumpToNow() {
    setRange(rangeFor(window));
    setCursors([""]);
  }

  return (
    <div>
      <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5 text-xs text-muted-foreground">
        <span className="tabular" data-testid="checks-range">
          Fixed range {formatUtc(range.from)} → {formatUtc(range.to)} · page {cursors.length}
        </span>
        <Button size="sm" variant="ghost" className="h-7 text-xs" onClick={jumpToNow}>
          <RotateCcw aria-hidden /> Jump to now
        </Button>
      </div>

      {query.isPending ? (
        <PanelSkeleton rows={6} className="p-4" label="Loading checks" />
      ) : query.isError ? (
        <div className="p-4">
          <ErrorState error={query.error} onRetry={() => void query.refetch()} />
        </div>
      ) : query.data.items.length === 0 ? (
        <EmptyState title="No checks in this range">
          {cursors.length > 1 ? "No older checks." : "No checks were recorded between these times."}
        </EmptyState>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full min-w-[640px] text-sm">
            <caption className="sr-only">Check history, newest first, times in UTC</caption>
            <thead>
              <tr className="border-b text-left text-xs text-muted-foreground">
                <th scope="col" className="py-2 pr-3 pl-4 font-medium">Scheduled (UTC)</th>
                <th scope="col" className="px-3 py-2 font-medium">Location</th>
                <th scope="col" className="px-3 py-2 font-medium">Outcome</th>
                <th scope="col" className="px-3 py-2 font-medium">HTTP</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Duration</th>
                <th scope="col" className="py-2 pr-4 pl-3 font-medium">Reason</th>
              </tr>
            </thead>
            <tbody>
              {query.data.items.map((c) => (
                <tr
                  key={c.id}
                  className={cn(
                    "border-b last:border-0",
                    c.outcome === "unhealthy" && c.failureReason !== "canceled" && "bg-unhealthy/[0.04]",
                    c.outcome === "unknown" && "bg-unknown/[0.04]",
                  )}
                >
                  <td className="py-2 pr-3 pl-4 font-mono text-xs whitespace-nowrap tabular">{formatUtc(c.scheduledAt)}</td>
                  <td className="px-3 py-2 font-mono text-xs">{c.locationId || "public"}</td>
                  <td className="px-3 py-2"><Outcome c={c} /></td>
                  <td className="px-3 py-2 font-mono tabular">{c.statusCode ?? "—"}</td>
                  <td className="px-3 py-2 text-right font-mono whitespace-nowrap tabular">{formatMs(c.durationMs)}</td>
                  <td className="py-2 pr-4 pl-3 text-muted-foreground">{c.failureReason ? failureLabel(c.failureReason) : "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <div className="flex items-center justify-end gap-2 border-t px-4 py-2">
        <Button size="sm" variant="outline" disabled={cursors.length === 1} onClick={() => setCursors((c) => c.slice(0, -1))}>
          <ChevronLeft aria-hidden /> Newer
        </Button>
        <Button
          size="sm"
          variant="outline"
          disabled={!query.data?.nextCursor}
          onClick={() => query.data?.nextCursor && setCursors((c) => [...c, query.data.nextCursor])}
        >
          Older <ChevronRight aria-hidden />
        </Button>
      </div>
    </div>
  );
}
