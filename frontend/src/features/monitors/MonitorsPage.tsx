"use client";
import { ChevronLeft, ChevronRight, Plus, Search, X } from "lucide-react";
import { useState } from "react";
import { useRouter } from "next/navigation";
import { useUrlSearchParams } from "@/lib/searchParams";
import { monitorDestination, monitorStatusSchema, type Monitor, type MonitorStatus } from "@/api/schemas";
import { PageHeader, Panel } from "@/components/layout/Panel";
import { Freshness } from "@/components/states/Freshness";
import { useNotice } from "@/components/states/Notice";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useIdentity } from "@/identity/identity";
import { useCursorStack } from "@/lib/useCursorStack";
import { STATUS_META, STATUS_ORDER } from "@/lib/status";
import { useTimeWindow, withWindow } from "@/lib/timeWindow";
import { HealthMatrix } from "@/features/shared/HealthMatrix";
import { useOwnerPermissions } from "@/features/shared/permissions";
import { useOverviewQuery } from "@/features/shared/queries";
import { scopeLabel, sortRows, windowLabel } from "@/features/shared/scope";
import { MonitorActions } from "./MonitorActions";
import { MonitorFormDialog, type MonitorDialogMode } from "./MonitorFormDialog";

function parseStatus(v: string | null): MonitorStatus | "all" {
  const parsed = monitorStatusSchema.safeParse(v);
  return parsed.success ? parsed.data : "all";
}

export default function MonitorsPage() {
  const [window] = useTimeWindow();
  const { ownerId } = useIdentity();
  const permissions = useOwnerPermissions();
  const [params, setParams] = useUrlSearchParams();
  const router = useRouter();
  const { notify } = useNotice();
  const status = parseStatus(params.get("status"));
  const search = params.get("q") ?? "";
  const { cursors, cursor, goPrev, goNext, canGoNext } = useCursorStack(`${ownerId}:${window}`);
  const query = useOverviewQuery(window, cursor);
  const canCreate = permissions.canCreatePublicMonitor || permissions.canCreatePrivateMonitor;
  const [dialog, setDialog] = useState<MonitorDialogMode | null>(
    params.get("create") === "1" && canCreate ? { kind: "create" } : null,
  );

  function setParam(key: string, value: string | null) {
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        if (value === null || value === "") next.delete(key);
        else next.set(key, value);
        next.delete("create");
        return next;
      },
      { replace: true },
    );
  }

  function closeDialog() {
    setDialog(null);
    if (params.get("create")) setParam("create", null);
  }

  function onSaved(m: Monitor, created: boolean) {
    closeDialog();
    notify(created ? `Created ${m.name}. It stays pending until its first check completes.` : `Saved ${m.name}.`);
  }

  const data = query.data;
  const allRows = data ? sortRows(data.monitors) : [];
  const needle = search.trim().toLowerCase();
  const rows = allRows.filter(
    (r) =>
      (status === "all" || r.status === status) &&
      (needle === "" ||
        r.monitor.name.toLowerCase().includes(needle) ||
        monitorDestination(r.monitor).toLowerCase().includes(needle)),
  );
  const filtered = status !== "all" || needle !== "";

  return (
    <div className="space-y-5">
      <PageHeader
        title="Monitors"
        description={data ? `${windowLabel(data)} · uptime and latency use this window` : "HTTP endpoints checked by Heimdall."}
        actions={
          <>
            {data && <Freshness updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} refreshFailed={query.isRefetchError} />}
            {canCreate && (
              <Button onClick={() => setDialog({ kind: "create" })}>
                <Plus aria-hidden /> New monitor
              </Button>
            )}
          </>
        }
      />

      <Panel bodyClassName="p-0">
        <div className="flex flex-wrap items-center gap-3 border-b p-3">
          <div className="relative w-full sm:w-72">
            <Search aria-hidden className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              value={search}
              onChange={(e) => setParam("q", e.target.value)}
              placeholder="Search name, URL or alias"
              aria-label="Search monitors by name, URL or alias"
              className="pl-8"
            />
          </div>
          <ToggleGroup
            type="single"
            variant="outline"
            size="sm"
            value={status}
            onValueChange={(v) => setParam("status", v === "all" || v === "" ? null : v)}
            aria-label="Filter by status"
            className="flex-wrap"
          >
            <ToggleGroupItem value="all" className="px-3 text-xs">
              All {data && <span className="ml-1 font-mono text-muted-foreground tabular">{data.counts.total}</span>}
            </ToggleGroupItem>
            {STATUS_ORDER.map((s) => {
              const meta = STATUS_META[s];
              const Icon = meta.icon;
              return (
                <ToggleGroupItem key={s} value={s} className="gap-1.5 px-3 text-xs" aria-label={`${meta.label}${data ? ` (${data.counts[s]})` : ""}`}>
                  <Icon aria-hidden className={`size-3.5 ${meta.text}`} />
                  {meta.label}
                  {data && <span className="font-mono text-muted-foreground tabular">{data.counts[s]}</span>}
                </ToggleGroupItem>
              );
            })}
          </ToggleGroup>
        </div>

        {data && (
          <div className="flex flex-wrap items-center gap-2 border-b px-4 py-2 text-xs text-muted-foreground">
            <span role="status">
              {filtered ? `Showing ${rows.length} of ${data.scope.monitors} loaded monitors` : `Showing ${rows.length} monitors`} ·{" "}
              {scopeLabel(data)}
            </span>
            {filtered && (
              <Button
                variant="ghost"
                size="sm"
                className="h-6 px-2 text-xs"
                onClick={() => setParams((prev) => {
                  const next = new URLSearchParams(prev);
                  next.delete("status");
                  next.delete("q");
                  return next;
                })}
              >
                <X aria-hidden /> Clear filters
              </Button>
            )}
          </div>
        )}

        {query.isPending ? (
          <PanelSkeleton rows={6} className="p-4" label="Loading monitors" />
        ) : query.isError && !data ? (
          <div className="p-4">
            <ErrorState error={query.error} onRetry={() => void query.refetch()} />
          </div>
        ) : data && data.counts.total === 0 ? (
          <EmptyState
            title="No monitors yet"
            action={
              canCreate ? (
                <Button onClick={() => setDialog({ kind: "create" })}>
                  <Plus aria-hidden /> Create your first monitor
                </Button>
              ) : undefined
            }
          >
            A monitor checks one HTTP(S) endpoint or private-agent alias on a schedule and records status and latency.
          </EmptyState>
        ) : rows.length === 0 ? (
          <EmptyState title="No monitors match these filters">
            Nothing in the loaded monitors matches
            {status !== "all" ? ` status “${STATUS_META[status].label}”` : ""}
            {needle ? ` and “${search}”` : ""}.
          </EmptyState>
        ) : (
          data && (
            <HealthMatrix
              rows={rows}
              window={window}
              recentLimit={data.scope.recentLimit}
              caption={`Monitors, ${scopeLabel(data)}`}
              actions={(row) => (
                <MonitorActions monitor={row.monitor} onEdit={(m) => setDialog({ kind: "edit", monitor: m })} />
              )}
            />
          )
        )}

        {data && (!data.scope.wholeFleet || cursors.length > 1) && (
          <div className="flex items-center justify-between gap-2 border-t px-4 py-2 text-xs text-muted-foreground">
            <span>Page {cursors.length}. Filters and counts apply to this page only — not the whole fleet.</span>
            <div className="flex gap-2">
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
          </div>
        )}
      </Panel>

      {query.isRefetchError && data && <ErrorState compact error={query.error} onRetry={() => void query.refetch()} />}

      {dialog && (
        <MonitorFormDialog
          key={dialog.kind === "edit" ? `edit-${dialog.monitor.id}` : "create"}
          open
          mode={dialog}
          onOpenChange={(o) => !o && closeDialog()}
          onSaved={(m, created) => {
            onSaved(m, created);
            if (created) router.replace(withWindow("/monitors", window, { q: m.name }));
          }}
        />
      )}
    </div>
  );
}
