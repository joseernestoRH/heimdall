"use client";

import { useState } from "react";
import type { TimeWindow } from "@/api/schemas";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { formatUtc } from "@/lib/format";
import { ApmValue } from "./ApmValue";
import { useApmTraceSearch } from "./hooks";
import { TraceWaterfall } from "./TraceWaterfall";

export function TraceSearch({ window }: { window: TimeWindow }) {
  const [service, setService] = useState("");
  const [status, setStatus] = useState("");
  const [traceId, setTraceId] = useState("");
  const [submitted, setSubmitted] = useState({ service: "", status: "", traceId: "" });
  const [open, setOpen] = useState("");
  const [searched, setSearched] = useState(false);
  const query = useApmTraceSearch(window, submitted, searched);

  return (
    <div>
      <form
        className="flex flex-wrap items-end gap-2 border-b px-4 py-3"
        onSubmit={(event) => {
          event.preventDefault();
          setOpen("");
          setSearched(true);
          setSubmitted({ service: service.trim(), status, traceId: traceId.trim() });
        }}
      >
        <label className="text-xs text-muted-foreground">
          Service
          <input className="mt-1 block rounded border px-2 py-1 text-sm" value={service} onChange={(event) => setService(event.target.value)} />
        </label>
        <label className="text-xs text-muted-foreground">
          Status
          <select className="mt-1 block rounded border px-2 py-1 text-sm" value={status} onChange={(event) => setStatus(event.target.value)}>
            <option value="">Any</option>
            <option value="ok">OK</option>
            <option value="error">Error</option>
            <option value="unset">Not set</option>
          </select>
        </label>
        <label className="text-xs text-muted-foreground">
          Trace id
          <input className="mt-1 block rounded border px-2 py-1 font-mono text-sm" value={traceId} onChange={(event) => setTraceId(event.target.value)} />
        </label>
        <Button type="submit" size="sm">
          Search traces
        </Button>
      </form>
      {!searched ? (
        <EmptyState title="Search traces">Choose a window filter and search the stored traces of this owner.</EmptyState>
      ) : query.isPending ? (
        <PanelSkeleton rows={4} className="p-4" label="Loading traces" />
      ) : !query.data ? (
        <div className="p-4">
          <ErrorState error={query.error} onRetry={() => void query.refetch()} />
        </div>
      ) : query.data.items.length === 0 ? (
        <EmptyState title="No traces">No stored trace matches this search. Producers can sample traces.</EmptyState>
      ) : (
        <>
          <p className="px-4 py-2 text-xs text-muted-foreground">Coverage is {query.data.coverage}. Observed traces are not total traffic.</p>
          <ul className="divide-y" aria-label="Trace search results">
            {query.data.items.map((item) => (
              <li key={item.traceId}>
                <button
                  type="button"
                  aria-pressed={item.traceId === open}
                  onClick={() => setOpen(item.traceId)}
                  className="flex w-full flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2.5 text-left text-sm hover:bg-muted/50"
                >
                  <span className="min-w-0 flex-1 truncate font-mono text-xs">{item.traceId}</span>
                  <span>{item.serviceCount} services</span>
                  <ApmValue value={item.duration} unit="seconds" />
                  <span className="text-xs text-muted-foreground">{formatUtc(item.startedAt)}</span>
                  {item.incomplete && <span className="text-xs">Incomplete</span>}
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
      {open && <TraceWaterfall key={open} traceId={open} />}
    </div>
  );
}
