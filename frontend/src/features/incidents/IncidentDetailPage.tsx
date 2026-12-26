"use client";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { asApiError } from "@/api/errors";
import { pathParam } from "@/lib/pathParam";
import { queryKeys } from "@/api/queryKeys";
import type { Delivery } from "@/api/schemas";
import { Panel } from "@/components/layout/Panel";
import { Freshness } from "@/components/states/Freshness";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { useIdentity } from "@/identity/identity";
import { formatDuration, formatUtc } from "@/lib/format";
import { pollingOptions } from "@/lib/query";
import { useNow } from "@/lib/useNow";
import { useTimeWindow, withWindow } from "@/lib/timeWindow";
import { cn } from "@/lib/utils";
import { IncidentStateBadge } from "./IncidentStateBadge";

const DELIVERY_STATE: Record<Delivery["state"], { label: string; className: string }> = {
  pending: { label: "Pending retry", className: "text-unknown-fg" },
  delivered: { label: "Delivered", className: "text-healthy-fg" },
  dead_lettered: { label: "Gave up (dead-lettered)", className: "text-unhealthy-fg" },
};

function DeliveryRow({ d }: { d: Delivery }) {
  const meta = DELIVERY_STATE[d.state];
  return (
    <li className="grid gap-2 py-3 text-sm sm:grid-cols-[8rem_1fr_auto] sm:items-baseline">
      <span className="font-medium">{d.type === "opened" ? "Opened alert" : "Resolved alert"}</span>
      <div className="space-y-0.5">
        <span className={meta.className}>{meta.label}</span>
        <span className="text-muted-foreground">
          {" "}· {d.attempts} attempt{d.attempts === 1 ? "" : "s"}
        </span>
        {d.lastError && <div className="text-xs text-muted-foreground">Last error class: {d.lastError}</div>}
        {d.nextAttemptAt && d.state === "pending" && (
          <div className="font-mono text-xs text-muted-foreground tabular">Next attempt {formatUtc(d.nextAttemptAt)}</div>
        )}
      </div>
      <span className="font-mono text-xs text-muted-foreground tabular">Updated {formatUtc(d.updatedAt)}</span>
    </li>
  );
}

export default function IncidentDetailPage() {
  const incidentId = pathParam(useParams().incidentId);
  const [window] = useTimeWindow();
  const { ownerId, api, switching } = useIdentity();
  const now = useNow(30_000);
  const query = useQuery({
    queryKey: queryKeys.incident(ownerId, incidentId),
    queryFn: ({ signal }) => api.getIncident(incidentId, signal),
    enabled: !switching,
    ...pollingOptions,
  });

  const back = (
    <Link href={withWindow("/incidents", window)} className="inline-flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground">
      <ArrowLeft aria-hidden className="size-4" /> Incidents
    </Link>
  );

  if (query.isPending) return <div className="space-y-4">{back}<PanelSkeleton rows={6} label="Loading incident" /></div>;
  if (query.isError) {
    return (
      <div className="space-y-4">
        {back}
        {asApiError(query.error).kind === "not_found" ? (
          <EmptyState title="Incident not found">It does not exist, has aged out of retention, or belongs to another owner.</EmptyState>
        ) : (
          <ErrorState error={query.error} onRetry={() => void query.refetch()} />
        )}
      </div>
    );
  }

  const inc = query.data;
  const open = inc.state === "open";
  const duration = inc.durationSeconds ?? (now - Date.parse(inc.openedAt)) / 1000;

  return (
    <div className="space-y-5">
      <div className="space-y-3">
        {back}
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="space-y-1.5">
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="text-xl font-semibold tracking-tight">
                Incident on{" "}
                {inc.monitorName ?? <span className="text-muted-foreground italic">deleted monitor</span>}
              </h1>
              <IncidentStateBadge state={inc.state} />
            </div>
            <p className="font-mono text-xs break-all text-muted-foreground">{inc.id}</p>
            <p className="font-mono text-xs text-muted-foreground">{inc.locationId || "public"}</p>
          </div>
          <Freshness updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} refreshFailed={query.isRefetchError} />
        </div>
      </div>

      <div className="grid gap-4 lg:grid-cols-3">
        <Panel title="Timeline" className="lg:col-span-2">
          <ol className="relative space-y-5 border-l pl-5">
            <li>
              <span aria-hidden className="absolute -left-[5px] mt-1.5 size-2.5 rounded-full bg-unhealthy" />
              <div className="text-sm font-medium">Opened</div>
              <div className="font-mono text-xs text-muted-foreground tabular">{formatUtc(inc.openedAt)}</div>
            </li>
            <li>
              <span aria-hidden className={cn("absolute -left-[5px] mt-1.5 size-2.5 rounded-full", open ? "bg-unknown" : "bg-healthy")} />
              <div className="text-sm font-medium">{open ? "Still open" : "Resolved"}</div>
              <div className="font-mono text-xs text-muted-foreground tabular">
                {inc.resolvedAt ? formatUtc(inc.resolvedAt) : `Now, ${formatUtc(new Date(now))}`}
              </div>
            </li>
          </ol>
          <p className="mt-4 text-sm">
            Duration <span className="font-mono tabular">{formatDuration(duration)}</span>
            {open && <span className="text-muted-foreground"> so far</span>}
          </p>
        </Panel>

        <Panel title="Monitor">
          {inc.monitorName ? (
            <div className="space-y-2 text-sm">
              <Link href={withWindow(`/monitors/${encodeURIComponent(inc.monitorId)}`, window)} className="font-medium text-primary hover:underline">
                {inc.monitorName}
              </Link>
              <p className="text-xs text-muted-foreground">Open the monitor to see latency and checks around this incident.</p>
            </div>
          ) : (
            <p className="text-sm text-muted-foreground">The monitor was deleted. Incident history is kept until retention expires.</p>
          )}
        </Panel>
      </div>

      <Panel
        title="Notification deliveries"
        description="Outbox state for this incident's alerts. Destinations and payloads are never shown here."
      >
        {inc.deliveries.length === 0 ? (
          <p className="text-sm text-muted-foreground">No deliveries recorded (no webhook configured, or the outbox has not run yet).</p>
        ) : (
          <ul className="divide-y">{inc.deliveries.map((d) => <DeliveryRow key={d.type} d={d} />)}</ul>
        )}
      </Panel>
    </div>
  );
}
