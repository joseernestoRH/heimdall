"use client";
import { Siren } from "lucide-react";
import type { ReactNode } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { isPrivateMonitor, monitorDestination, type OverviewRow, type TimeWindow } from "@/api/schemas";
import { CheckStrip } from "@/components/charts/CheckTimeline";
import { Sparkline } from "@/components/charts/Sparkline";
import { CoverageBadge, LOW_SAMPLE_THRESHOLD } from "@/components/charts/UptimeCoverage";
import { StatusBadge } from "@/components/status/StatusBadge";
import { failureLabel, formatCount, formatInterval, formatMs, formatRatio, formatRelative, formatUtc } from "@/lib/format";
import { withWindow } from "@/lib/timeWindow";
import { useNow } from "@/lib/useNow";
import { cn } from "@/lib/utils";

interface HealthMatrixProps {
  rows: OverviewRow[];
  window: TimeWindow;
  recentLimit: number;
  caption: string;
  actions?: (row: OverviewRow) => ReactNode;
}

function LatestCheck({ row, now }: { row: OverviewRow; now: number }) {
  const c = row.latestCheck;
  if (!c) {
    const text =
      row.status === "paused"
        ? "Paused"
        : row.statusResolution === "incomplete"
          ? "Not found in budget"
          : "No checks yet";
    return <span className="text-muted-foreground">{text}</span>;
  }
  return (
    <span title={formatUtc(c.checkedAt)} className="tabular">
      {formatRelative(c.checkedAt, now)}
    </span>
  );
}

function LatestLatency({ row }: { row: OverviewRow }) {
  const c = row.latestCheck;
  if (!c) return <span className="text-muted-foreground">—</span>;
  if (c.outcome === "unknown") {
    return <span className="text-unknown-fg" title={failureLabel(c.failureReason)}>{failureLabel(c.failureReason)}</span>;
  }
  if (c.outcome === "unhealthy") {
    return (
      <span className="text-unhealthy-fg" title={failureLabel(c.failureReason)}>
        {c.statusCode ? `HTTP ${c.statusCode}` : failureLabel(c.failureReason)}
      </span>
    );
  }
  return <span className="font-mono tabular">{formatMs(c.durationMs)}</span>;
}

function Uptime({ row }: { row: OverviewRow }) {
  if (row.uptimeRatio === null || row.samples.eligible === 0) {
    return <span className="text-muted-foreground">Not measured</span>;
  }
  return (
    <span className="inline-flex items-baseline gap-1.5">
      <span className="font-mono tabular">{formatRatio(row.uptimeRatio)}</span>
      <span
        className={cn("text-[11px] tabular", row.samples.eligible < LOW_SAMPLE_THRESHOLD ? "text-unknown-fg" : "text-muted-foreground")}
        title={`${formatCount(row.samples.eligible)} eligible checks`}
      >
        n={formatCount(row.samples.eligible)}
      </span>
    </span>
  );
}

function IncidentLink({ row, window }: { row: OverviewRow; window: TimeWindow }) {
  if (row.openIncident) {
    return (
      <Link
        href={withWindow(`/incidents/${encodeURIComponent(row.openIncident.id)}`, window)}
        onClick={(e) => e.stopPropagation()}
        className="inline-flex items-center gap-1 rounded-full bg-unhealthy/12 px-2 py-0.5 text-xs font-medium text-unhealthy-fg ring-1 ring-inset ring-unhealthy/30 hover:bg-unhealthy/20"
        aria-label={`Open incident on ${row.monitor.name} since ${formatUtc(row.openIncident.openedAt)}`}
      >
        <Siren aria-hidden className="size-3" /> Incident
      </Link>
    );
  }
  if (!row.openIncidentKnown) {
    return <span className="text-xs text-unknown-fg">Incident status unknown</span>;
  }
  return null;
}

export function HealthMatrix({ rows, window, recentLimit, caption, actions }: HealthMatrixProps) {
  const router = useRouter();
  const now = useNow(5000);
  const detail = (row: OverviewRow) => withWindow(`/monitors/${encodeURIComponent(row.monitor.id)}`, window);

  return (
    <>
      <div className="hidden overflow-x-auto md:block">
        <table className="w-full min-w-[720px] text-sm">
          <caption className="sr-only">{caption}</caption>
          <thead>
            <tr className="border-b text-left text-xs text-muted-foreground">
              <th scope="col" className="py-2 pr-3 pl-4 font-medium">Status</th>
              <th scope="col" className="px-3 py-2 font-medium">Monitor</th>
              <th scope="col" className="px-3 py-2 font-medium">Recent checks</th>
              <th scope="col" className="px-3 py-2 font-medium">Latest</th>
              <th scope="col" className="hidden px-3 py-2 font-medium xl:table-cell">Latency trend</th>
              <th scope="col" className="px-3 py-2 font-medium">P95</th>
              <th scope="col" className="px-3 py-2 font-medium">Observed uptime</th>
              <th scope="col" className="px-3 py-2 font-medium">Last checked</th>
              {actions && <th scope="col" className="py-2 pr-4 pl-3 text-right font-medium"><span className="sr-only">Actions</span></th>}
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr
                key={row.monitor.id}
                onClick={() => router.push(detail(row))}
                className={cn(
                  "cursor-pointer border-b transition-colors last:border-0 hover:bg-accent/50",
                  row.openIncident && "bg-unhealthy/[0.04]",
                )}
              >
                <td className="py-2.5 pr-3 pl-4">
                  <StatusBadge status={row.status} size="sm" />
                </td>
                <td className="max-w-64 px-3 py-2.5">
                  <Link
                    href={detail(row)}
                    onClick={(e) => e.stopPropagation()}
                    className="block truncate font-medium hover:underline"
                  >
                    {row.monitor.name}
                  </Link>
                  <div className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground" title={monitorDestination(row.monitor)}>
                    {isPrivateMonitor(row.monitor) ? `alias ${row.monitor.alias}` : row.monitor.url}
                  </div>
                  <div className="mt-0.5 flex flex-wrap items-center gap-1.5">
                    <span className="text-xs text-muted-foreground">every {formatInterval(row.monitor.intervalSeconds)}</span>
                    <IncidentLink row={row} window={window} />
                    <CoverageBadge coverage={row.coverage} compact />
                  </div>
                </td>
                <td className="px-3 py-2.5">
                  <CheckStrip checks={row.recentChecks} limit={recentLimit} />
                </td>
                <td className="px-3 py-2.5 whitespace-nowrap">
                  <LatestLatency row={row} />
                </td>
                <td className="hidden px-3 py-1.5 xl:table-cell">
                  <Sparkline checks={row.recentChecks} />
                </td>
                <td className="px-3 py-2.5 font-mono whitespace-nowrap tabular">{formatMs(row.latencyMs?.p95)}</td>
                <td className="px-3 py-2.5 whitespace-nowrap">
                  <Uptime row={row} />
                </td>
                <td className="px-3 py-2.5 whitespace-nowrap">
                  <LatestCheck row={row} now={now} />
                </td>
                {actions && (
                  <td className="py-2.5 pr-4 pl-3 text-right" onClick={(e) => e.stopPropagation()}>
                    {actions(row)}
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <ul className="divide-y md:hidden" aria-label={caption}>
        {rows.map((row) => (
          <li key={row.monitor.id} className={cn("space-y-2 px-4 py-3", row.openIncident && "bg-unhealthy/[0.04]")}>
            <div className="flex items-start justify-between gap-2">
              <Link href={detail(row)} className="min-w-0 font-medium hover:underline">
                <span className="block truncate">{row.monitor.name}</span>
              </Link>
              <StatusBadge status={row.status} size="sm" />
            </div>
            <CheckStrip checks={row.recentChecks} limit={recentLimit} />
            <dl className="grid grid-cols-3 gap-2 text-xs">
              <div>
                <dt className="text-muted-foreground">Latest</dt>
                <dd><LatestLatency row={row} /></dd>
              </div>
              <div>
                <dt className="text-muted-foreground">Uptime</dt>
                <dd><Uptime row={row} /></dd>
              </div>
              <div>
                <dt className="text-muted-foreground">Checked</dt>
                <dd><LatestCheck row={row} now={now} /></dd>
              </div>
            </dl>
            <div className="flex flex-wrap items-center gap-1.5">
              <IncidentLink row={row} window={window} />
              <CoverageBadge coverage={row.coverage} compact />
              {actions && <div className="ml-auto">{actions(row)}</div>}
            </div>
          </li>
        ))}
      </ul>
    </>
  );
}
