"use client";

import { ChevronLeft, ChevronRight, ScrollText } from "lucide-react";
import Link from "next/link";
import { useMemo, useState } from "react";
import type { LogItem, TimeWindow } from "@/api/schemas";
import { PageHeader, Panel } from "@/components/layout/Panel";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { TraceWaterfall } from "@/features/apm/TraceWaterfall";
import { useIdentity } from "@/identity/identity";
import { formatUtc } from "@/lib/format";
import { useUrlSearchParams } from "@/lib/searchParams";
import { WINDOW_LABELS, withWindow } from "@/lib/timeWindow";
import { useLogSearch, useLogWindow } from "./hooks";

function LogsUnsupportedWindow({ onSelect }: { onSelect: (window: "1h" | "24h") => void }) {
  return (
    <EmptyState
      title="Logs cover at most 24 hours"
      action={
        <div className="flex gap-2">
          <Button size="sm" variant="outline" onClick={() => onSelect("1h")}>
            Show last hour
          </Button>
          <Button size="sm" variant="outline" onClick={() => onSelect("24h")}>
            Show last 24 hours
          </Button>
        </div>
      }
    >
      The 7 day window is not supported on the log explorer. Pick a shorter window.
    </EmptyState>
  );
}

function LogRow({
  item,
  window,
  onOpenTrace,
}: {
  item: LogItem;
  window: TimeWindow;
  onOpenTrace: (traceId: string) => void;
}) {
  return (
    <li className="space-y-1 px-4 py-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
        <span>{formatUtc(item.timestamp)}</span>
        <span>{item.severity}</span>
        <span>{item.service || "unidentified"}</span>
        {item.truncatedBody && <span>Body truncated</span>}
      </div>
      <pre className="whitespace-pre-wrap break-words font-sans text-sm">{item.body}</pre>
      {Object.keys(item.attributes).length > 0 && (
        <pre className="whitespace-pre-wrap break-words font-mono text-xs text-muted-foreground">
          {Object.entries(item.attributes)
            .map(([key, value]) => `${key}=${value}`)
            .join(" ")}
        </pre>
      )}
      <div className="flex flex-wrap gap-3 text-sm">
        {item.traceId ? (
          <button type="button" className="underline-offset-4 hover:underline" onClick={() => onOpenTrace(item.traceId)}>
            Open trace {item.traceId}
          </button>
        ) : (
          <span className="text-muted-foreground">No stored trace id</span>
        )}
        {item.traceId && item.spanId && (
          <Link href={withWindow("/logs", window, { traceId: item.traceId, spanId: item.spanId })} className="underline-offset-4 hover:underline">
            Logs of this span
          </Link>
        )}
      </div>
    </li>
  );
}

export default function LogExplorer() {
  const { ownerId } = useIdentity();
  const [window, setWindow] = useLogWindow();
  const [params] = useUrlSearchParams();
  const [service, setService] = useState(params.get("service") ?? "");
  const [environment, setEnvironment] = useState(params.get("environment") ?? "");
  const [severity, setSeverity] = useState(params.get("severity") ?? "");
  const [query, setQuery] = useState(params.get("q") ?? "");
  const [submitted, setSubmitted] = useState({
    service: params.get("service") ?? "",
    environment: params.get("environment") ?? "",
    severity: params.get("severity") ?? "",
    q: params.get("q") ?? "",
    traceId: params.get("traceId") ?? "",
    spanId: params.get("spanId") ?? "",
  });
  const [cursors, setCursors] = useState<string[]>([""]);
  const [openTrace, setOpenTrace] = useState(params.get("traceId") ?? "");
  const [pagedWindow, setPagedWindow] = useState(window);
  const [pagedOwner, setPagedOwner] = useState(ownerId);
  const urlTraceId = params.get("traceId") ?? "";
  const urlSpanId = params.get("spanId") ?? "";
  const urlService = params.get("service") ?? "";
  const urlEnvironment = params.get("environment") ?? "";
  const urlSeverity = params.get("severity") ?? "";
  const urlQuery = params.get("q") ?? "";
  const [pagedTrace, setPagedTrace] = useState({ traceId: urlTraceId, spanId: urlSpanId });
  if (pagedWindow !== window || pagedOwner !== ownerId) {
    setPagedWindow(window);
    setPagedOwner(ownerId);
    setCursors([""]);
    setOpenTrace("");
  }
  if (pagedTrace.traceId !== urlTraceId || pagedTrace.spanId !== urlSpanId) {
    setPagedTrace({ traceId: urlTraceId, spanId: urlSpanId });
    setService(urlService);
    setEnvironment(urlEnvironment);
    setSeverity(urlSeverity);
    setQuery(urlQuery);
    setSubmitted({
      service: urlService,
      environment: urlEnvironment,
      severity: urlSeverity,
      q: urlQuery,
      traceId: urlTraceId,
      spanId: urlSpanId,
    });
    setCursors([""]);
    setOpenTrace(urlTraceId);
  }
  const filters = useMemo(
    () => ({ ...submitted, cursor: cursors.at(-1) ?? "" }),
    [submitted, cursors],
  );
  const search = useLogSearch(window, filters);

  return (
    <div className="space-y-5">
      <PageHeader title="Logs" description="Structured logs of this owner. Producer text is shown as text." />
      <Panel bodyClassName="p-0">
        {window === "7d" ? (
          <LogsUnsupportedWindow onSelect={setWindow} />
        ) : (
          <>
            <form
              className="flex flex-wrap items-end gap-2 border-b px-4 py-3"
              onSubmit={(event) => {
                event.preventDefault();
                setCursors([""]);
                setOpenTrace("");
                setSubmitted({
                  service: service.trim(),
                  environment: environment.trim(),
                  severity: severity.trim(),
                  q: query.trim(),
                  traceId: submitted.traceId,
                  spanId: submitted.spanId,
                });
              }}
            >
              <label className="text-xs text-muted-foreground">
                Service
                <input className="mt-1 block rounded border px-2 py-1 text-sm" value={service} onChange={(event) => setService(event.target.value)} />
              </label>
              <label className="text-xs text-muted-foreground">
                Environment
                <input className="mt-1 block rounded border px-2 py-1 text-sm" value={environment} onChange={(event) => setEnvironment(event.target.value)} />
              </label>
              <label className="text-xs text-muted-foreground">
                Severity
                <select className="mt-1 block rounded border px-2 py-1 text-sm" value={severity} onChange={(event) => setSeverity(event.target.value)}>
                  <option value="">Any</option>
                  {["TRACE", "DEBUG", "INFO", "WARN", "ERROR", "FATAL", "unknown"].map((level) => (
                    <option key={level} value={level}>
                      {level}
                    </option>
                  ))}
                </select>
              </label>
              <label className="text-xs text-muted-foreground">
                Text
                <input className="mt-1 block rounded border px-2 py-1 text-sm" value={query} onChange={(event) => setQuery(event.target.value)} />
              </label>
              <Button type="submit" size="sm">
                Search logs
              </Button>
            </form>
            <p className="border-b px-4 py-2 text-xs text-muted-foreground">
              {WINDOW_LABELS[window].toLowerCase()} · coverage unknown. A shared service name does not mean a log caused an incident.
            </p>
            <p className="border-b px-4 py-2 text-sm">
              <Link href="/incidents" className="underline-offset-4 hover:underline">
                Open incidents
              </Link>
              <span className="text-muted-foreground"> — navigation only. No stored identifier ties a log to an incident.</span>
            </p>
            {search.isPending ? (
              <PanelSkeleton rows={6} className="p-4" label="Loading logs" />
            ) : !search.data ? (
              <div className="p-4">
                <ErrorState error={search.error} onRetry={() => void search.refetch()} />
              </div>
            ) : search.data.items.length === 0 ? (
              <EmptyState icon={<ScrollText aria-hidden className="size-5" />} title="No logs">
                No stored log matches this search for owner {ownerId}.
              </EmptyState>
            ) : (
              <ul aria-label="Log search results" className="divide-y">
                {search.data.items.map((item) => (
                  <LogRow key={item.id} item={item} window={window} onOpenTrace={setOpenTrace} />
                ))}
              </ul>
            )}
            <div className="flex items-center justify-end gap-2 border-t px-4 py-2">
              <Button size="sm" variant="outline" disabled={cursors.length === 1} onClick={() => setCursors((c) => c.slice(0, -1))}>
                <ChevronLeft aria-hidden /> Previous
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={!search.data?.nextCursor}
                onClick={() => setCursors((c) => [...c, search.data?.nextCursor ?? ""])}
              >
                Next <ChevronRight aria-hidden />
              </Button>
            </div>
          </>
        )}
      </Panel>
      {window !== "7d" && openTrace && (
        <Panel title="Correlated trace" bodyClassName="p-0">
          <p className="px-4 py-2 text-sm">
            <Link href={withWindow("/apm", "1h")} className="underline-offset-4 hover:underline">
              Open APM
            </Link>
          </p>
          <TraceWaterfall key={openTrace} traceId={openTrace} />
        </Panel>
      )}
    </div>
  );
}
