"use client";
import { useMemo } from "react";
import { useRouter } from "next/navigation";
import type { Monitor, TimeWindow } from "@/api/schemas";
import { buildLatencySeries, incidentIntervals } from "@/components/charts/adapters";
import { LatencyChart } from "@/components/charts/LatencyChart";
import { ChartSkeleton, ErrorState } from "@/components/states/States";
import { formatCount, formatUtcCompact } from "@/lib/format";
import { withWindow } from "@/lib/timeWindow";
import { CHECK_PAGE_SIZE, useLatencySeriesQuery, useMonitorIncidentsQuery } from "./queries";

interface SeriesPanelProps {
  monitor: Monitor;
  window: TimeWindow;
  maxPages: number;
  height?: number;
  /** Shared UTC range (ms) so charts align with overview/summary windows. */
  rangeUtc?: { fromMs: number; toMs: number };
}

/** Latency series for one monitor with incident markers from the API. */
export function MonitorLatencySeries({ monitor, window, maxPages, height, rangeUtc }: SeriesPanelProps) {
  const router = useRouter();
  const seriesQuery = useLatencySeriesQuery(monitor.id, window, maxPages, rangeUtc);
  const incidentsQuery = useMonitorIncidentsQuery(monitor.id, window);

  const series = useMemo(
    () => (seriesQuery.data ? buildLatencySeries(seriesQuery.data.checks, { intervalSeconds: monitor.intervalSeconds }) : null),
    [seriesQuery.data, monitor.intervalSeconds],
  );

  if (seriesQuery.isPending) return <ChartSkeleton height={height ?? 260} label="Loading latency" />;
  if (seriesQuery.isError || !seriesQuery.data || !series) {
    return <ErrorState error={seriesQuery.error} onRetry={() => void seriesQuery.refetch()} />;
  }

  const loaded = seriesQuery.data;
  const incidentList = incidentsQuery.data;
  const intervals = incidentList
    ? incidentIntervals(incidentList.items, loaded.from, loaded.to, loaded.to)
    : [];
  const sourceNote = loaded.complete
    ? `All ${formatCount(loaded.checks.length)} retained checks in the window.`
    : `Newest ${formatCount(loaded.checks.length)} checks (${loaded.pages} pages of ${CHECK_PAGE_SIZE}), reaching back to ${formatUtcCompact(
        new Date(loaded.loadedFrom).toISOString(),
      )}. Uptime and percentiles above are computed by the server over its own covered range.`;
  const incidentNote =
    incidentList && !incidentList.complete
      ? `Incident markers show the newest ${formatCount(incidentList.items.length)} overlapping incidents; older ones in this window were truncated.`
      : null;

  return (
    <div className="space-y-2">
      <LatencyChart
        series={series}
        from={loaded.from}
        to={loaded.to}
        incidents={intervals}
        height={height}
        notLoadedBefore={loaded.complete ? undefined : loaded.loadedFrom}
        onIncidentSelect={(id) => router.push(withWindow(`/incidents/${encodeURIComponent(id)}`, window))}
        sourceNote={sourceNote}
      />
      {incidentNote && (
        <p className="text-xs text-muted-foreground" data-testid="incident-truncation">
          {incidentNote}
        </p>
      )}
      {incidentsQuery.isError && (
        <ErrorState compact error={incidentsQuery.error} onRetry={() => void incidentsQuery.refetch()} />
      )}
    </div>
  );
}
