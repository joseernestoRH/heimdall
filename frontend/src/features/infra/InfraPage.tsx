"use client";

import { ChevronLeft, ChevronRight, Server } from "lucide-react";
import Link from "next/link";
import { useId, useState, type FormEvent } from "react";
import type { InfraFilter } from "@/api/client";
import { infraKindSchema, type InfraItem, type TimeWindow } from "@/api/schemas";
import { PageHeader, Panel } from "@/components/layout/Panel";
import { Freshness } from "@/components/states/Freshness";
import { EmptyState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useIdentity } from "@/identity/identity";
import { formatUtc } from "@/lib/format";
import { WINDOW_LABELS } from "@/lib/timeWindow";
import { ageAt, describeMeasure, kindLabel } from "./format";
import { infraHref, useInfraFilter, useInfraResources, useInfraWindow } from "./hooks";
import { InfraError, InfraValue, UnsupportedWindow } from "./InfraValue";

const NO_FILTER: InfraFilter = { kind: "", scope: "", namespace: "" };

function Filters({ filter, onApply }: { filter: InfraFilter; onApply: (next: InfraFilter) => void }) {
  const kindId = useId();
  const [draft, setDraft] = useState(filter);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    onApply({ kind: draft.kind, scope: draft.scope.trim(), namespace: draft.namespace.trim() });
  };
  return (
    <form onSubmit={submit} aria-label="Filters" className="flex flex-wrap items-end gap-3 border-b px-4 py-3 text-xs">
      <div className="space-y-1">
        <label htmlFor={kindId} className="block text-muted-foreground">Kind</label>
        <select
          id={kindId}
          className="h-8 rounded-md border bg-background px-2 text-sm"
          value={draft.kind}
          onChange={(e) => onApply({ ...filter, kind: e.target.value })}
        >
          <option value="">All kinds</option>
          {infraKindSchema.options.map((k) => (
            <option key={k} value={k}>
              {kindLabel({ kind: k, workloadKind: "" })}
            </option>
          ))}
        </select>
      </div>
      <label className="space-y-1">
        <span className="block text-muted-foreground">Cluster or environment</span>
        <Input className="h-8 w-48" maxLength={253} value={draft.scope} onChange={(e) => setDraft({ ...draft, scope: e.target.value })} />
      </label>
      <label className="space-y-1">
        <span className="block text-muted-foreground">Namespace</span>
        <Input className="h-8 w-40" maxLength={253} value={draft.namespace} onChange={(e) => setDraft({ ...draft, namespace: e.target.value })} />
      </label>
      <Button type="submit" size="sm" variant="outline">
        Apply
      </Button>
      {(filter.kind || filter.scope || filter.namespace) && (
        <Button type="button" size="sm" variant="ghost" onClick={() => onApply(NO_FILTER)}>
          Clear filters
        </Button>
      )}
    </form>
  );
}

function State({ item, to }: { item: InfraItem; to: string }) {
  const { phase, "replicas.available": available, "replicas.desired": desired } = item.summary;
  return (
    <div className="space-y-0.5">
      {phase && (
        <div>
          <InfraValue measure={phase} to={to} stacked />
        </div>
      )}
      {(available || desired) &&
        (available?.status === "ok" && desired?.status === "ok" ? (
          <div className="tabular whitespace-nowrap">
            {available.value} of {desired.value} replicas
          </div>
        ) : available?.status === "stale" && desired?.status === "stale" ? (
          <div data-status="stale" className="text-muted-foreground">
            <span className="text-unknown-fg">Stale</span>
            <span className="block text-xs">
              {describeMeasure({ ...available, lastValue: null }, to).note}
              {available.lastValue !== null && desired.lastValue !== null && ` · last ${available.lastValue} of ${desired.lastValue} replicas`}
            </span>
          </div>
        ) : (
          <>
            <div>
              <span className="text-xs text-muted-foreground">Available replicas: </span>
              <InfraValue measure={available} to={to} />
            </div>
            <div>
              <span className="text-xs text-muted-foreground">Desired replicas: </span>
              <InfraValue measure={desired} to={to} />
            </div>
          </>
        ))}
      <div className="text-xs whitespace-nowrap text-muted-foreground" title={formatUtc(item.lastSampleAt)}>
        {item.freshness === "fresh" ? "Reporting" : "Not reporting"} · seen {ageAt(item.lastSampleAt, to)}
      </div>
    </div>
  );
}

function Usage({ item, group, to }: { item: InfraItem; group: "cpu" | "memory"; to: string }) {
  const usage = item.summary[`${group}.usage`];
  const utilization = item.summary[`${group}.utilization`];
  return (
    <div className="space-y-0.5">
      <InfraValue measure={usage} to={to} stacked />
      {utilization && !(utilization.status === "stale" && usage?.status === "stale" && utilization.lastValue === null) && (
        <div className="text-xs">
          <span className="text-muted-foreground">Utilization </span>
          <InfraValue measure={utilization} to={to} />
        </div>
      )}
    </div>
  );
}

export function ResourceTable({
  items,
  to,
  window,
  filter,
  caption,
}: {
  items: InfraItem[];
  to: string;
  window: TimeWindow;
  filter: InfraFilter;
  caption: string;
}) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-sm">
        <caption className="sr-only">{caption}</caption>
        <thead>
          <tr className="border-b text-left text-xs text-muted-foreground">
            <th scope="col" className="py-2 pr-3 pl-4 font-medium">Resource</th>
            <th scope="col" className="px-3 py-2 font-medium">Kind</th>
            <th scope="col" className="px-3 py-2 font-medium">Cluster / environment</th>
            <th scope="col" className="px-3 py-2 font-medium">State</th>
            <th scope="col" className="px-3 py-2 font-medium">CPU</th>
            <th scope="col" className="py-2 pr-4 pl-3 font-medium">Memory</th>
          </tr>
        </thead>
        <tbody>
          {items.map((item) => (
            <tr key={item.id} className="border-b align-top last:border-0">
              <th scope="row" className="py-2.5 pr-3 pl-4 text-left font-medium">
                <Link href={infraHref(item.id, window, filter)} className="whitespace-nowrap text-primary hover:underline">
                  {item.name}
                </Link>
                {item.namespace && <span className="block text-xs font-normal text-muted-foreground">{item.namespace}</span>}
              </th>
              <td className="px-3 py-2.5">{kindLabel(item)}</td>
              <td className="px-3 py-2.5 font-mono text-xs">{item.scope || "not set"}</td>
              <td className="px-3 py-2.5"><State item={item} to={to} /></td>
              <td className="px-3 py-2.5"><Usage item={item} group="cpu" to={to} /></td>
              <td className="py-2.5 pr-4 pl-3"><Usage item={item} group="memory" to={to} /></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Inventory({ window, filter }: { window: TimeWindow; filter: InfraFilter }) {
  const [cursors, setCursors] = useState<string[]>([""]);
  const query = useInfraResources(window, filter, cursors.at(-1) ?? "");
  if (query.isPending) return <PanelSkeleton rows={6} className="p-4" label="Loading resources" />;
  const nextCursor = query.data?.nextCursor;
  // Outside the data, so a page that fails can still be left.
  const pager = (
    <div className="flex items-center justify-end gap-2 border-t px-4 py-2">
      <Button size="sm" variant="outline" disabled={cursors.length === 1} onClick={() => setCursors((c) => c.slice(0, -1))}>
        <ChevronLeft aria-hidden /> Previous
      </Button>
      <Button size="sm" variant="outline" disabled={!nextCursor} onClick={() => setCursors((c) => [...c, nextCursor ?? ""])}>
        Next <ChevronRight aria-hidden />
      </Button>
    </div>
  );
  if (!query.data) {
    return (
      <>
        <div className="p-4">
          <InfraError error={query.error} onRetry={() => void query.refetch()} />
        </div>
        {cursors.length > 1 && pager}
      </>
    );
  }
  const { items, to } = query.data;
  const filtered = Boolean(filter.kind || filter.scope || filter.namespace);
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2 text-xs text-muted-foreground">
        <span>
          Page {cursors.length} · {WINDOW_LABELS[window].toLowerCase()}
        </span>
        <Freshness updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} refreshFailed={query.isRefetchError} />
      </div>
      {items.length === 0 ? (
        <EmptyState
          icon={<Server aria-hidden className="size-5" />}
          title={cursors.length > 1 ? "No more resources" : filtered ? "No matching resources" : "No infrastructure resources"}
        >
          {filtered
            ? "No resource matches these filters in this window."
            : "No host or cluster sent metrics in this window. Run a collector with an ingest credential of this owner."}
        </EmptyState>
      ) : (
        <ResourceTable items={items} to={to} window={window} filter={filter} caption="Infrastructure resources with state, CPU and memory" />
      )}
      {pager}
    </>
  );
}

export default function InfraPage() {
  const { ownerId } = useIdentity();
  const [window, setWindow] = useInfraWindow();
  const [filter, setFilter] = useInfraFilter();
  const key = JSON.stringify([ownerId, filter]);
  return (
    <div className="space-y-5">
      <PageHeader title="Infrastructure" description="Hosts, nodes, workloads, pods and containers that report for this owner." />
      <Panel bodyClassName="p-0">
        {window === "7d" ? (
          <UnsupportedWindow onSelect={setWindow} />
        ) : (
          <>
            <Filters key={key} filter={filter} onApply={setFilter} />
            <Inventory key={`${key}:${window}`} window={window} filter={filter} />
          </>
        )}
      </Panel>
    </div>
  );
}
