"use client";
import { ArrowLeft, Info } from "lucide-react";
import { useState } from "react";
import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { asApiError } from "@/api/errors";
import { pathParam } from "@/lib/pathParam";
import { isPrivateMonitor, monitorDestination, type Monitor, type MonitorSummary, type TimeWindow } from "@/api/schemas";
import { checksForLocation, currentLocationIds, incidentLocationId } from "@/components/charts/adapters";
import { CheckTimeline } from "@/components/charts/CheckTimeline";
import { IncidentTimeline } from "@/components/charts/IncidentTimeline";
import { PercentileStrip } from "@/components/charts/PercentileStrip";
import { UptimeCoverage } from "@/components/charts/UptimeCoverage";
import { Panel } from "@/components/layout/Panel";
import { Freshness } from "@/components/states/Freshness";
import { useNotice } from "@/components/states/Notice";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { StatusBadge } from "@/components/status/StatusBadge";
import { failureLabel, formatInterval, formatMs, formatUtc, truncationLabel } from "@/lib/format";
import { STATUS_META } from "@/lib/status";
import { WINDOW_LABELS, useTimeWindow, withWindow } from "@/lib/timeWindow";
import { MonitorActions } from "@/features/monitors/MonitorActions";
import { MonitorFormDialog } from "@/features/monitors/MonitorFormDialog";
import { MonitorLatencySeries } from "@/features/shared/SeriesPanel";
import { useLatencySeriesQuery, useMonitorIncidentsQuery, useMonitorQuery, useSummaryQuery } from "@/features/shared/queries";
import { ChecksTable } from "./ChecksTable";

const DETAIL_SERIES_PAGES = 20;
const TIMELINE_CHECKS = 90;

function resolutionNote(s: MonitorSummary): string | null {
  if (s.status === "paused") return "Paused: no checks are scheduled. Paused time is not counted.";
  if (s.statusResolution === "incomplete")
    return "Status unknown: the newest eligible check was not found within the read budget (recent checks may all be canceled).";
  if (s.statusResolution === "no_eligible_checks") return "Pending: no eligible check exists in retained history yet.";
  return null;
}

function LatestCheckPanel({ summary }: { summary: MonitorSummary }) {
  const c = summary.latestCheck;
  if (!c) {
    return <p className="text-sm text-muted-foreground">No eligible check found.</p>;
  }
  return (
    <dl className="grid grid-cols-2 gap-x-4 gap-y-3 text-sm">
      <div>
        <dt className="text-xs text-muted-foreground">Outcome</dt>
        <dd
          className={
            c.outcome === "healthy"
              ? "text-healthy-fg"
              : c.outcome === "unknown"
                ? "text-unknown-fg"
                : "text-unhealthy-fg"
          }
        >
          {c.outcome === "healthy" ? "Healthy" : c.outcome === "unknown" ? "Unknown" : "Failed"}
        </dd>
      </div>
      <div>
        <dt className="text-xs text-muted-foreground">HTTP status</dt>
        <dd className="font-mono tabular">{c.statusCode ?? "—"}</dd>
      </div>
      <div>
        <dt className="text-xs text-muted-foreground">Duration</dt>
        <dd className="font-mono tabular">{formatMs(c.durationMs)}</dd>
      </div>
      <div>
        <dt className="text-xs text-muted-foreground">Reason</dt>
        <dd>{c.failureReason ? failureLabel(c.failureReason) : "—"}</dd>
      </div>
      <div className="col-span-2">
        <dt className="text-xs text-muted-foreground">Checked at</dt>
        <dd className="font-mono text-xs tabular">{formatUtc(c.checkedAt)}</dd>
      </div>
    </dl>
  );
}

function RecentTimeline({ monitor, window }: { monitor: Monitor; window: TimeWindow }) {
  const locationIds = currentLocationIds(monitor);
  return (
    <div className="space-y-3">
      {locationIds.map((locationId) => (
        <LocationTimeline key={locationId} monitor={monitor} window={window} locationId={locationId} showLabel={locationIds.length > 1} />
      ))}
    </div>
  );
}

function LocationTimeline({
  monitor,
  window,
  locationId,
  showLabel,
}: {
  monitor: Monitor;
  window: TimeWindow;
  locationId: string;
  showLabel: boolean;
}) {
  const series = useLatencySeriesQuery(monitor.id, window, DETAIL_SERIES_PAGES, undefined, locationId);
  if (series.isPending) return <PanelSkeleton rows={2} label={`Loading checks for ${locationId}`} />;
  if (series.isError) return <ErrorState compact error={series.error} onRetry={() => void series.refetch()} />;
  const newest = checksForLocation(series.data.checks, locationId).slice(0, TIMELINE_CHECKS);
  return (
    <div className="space-y-1">
      {showLabel && <p className="font-mono text-xs text-muted-foreground">{locationId}</p>}
      <CheckTimeline checks={newest} label={`Newest ${newest.length} ${locationId} check outcomes in the window`} />
    </div>
  );
}

function WindowIncidents({ monitor, window }: { monitor: Monitor; window: TimeWindow }) {
  const query = useMonitorIncidentsQuery(monitor.id, window);
  if (query.isPending) return <PanelSkeleton rows={2} label="Loading incidents" />;
  if (query.isError) return <ErrorState compact error={query.error} onRetry={() => void query.refetch()} />;
  const { window: range, items, complete } = query.data;
  return (
    <div className="space-y-2">
      <IncidentTimeline
        incidents={items}
        from={Date.parse(range.from)}
        to={Date.parse(range.to)}
        now={Date.parse(range.to)}
        incidentHref={(id) => withWindow(`/incidents/${encodeURIComponent(id)}`, window)}
      />
      {items.length > 0 && (
        <ul className="space-y-1 text-xs text-muted-foreground">
          {items.map((inc) => (
            <li key={inc.id} className="font-mono">
              {`${inc.id} · ${incidentLocationId(inc)}`}
            </li>
          ))}
        </ul>
      )}
      {!complete && (
        <p className="text-xs text-muted-foreground" data-testid="monitor-incident-truncation">
          Showing the newest {items.length} overlapping incidents; older ones in this window were truncated at the page limit.
        </p>
      )}
    </div>
  );
}

export default function MonitorDetailPage() {
  const monitorId = pathParam(useParams().monitorId);
  const [window] = useTimeWindow();
  const router = useRouter();
  const { notify } = useNotice();
  const monitorQuery = useMonitorQuery(monitorId);
  const summaryQuery = useSummaryQuery(monitorId, window);
  const [editing, setEditing] = useState<Monitor | null>(null);

  const back = (
    <Link href={withWindow("/monitors", window)} className="inline-flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground">
      <ArrowLeft aria-hidden className="size-4" /> Monitors
    </Link>
  );

  if (monitorQuery.isPending) return <div className="space-y-4">{back}<PanelSkeleton rows={8} label="Loading monitor" /></div>;
  if (monitorQuery.isError) {
    const notFound = asApiError(monitorQuery.error).kind === "not_found";
    return (
      <div className="space-y-4">
        {back}
        {notFound ? (
          <EmptyState title="Monitor not found">It does not exist, was deleted, or belongs to another owner.</EmptyState>
        ) : (
          <ErrorState error={monitorQuery.error} onRetry={() => void monitorQuery.refetch()} />
        )}
      </div>
    );
  }

  const monitor = monitorQuery.data;
  const summary = summaryQuery.data;
  const remainingLocation = summary?.locations?.length === 1 ? summary.locations[0] : undefined;
  const status = remainingLocation?.status ?? summary?.status ?? (monitor.enabled ? null : "paused");
  const note = summary
    ? resolutionNote(
        remainingLocation
          ? { ...summary, status: remainingLocation.status, statusResolution: remainingLocation.statusResolution }
          : summary,
      )
    : null;

  return (
    <div className="space-y-5">
      <div className="space-y-3">
        {back}
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 space-y-1.5">
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="truncate text-xl font-semibold tracking-tight">{monitor.name}</h1>
              {status && <StatusBadge status={status} />}
            </div>
            <p className="font-mono text-xs break-all text-muted-foreground">{monitorDestination(monitor)}</p>
            <p className="text-xs text-muted-foreground">
              {isPrivateMonitor(monitor) ? "Private agent" : "Public HTTP"} · every {formatInterval(monitor.intervalSeconds)} ·
              timeout {monitor.timeoutSeconds}s · version {monitor.version}
              {monitor.nextCheckAt && ` · next check ${formatUtc(monitor.nextCheckAt)}`}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {summary && (
              <Freshness
                updatedAt={summaryQuery.dataUpdatedAt}
                isFetching={summaryQuery.isFetching}
                refreshFailed={summaryQuery.isRefetchError}
              />
            )}
            <MonitorActions
              monitor={monitor}
              layout="buttons"
              onEdit={setEditing}
              onDeleted={() => router.replace(withWindow("/monitors", window))}
            />
          </div>
        </div>
        {note && (
          <p className="flex items-start gap-2 rounded-md border bg-muted/40 px-3 py-2 text-sm text-muted-foreground">
            <Info aria-hidden className={`mt-0.5 size-4 shrink-0 ${summary ? STATUS_META[summary.status].text : ""}`} />
            {note}
          </p>
        )}
      </div>

      {summaryQuery.isError && !summary ? (
        <ErrorState error={summaryQuery.error} onRetry={() => void summaryQuery.refetch()} />
      ) : summary && (summary.locations?.length ?? 0) > 1 ? (
        <div className="space-y-3">
          <p className="text-sm text-muted-foreground">
            Each location is reported independently. Heimdall does not average uptime or percentiles across locations.
          </p>
          <div className="grid gap-4 xl:grid-cols-2">
            {(summary.locations ?? []).map((loc) => (
              <Panel key={loc.locationId} title={loc.locationId} description="Independent location result">
                <div className="mb-3 flex items-center gap-2">
                  <StatusBadge status={loc.status} />
                  <span className="text-xs text-muted-foreground">{loc.statusResolution}</span>
                </div>
                <UptimeCoverage
                  uptimeRatio={loc.uptimeRatio}
                  samples={loc.samples}
                  coverage={loc.coverage}
                  windowFrom={summary.window.from}
                />
                <div className="mt-3">
                  <PercentileStrip latency={loc.latencyMs} healthySamples={loc.samples.healthy} />
                </div>
              </Panel>
            ))}
          </div>
        </div>
      ) : (
        <div className="grid gap-4 lg:grid-cols-3">
          <Panel title="Availability" description={`${WINDOW_LABELS[window]} (UTC), server-computed`}>
            {summary ? (
              <UptimeCoverage
                uptimeRatio={remainingLocation?.uptimeRatio ?? summary.uptimeRatio}
                samples={remainingLocation?.samples ?? summary.samples}
                coverage={remainingLocation?.coverage ?? summary.coverage}
                windowFrom={summary.window.from}
              />
            ) : (
              <PanelSkeleton rows={4} label="Loading availability" />
            )}
          </Panel>
          <Panel title="Latency percentiles" description="Healthy checks in the covered range">
            {summary ? (
              <PercentileStrip
                latency={remainingLocation?.latencyMs ?? summary.latencyMs}
                healthySamples={(remainingLocation?.samples ?? summary.samples).healthy}
              />
            ) : (
              <PanelSkeleton rows={3} label="Loading percentiles" />
            )}
          </Panel>
          <Panel title="Latest eligible check">
            {summary ? (
              <LatestCheckPanel
                summary={
                  remainingLocation
                    ? { ...summary, latestCheck: remainingLocation.latestCheck, status: remainingLocation.status }
                    : summary
                }
              />
            ) : (
              <PanelSkeleton rows={3} label="Loading latest check" />
            )}
          </Panel>
        </div>
      )}

      {summary?.truncated && (
        <p className="text-xs text-unknown-fg">
          Statistics are partial ({truncationLabel(summary.coverage.truncatedReason)}): they cover {formatUtc(summary.coverage.from)} →{" "}
          {formatUtc(summary.coverage.to)}, not the whole window.
        </p>
      )}

      <Panel title="Latency" description={`Milliseconds over ${WINDOW_LABELS[window].toLowerCase()}, UTC. Select an incident band or button to open it.`}>
        <MonitorLatencySeries
          monitor={monitor}
          window={window}
          maxPages={DETAIL_SERIES_PAGES}
          height={280}
          rangeUtc={
            summary
              ? { fromMs: Date.parse(summary.window.from), toMs: Date.parse(summary.window.to) }
              : undefined
          }
        />
      </Panel>

      <div className="grid gap-4 xl:grid-cols-2">
        <Panel title="Check outcomes" description="Chronological, oldest left. Focus and use arrow keys to inspect.">
          <RecentTimeline monitor={monitor} window={window} />
        </Panel>
        <Panel title="Incidents in window" description="Open and resolved incidents overlapping the window.">
          <WindowIncidents monitor={monitor} window={window} />
        </Panel>
      </div>

      <Panel title="Check history" description="Newest first, including labeled rows from removed locations. Paging keeps the range fixed; changing the window starts over." bodyClassName="p-0">
        <ChecksTable
          key={`${monitor.id}-${window}-${summary?.window.from ?? ""}`}
          monitorId={monitor.id}
          window={window}
          fixedRange={summary ? { from: summary.window.from, to: summary.window.to } : undefined}
        />
      </Panel>

      {editing && (
        <MonitorFormDialog
          key={`edit-${editing.id}-${editing.version}`}
          open
          mode={{ kind: "edit", monitor: editing }}
          onOpenChange={(o) => !o && setEditing(null)}
          onSaved={(m) => {
            setEditing(null);
            notify(`Saved ${m.name}.`);
          }}
        />
      )}
    </div>
  );
}
