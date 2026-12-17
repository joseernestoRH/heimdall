"use client";
import { ChevronLeft, ChevronRight, Info, Plus } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useUrlSearchParams } from "@/lib/searchParams";
import { HealthDistribution } from "@/components/charts/HealthDistribution";
import { PageHeader, Panel } from "@/components/layout/Panel";
import { Freshness } from "@/components/states/Freshness";
import { EmptyState, ErrorState } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useIdentity } from "@/identity/identity";
import { useCursorStack } from "@/lib/useCursorStack";
import { useTimeWindow, withWindow } from "@/lib/timeWindow";
import { HealthMatrix } from "@/features/shared/HealthMatrix";
import { useOwnerPermissions } from "@/features/shared/permissions";
import { useOverviewQuery } from "@/features/shared/queries";
import { needsAttention, scopeLabel, sortRows, windowLabel } from "@/features/shared/scope";
import { FleetUptime } from "./FleetUptime";
import { KpiStrip } from "./KpiStrip";
import { NeedsAttention } from "./NeedsAttention";
import { SelectedService } from "./SelectedService";

function OverviewSkeleton() {
  return (
    <div className="space-y-4" role="status" aria-live="polite">
      <span className="sr-only">Loading overview…</span>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4 xl:grid-cols-7">
        {Array.from({ length: 7 }, (_, i) => (
          <Skeleton key={i} className="h-[84px]" />
        ))}
      </div>
      <div className="grid gap-4 lg:grid-cols-3">
        <Skeleton className="h-64" />
        <Skeleton className="h-64" />
        <Skeleton className="h-64" />
      </div>
      <Skeleton className="h-80" />
    </div>
  );
}

export default function OverviewPage() {
  const [window] = useTimeWindow();
  const { ownerId } = useIdentity();
  const permissions = useOwnerPermissions();
  const [params, setParams] = useUrlSearchParams();
  const router = useRouter();
  const { cursors, cursor, goPrev, goNext, canGoNext } = useCursorStack(`${ownerId}:${window}`);
  const query = useOverviewQuery(window, cursor);
  const data = query.data;
  const canCreate = permissions.canCreatePublicMonitor || permissions.canCreatePrivateMonitor;

  const header = (
    <PageHeader
      title="Overview"
      description={
        data ? (
          <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <span>{windowLabel(data)}</span>
            <span aria-hidden className="hidden text-border sm:inline">|</span>
            <span>{scopeLabel(data)}</span>
          </span>
        ) : (
          "Fleet health for the selected window."
        )
      }
      actions={
        data && (
          <Freshness updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} refreshFailed={query.isRefetchError} />
        )
      }
    />
  );

  if (query.isPending) {
    return (
      <div className="space-y-5">
        {header}
        <OverviewSkeleton />
      </div>
    );
  }
  if (query.isError && !data) {
    return (
      <div className="space-y-5">
        {header}
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      </div>
    );
  }
  if (!data) return null;

  const rows = sortRows(data.monitors);
  const attention = rows.filter(needsAttention);
  const focusId = params.get("focus");
  const selectable = rows.filter((r) => r.status !== "paused" && r.status !== "pending");
  const selected = rows.find((r) => r.monitor.id === focusId) ?? selectable[0] ?? rows[0];

  return (
    <div className="space-y-5">
      {header}

      {query.isRefetchError && (
        <ErrorState compact error={query.error} onRetry={() => void query.refetch()} />
      )}

      {!data.scope.wholeFleet || cursors.length > 1 ? (
        <div className="flex flex-wrap items-center gap-3 rounded-md border border-unknown/40 bg-unknown/8 px-3 py-2 text-sm">
          <Info aria-hidden className="size-4 shrink-0 text-unknown-fg" />
          <span className="flex-1">
            Page {cursors.length}: counts, incidents and uptime describe only these {data.scope.monitors} monitors, not
            the whole fleet{data.scope.wholeFleet ? "" : data.scope.hasMore ? "" : " (this is the last page of a mid-list walk)"}.
          </span>
          <Button size="sm" variant="outline" disabled={cursors.length === 1} onClick={goPrev}>
            <ChevronLeft aria-hidden /> Previous
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={!data.scope.hasMore || !canGoNext(data.scope.nextCursor)}
            onClick={() => goNext(data.scope.nextCursor)}
          >
            Next <ChevronRight aria-hidden />
          </Button>
        </div>
      ) : null}

      {data.counts.total === 0 ? (
        <Panel>
          <EmptyState
            title="No monitors yet"
            action={
              canCreate ? (
                <Button asChild>
                  <Link href={withWindow("/monitors", window, { create: "1" })}>
                    <Plus aria-hidden /> Create a monitor
                  </Link>
                </Button>
              ) : undefined
            }
          >
            Add an HTTP endpoint or private-agent alias to start collecting checks. Health, latency and incidents appear here once checks run.
          </EmptyState>
        </Panel>
      ) : (
        <>
          <KpiStrip overview={data} window={window} />

          <div className="grid gap-4 lg:grid-cols-2 xl:grid-cols-3">
            <Panel title="Health distribution" description="Current status of each monitor. Select a state to filter.">
              <HealthDistribution
                counts={data.counts}
                scopeLabel={scopeLabel(data)}
                onSelect={(status) => router.push(withWindow("/monitors", window, { status }))}
              />
            </Panel>
            <Panel
              title="Needs attention"
              description="Open incidents first, then unhealthy and unknown monitors."
              actions={
                <Button asChild size="sm" variant="ghost">
                  <Link href={withWindow("/incidents", window, { status: "open" })}>All incidents</Link>
                </Button>
              }
            >
              <NeedsAttention rows={attention} window={window} />
            </Panel>
            <Panel title="Observed uptime" description="Measured availability across this scope." className="lg:col-span-2 xl:col-span-1">
              <FleetUptime overview={data} />
            </Panel>
          </div>

          {selected && (
            <SelectedService
              rows={rows}
              selected={selected}
              window={window}
              rangeUtc={{ from: data.window.from, to: data.window.to }}
              onSelect={(id) =>
                setParams(
                  (prev) => {
                    const next = new URLSearchParams(prev);
                    next.set("focus", id);
                    return next;
                  },
                  { replace: true },
                )
              }
            />
          )}

          <Panel
            title="Service health"
            description={`Last ${data.scope.recentLimit} checks per monitor in the window, newest on the right. Hover a cell for details.`}
            bodyClassName="p-0"
          >
            <HealthMatrix rows={rows} window={window} recentLimit={data.scope.recentLimit} caption={`Service health, ${scopeLabel(data)}`} />
          </Panel>
        </>
      )}

    </div>
  );
}
