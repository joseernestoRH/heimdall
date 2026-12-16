"use client";
import { CircleCheck, Siren } from "lucide-react";
import Link from "next/link";
import type { OverviewRow, TimeWindow } from "@/api/schemas";
import { EmptyState } from "@/components/states/States";
import { StatusBadge } from "@/components/status/StatusBadge";
import { failureLabel, formatDuration, formatRelative, formatUtcCompact } from "@/lib/format";
import { withWindow } from "@/lib/timeWindow";
import { useNow } from "@/lib/useNow";

function lastCheckText(row: OverviewRow, now: number): string {
  const c = row.latestCheck;
  if (!c) return row.statusResolution === "incomplete" ? "Latest check not found within read budget" : "No checks yet";
  const result =
    c.outcome === "healthy"
      ? "healthy"
      : c.outcome === "unknown"
        ? failureLabel(c.failureReason)
        : c.statusCode
          ? `HTTP ${c.statusCode}`
          : failureLabel(c.failureReason);
  return `Last check ${formatRelative(c.checkedAt, now)}: ${result}`;
}

export function NeedsAttention({ rows, window }: { rows: OverviewRow[]; window: TimeWindow }) {
  const now = useNow(5000);
  if (rows.length === 0) {
    return (
      <EmptyState title="Nothing needs attention" icon={<CircleCheck aria-hidden className="size-5 text-healthy-fg" />}>
        No open incidents and no unhealthy or unknown monitors in this scope.
      </EmptyState>
    );
  }
  return (
    <ul className="-my-1 divide-y">
      {rows.map((row) => (
        <li key={row.monitor.id} className="flex flex-wrap items-start gap-x-3 gap-y-1.5 py-2.5">
          <StatusBadge status={row.status} size="sm" className="mt-0.5" />
          <div className="min-w-0 flex-1">
            <Link
              href={withWindow(`/monitors/${encodeURIComponent(row.monitor.id)}`, window)}
              className="block truncate text-sm font-medium hover:underline"
            >
              {row.monitor.name}
            </Link>
            <p className="text-xs text-muted-foreground">{lastCheckText(row, now)}</p>
          </div>
          {row.openIncident && (
            <Link
              href={withWindow(`/incidents/${encodeURIComponent(row.openIncident.id)}`, window)}
              className="inline-flex shrink-0 items-center gap-1.5 rounded-md px-2 py-1 text-xs text-unhealthy-fg ring-1 ring-inset ring-unhealthy/30 hover:bg-unhealthy/10"
              title={`Opened ${formatUtcCompact(row.openIncident.openedAt)}`}
            >
              <Siren aria-hidden className="size-3.5" />
              <span className="tabular">Open {formatDuration((now - Date.parse(row.openIncident.openedAt)) / 1000)}</span>
            </Link>
          )}
          {!row.openIncidentKnown && !row.openIncident && (
            <span className="shrink-0 text-xs text-unknown-fg">Incident status unknown</span>
          )}
        </li>
      ))}
    </ul>
  );
}
