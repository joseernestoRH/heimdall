"use client";
import { useMemo } from "react";
import { useRouter } from "next/navigation";
import type { Monitor, TimeWindow } from "@/api/schemas";
import { buildLatencySeries, checksForLocation, currentLocationIds, incidentIntervals, incidentsForLocation } from "@/components/charts/adapters";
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

/** Latency series for each currently configured location with incident markers. */
export function MonitorLatencySeries({ monitor, window, maxPages, height, rangeUtc }: SeriesPanelProps) {
  const locationIds = currentLocationIds(monitor);
  return (
    <div className="space-y-4">
      {locationIds.map((locationId) => (
        <LocationLatencySeries
          key={locationId}
          monitor={monitor}
          locationId={locationId}
          window={window}
          maxPages={maxPages}
          height={height}
          rangeUtc={rangeUtc}
          showLocationLabel={locationIds.length > 1}
        />
      ))}
    </div>
  );
}

function LocationLatencySeries({
  monitor,
  locationId,
  window,
  maxPages,
  height,
  rangeUtc,
  showLocationLabel,
}: SeriesPanelProps & { locationId: string; showLocationLabel: boolean }) {
  const router = useRouter();
  const seriesQuery = useLatencySeriesQuery(monitor.id, window, maxPages, rangeUtc, locationId);
  const incidentsQuery = useMonitorIncidentsQuery(monitor.id, window);

  const series = useMemo(
    () =>
      seriesQuery.data
        ? buildLatencySeries(checksForLocation(seriesQuery.data.checks, locationId), { intervalSeconds: monitor.intervalSeconds })
        : null,
    [seriesQuery.data, monitor.intervalSeconds, locationId],
  );

  if (seriesQuery.isPending) return <ChartSkeleton height={height ?? 260} label={`Loading latency for ${locationId}`} />;
  if (seriesQuery.isError || !seriesQuery.data || !series) {
    return <ErrorState error={seriesQuery.error} onRetry={() => void seriesQuery.refetch()} />;
  }

  const loaded = seriesQuery.data;
  const incidentList = incidentsQuery.data;
  const intervals = incidentList
    ? incidentIntervals(incidentsForLocation(incidentList.items, locationId), loaded.from, loaded.to, loaded.to)
    : [];
  const sourceNote = loaded.complete
    ? `All ${formatCount(loaded.checks.length)} retained checks in the window for ${locationId}.`
    : `Newest ${formatCount(loaded.checks.length)} checks (${loaded.pages} pages of ${CHECK_PAGE_SIZE}) for ${locationId}, reaching back to ${formatUtcCompact(
        new Date(loaded.loadedFrom).toISOString(),
      )}. Uptime and percentiles above are computed by the server over its own covered range.`;
  const incidentNote =
    incidentList && !incidentList.complete
      ? `Incident markers show the newest ${formatCount(incidentList.items.length)} overlapping incidents; older ones in this window were truncated.`
      : null;

  return (
    <div className="space-y-2">
      {showLocationLabel && <p className="font-mono text-xs text-muted-foreground">{locationId}</p>}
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
