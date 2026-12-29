"use client";

import { ChevronLeft } from "lucide-react";
import Link from "next/link";
import { useParams } from "next/navigation";
import type { ReactNode } from "react";
import { asApiError } from "@/api/errors";
import { infraIdSchema, type InfraDetail, type TimeWindow } from "@/api/schemas";
import { PageHeader, Panel } from "@/components/layout/Panel";
import { Freshness } from "@/components/states/Freshness";
import { EmptyState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { useIdentity } from "@/identity/identity";
import { formatInterval, formatUtc } from "@/lib/format";
import { pathParam } from "@/lib/pathParam";
import { WINDOW_LABELS } from "@/lib/timeWindow";
import { ageAt, eventLabel, groupMetrics, kindLabel, metricLabel, scopeLabel, sortMetrics } from "./format";
import { infraHref, useInfraFilter, useInfraResource, useInfraWindow } from "./hooks";
import { InfraCharts } from "./InfraCharts";
import { ResourceTable } from "./InfraPage";
import { InfraError, InfraValue, UnsupportedWindow } from "./InfraValue";

const DIMENSIONS: Record<string, string> = { mountpoint: "Filesystems", disk: "Disks", interface: "Network interfaces" };

function Breakdowns({ detail }: { detail: InfraDetail }) {
  const dims = [...new Set(detail.breakdowns.map((b) => b.dimension))];
  return dims.map((dim) => {
    const rows = detail.breakdowns.filter((b) => b.dimension === dim);
    const metrics = sortMetrics([...new Set(rows.flatMap((r) => Object.keys(r.current)))]);
    return (
      <Panel key={dim} title={DIMENSIONS[dim] ?? dim} bodyClassName="overflow-x-auto p-0">
        <table className="w-full text-sm">
          <thead>
            <tr className="border-b text-left text-xs text-muted-foreground">
              <th scope="col" className="py-2 pr-3 pl-4 font-medium">Name</th>
              {metrics.map((m) => (
                <th key={m} scope="col" className="px-3 py-2 font-medium">
                  {metricLabel(m, detail.resource.kind)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.name} className="border-b align-top last:border-0">
                <th scope="row" className="py-2 pr-3 pl-4 text-left font-mono text-xs font-normal">{r.name}</th>
                {metrics.map((m) => (
                  <td key={m} className="px-3 py-2">
                    <InfraValue measure={r.current[m]} to={detail.to} stacked />
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </Panel>
    );
  });
}

function Detail({ id, window, back }: { id: string; window: TimeWindow; back: ReactNode }) {
  const [filter] = useInfraFilter();
  const query = useInfraResource(id, window);
  // A resource that is gone must not linger from the cache.
  const gone = query.isError && asApiError(query.error).kind === "not_found";
  if (query.isPending || !query.data || gone) {
    return (
      <div className="space-y-5">
        <PageHeader title="Resource" actions={back} />
        {query.isPending ? (
          <Panel>
            <PanelSkeleton rows={8} label="Loading resource" />
          </Panel>
        ) : gone ? (
          <EmptyState title="Resource not found">
            This resource sent no metrics in this window, does not exist or belongs to another owner.
          </EmptyState>
        ) : (
          <InfraError error={query.error} onRetry={() => void query.refetch()} />
        )}
      </div>
    );
  }
  const d = query.data;
  const r = d.resource;
  const names = new Map([r, ...d.children].map((c) => [c.id, c.name]));
  const childTitle = r.kind === "workload" ? "Pods" : "Containers";
  return (
    <div className="space-y-5">
      <PageHeader
        title={r.name}
        actions={back}
        description={
          <span>
            {[kindLabel(r), `${scopeLabel(r.kind)}: ${r.scope || "not set"}`, r.namespace && `Namespace: ${r.namespace}`].filter(Boolean).join(" · ")}
            {d.parent && (
              <>
                {" · "}
                {kindLabel(d.parent)}:{" "}
                <Link href={infraHref(d.parent.id, window, filter)} className="text-primary hover:underline">
                  {d.parent.name}
                </Link>
              </>
            )}
          </span>
        }
      />
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
        <span>
          {WINDOW_LABELS[window]} · latest sample {formatUtc(d.lastSampleAt)}
        </span>
        <Freshness updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} refreshFailed={query.isRefetchError} />
      </div>
      {d.freshness === "stale" && (
        <p role="note" className="rounded-md border border-unknown/50 bg-unknown/10 px-4 py-2 text-sm">
          Stale: this resource stopped reporting. Its last sample was {ageAt(d.lastSampleAt, d.to)}.
        </p>
      )}
      <div className="grid items-start gap-4 md:grid-cols-2 xl:grid-cols-3">
        {groupMetrics(d.current).map((g) => (
          <Panel key={g.id} title={g.title} description={g.id === "replicas" ? "Pod counts, separate from consumption." : undefined}>
            <dl className="space-y-2 text-sm">
              {g.metrics.map((m) => (
                <div key={m} className="flex items-baseline justify-between gap-4">
                  <dt className="text-muted-foreground">{metricLabel(m, r.kind)}</dt>
                  <dd className="text-right font-medium">
                    <InfraValue measure={d.current[m]} to={d.to} stacked />
                  </dd>
                </div>
              ))}
            </dl>
          </Panel>
        ))}
      </div>
      <Panel
        title="History"
        description={`One point per ${formatInterval(d.step)}. Gaps are steps without data.${d.events.length > 0 ? " R marks a restart, I an instance change." : ""}`}
      >
        <InfraCharts detail={d} />
      </Panel>
      <Breakdowns detail={d} />
      {(r.kind === "workload" || r.kind === "pod") && (
        <Panel title={childTitle} bodyClassName="p-0">
          {d.children.length === 0 ? (
            <p className="p-4 text-sm text-muted-foreground">No {childTitle.toLowerCase()} reported in this window.</p>
          ) : (
            <ResourceTable items={d.children} to={d.to} window={window} filter={filter} caption={`${childTitle} of ${r.name}`} />
          )}
          {d.childrenTruncated && (
            <p className="border-t px-4 py-2 text-xs text-muted-foreground">Only the first {d.children.length} are listed.</p>
          )}
        </Panel>
      )}
      <Panel title="Lifecycle events" bodyClassName="p-0">
        {d.events.length === 0 ? (
          <p className="p-4 text-sm text-muted-foreground">
            No lifecycle events observed in this window.
            {(d.current["restarts.increase"]?.value ?? 0) > 0 && " The restart count grew, but the time of those restarts was not recorded."}
          </p>
        ) : (
          <ul className="divide-y text-sm">
            {[...d.events].reverse().map((e, i) => (
              <li key={i} className="flex flex-wrap gap-x-4 gap-y-1 px-4 py-2">
                <span className="w-36 font-medium">{eventLabel(e)}</span>
                <span className="tabular text-muted-foreground">{formatUtc(e.at)}</span>
                {e.resourceId !== r.id && infraIdSchema.safeParse(e.resourceId).success && (
                  <Link href={infraHref(e.resourceId, window, filter)} className="text-primary hover:underline">
                    {names.get(e.resourceId) ?? "Open resource"}
                  </Link>
                )}
                {e.instance && <span className="font-mono text-xs break-all text-muted-foreground">instance {e.instance}</span>}
              </li>
            ))}
          </ul>
        )}
        {d.eventsTruncated && (
          <p className="border-t px-4 py-2 text-xs text-muted-foreground">Only the newest {d.events.length} events are shown.</p>
        )}
      </Panel>
    </div>
  );
}

export default function ResourceDetail() {
  const { ownerId } = useIdentity();
  const [window, setWindow] = useInfraWindow();
  const [filter] = useInfraFilter();
  const id = pathParam(useParams().resourceId);
  const back = (
    <Button asChild size="sm" variant="ghost">
      <Link href={infraHref(null, window, filter)}>
        <ChevronLeft aria-hidden /> All resources
      </Link>
    </Button>
  );
  if (!infraIdSchema.safeParse(id).success) {
    return (
      <EmptyState title="Resource not found" action={back}>
        This is not a valid resource address.
      </EmptyState>
    );
  }
  if (window === "7d") {
    return (
      <div className="space-y-5">
        <PageHeader title="Resource" actions={back} />
        <Panel>
          <UnsupportedWindow onSelect={setWindow} />
        </Panel>
      </div>
    );
  }
  return <Detail key={`${ownerId}:${window}:${id}`} id={id} window={window} back={back} />;
}
