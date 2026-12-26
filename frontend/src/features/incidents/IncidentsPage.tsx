"use client";
import { useQuery } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, Siren } from "lucide-react";
import { useState } from "react";
import Link from "next/link";
import { useUrlSearchParams } from "@/lib/searchParams";
import { queryKeys } from "@/api/queryKeys";
import { incidentStatusFilterSchema, type IncidentStatusFilter, type TimeWindow } from "@/api/schemas";
import { IncidentTimeline } from "@/components/charts/IncidentTimeline";
import { PageHeader, Panel } from "@/components/layout/Panel";
import { Freshness } from "@/components/states/Freshness";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useIdentity } from "@/identity/identity";
import { formatDuration, formatUtc } from "@/lib/format";
import { pollingOptions } from "@/lib/query";
import { useNow } from "@/lib/useNow";
import { WINDOW_LABELS, WINDOW_MS, useTimeWindow, withWindow } from "@/lib/timeWindow";
import { cn } from "@/lib/utils";
import { IncidentStateBadge } from "./IncidentStateBadge";

export const INCIDENTS_PAGE_SIZE = 50;

const FILTER_LABELS: Record<IncidentStatusFilter, string> = { all: "All", open: "Open", resolved: "Resolved" };

function parseFilter(raw: string | null): IncidentStatusFilter {
  const parsed = incidentStatusFilterSchema.safeParse(raw);
  return parsed.success ? parsed.data : "all";
}

/** One filter's cursor-paged list; the parent remounts it when the filter changes. */
function IncidentList({ status, window }: { status: IncidentStatusFilter; window: TimeWindow }) {
  const { ownerId, api, switching } = useIdentity();
  const [cursors, setCursors] = useState<string[]>([""]);
  const cursor = cursors.at(-1) ?? "";
  const now = useNow(30_000);
  const query = useQuery({
    queryKey: queryKeys.incidents(ownerId, status, cursor),
    queryFn: ({ signal }) => api.listIncidents({ status, limit: INCIDENTS_PAGE_SIZE, cursor: cursor || undefined }, signal),
    enabled: !switching,
    ...(cursor === "" ? pollingOptions : { staleTime: Infinity }),
  });
  const incidentHref = (id: string) => withWindow(`/incidents/${encodeURIComponent(id)}`, window);
  const monitorHref = (id: string) => withWindow(`/monitors/${encodeURIComponent(id)}`, window);

  if (query.isPending) return <PanelSkeleton rows={6} className="p-4" label="Loading incidents" />;
  if (query.isError) {
    return (
      <div className="p-4">
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      </div>
    );
  }
  const { items, nextCursor } = query.data;
  const to = query.dataUpdatedAt || now;
  const from = to - WINDOW_MS[window];

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2 text-xs text-muted-foreground">
        <span>
          Page {cursors.length} · {items.length} incident{items.length === 1 ? "" : "s"}, newest opened first
        </span>
        <Freshness updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} refreshFailed={query.isRefetchError} />
      </div>

      {items.length === 0 ? (
        <EmptyState icon={<Siren aria-hidden className="size-5" />} title={cursors.length > 1 ? "No more incidents" : status === "open" ? "No open incidents" : "No incidents"}>
          {status === "open"
            ? "Every monitor with retained incident history is currently resolved."
            : "Incidents appear here when a monitor's failures cross its threshold."}
        </EmptyState>
      ) : (
        <>
          <section aria-labelledby="incident-timeline-title" className="border-b px-4 py-4">
            <h3 id="incident-timeline-title" className="mb-1 text-sm font-medium">
              Timeline, {WINDOW_LABELS[window].toLowerCase()}
            </h3>
            <p className="mb-3 text-xs text-muted-foreground">
              Scope: the {items.length} incident{items.length === 1 ? "" : "s"} on this page that overlap the window. Older pages are not
              drawn.
            </p>
            <IncidentTimeline incidents={items} from={from} to={to} now={to} incidentHref={incidentHref} monitorHref={monitorHref} />
          </section>

          <div className="hidden md:block">
            <table className="w-full text-sm">
              <caption className="sr-only">Incidents, newest opened first, times in UTC</caption>
              <thead>
                <tr className="border-b text-left text-xs text-muted-foreground">
                  <th scope="col" className="py-2 pr-3 pl-4 font-medium">State</th>
                  <th scope="col" className="px-3 py-2 font-medium">Monitor</th>
                  <th scope="col" className="px-3 py-2 font-medium">Location</th>
                  <th scope="col" className="px-3 py-2 font-medium">Opened (UTC)</th>
                  <th scope="col" className="px-3 py-2 font-medium">Resolved (UTC)</th>
                  <th scope="col" className="px-3 py-2 text-right font-medium">Duration</th>
                  <th scope="col" className="py-2 pr-4 pl-3"><span className="sr-only">Details</span></th>
                </tr>
              </thead>
              <tbody>
                {items.map((inc) => (
                  <tr key={inc.id} className={cn("border-b last:border-0", inc.state === "open" && "bg-unhealthy/[0.04]")}>
                    <td className="py-2.5 pr-3 pl-4"><IncidentStateBadge state={inc.state} /></td>
                    <td className="px-3 py-2.5">
                      {inc.monitorName ? (
                        <Link href={monitorHref(inc.monitorId)} className="font-medium hover:underline">{inc.monitorName}</Link>
                      ) : (
                        <span className="text-muted-foreground italic">Deleted monitor</span>
                      )}
                    </td>
                    <td className="px-3 py-2.5 font-mono text-xs">{inc.locationId || "public"}</td>
                    <td className="px-3 py-2.5 font-mono text-xs whitespace-nowrap tabular">{formatUtc(inc.openedAt)}</td>
                    <td className="px-3 py-2.5 font-mono text-xs whitespace-nowrap tabular">
                      {inc.resolvedAt ? formatUtc(inc.resolvedAt) : <span className="text-unhealthy-fg">Still open</span>}
                    </td>
                    <td className="px-3 py-2.5 text-right font-mono whitespace-nowrap tabular">
                      {inc.durationSeconds !== null
                        ? formatDuration(inc.durationSeconds)
                        : `${formatDuration((now - Date.parse(inc.openedAt)) / 1000)} so far`}
                    </td>
                    <td className="py-2.5 pr-4 pl-3 text-right">
                      <Link href={incidentHref(inc.id)} className="text-sm text-primary hover:underline" aria-label={`Details for incident opened ${formatUtc(inc.openedAt)}${inc.monitorName ? ` on ${inc.monitorName}` : ""}`}>
                        Details
                      </Link>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <ul className="divide-y md:hidden" aria-label="Incidents">
            {items.map((inc) => (
              <li key={inc.id}>
                <Link href={incidentHref(inc.id)} className="block space-y-1 px-4 py-3 hover:bg-muted/50">
                  <div className="flex items-center justify-between gap-2">
                    <span className={cn("truncate font-medium", !inc.monitorName && "italic text-muted-foreground")}>
                      {inc.monitorName ?? "Deleted monitor"}
                    </span>
                    <IncidentStateBadge state={inc.state} />
                  </div>
                  <div className="font-mono text-xs text-muted-foreground tabular">
                    {inc.locationId || "public"} · {formatUtc(inc.openedAt)} ·{" "}
                    {inc.durationSeconds !== null
                      ? formatDuration(inc.durationSeconds)
                      : `${formatDuration((now - Date.parse(inc.openedAt)) / 1000)} so far`}
                  </div>
                </Link>
              </li>
            ))}
          </ul>
        </>
      )}

      <div className="flex items-center justify-end gap-2 border-t px-4 py-2">
        <Button size="sm" variant="outline" disabled={cursors.length === 1} onClick={() => setCursors((c) => c.slice(0, -1))}>
          <ChevronLeft aria-hidden /> Newer
        </Button>
        <Button size="sm" variant="outline" disabled={!nextCursor} onClick={() => setCursors((c) => [...c, nextCursor])}>
          Older <ChevronRight aria-hidden />
        </Button>
      </div>
    </>
  );
}

export default function IncidentsPage() {
  const [window] = useTimeWindow();
  const [params, setParams] = useUrlSearchParams();
  const status = parseFilter(params.get("status"));

  function setStatus(next: string) {
    setParams(
      (prev) => {
        const p = new URLSearchParams(prev);
        if (next === "" || next === "all") p.delete("status");
        else p.set("status", next);
        return p;
      },
      { replace: true },
    );
  }

  return (
    <div className="space-y-5">
      <PageHeader title="Incidents" description="Opened when consecutive failures cross a monitor's threshold; resolved by a healthy check." />
      <Panel bodyClassName="p-0">
        <div className="border-b p-3">
          <ToggleGroup type="single" variant="outline" size="sm" value={status} onValueChange={setStatus} aria-label="Filter incidents by state">
            {incidentStatusFilterSchema.options.map((s) => (
              <ToggleGroupItem key={s} value={s} className="px-3 text-xs">
                {FILTER_LABELS[s]}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        </div>
        <IncidentList key={status} status={status} window={window} />
      </Panel>
    </div>
  );
}
