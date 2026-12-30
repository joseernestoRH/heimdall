"use client";

import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import type { ApiClient, ApmRange, ApmSelection } from "@/api/client";
import { queryKeys } from "@/api/queryKeys";
import type { TimeWindow } from "@/api/schemas";
import { useIdentity } from "@/identity/identity";
import { pollingOptions } from "@/lib/query";
import { useUrlSearchParams } from "@/lib/searchParams";
import { parseWindow, WINDOW_MS } from "@/lib/timeWindow";

/** APM answers at most 24 h and opens on 1 h, unlike the rest of the console. */
export function useApmWindow(): [TimeWindow, (next: TimeWindow) => void] {
  const [params, setParams] = useUrlSearchParams();
  const raw = params.get("window");
  useEffect(() => {
    if (raw !== null) return;
    setParams((prev) => {
      const copy = new URLSearchParams(prev);
      copy.set("window", "1h");
      return copy;
    });
  }, [raw, setParams]);
  const setWindow = (next: TimeWindow) =>
    setParams((prev) => {
      const copy = new URLSearchParams(prev);
      copy.set("window", next);
      return copy;
    });
  return [raw === null ? "1h" : parseWindow(raw), setWindow];
}

function range(window: TimeWindow): ApmRange {
  const to = Date.now();
  return { from: new Date(to - WINDOW_MS[window]).toISOString(), to: new Date(to).toISOString() };
}

// No automatic retries: an owner has few queries in flight, polling already
// repeats and every error state offers Retry. Cached data is never shown for
// another key, so a slow response for an old window or owner is not drawn.
const apmOptions = { ...pollingOptions, retry: false } as const;

export function useApmServices(window: TimeWindow, cursor: string) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: queryKeys.apmServices(ownerId, window, cursor),
    queryFn: ({ signal }) => api.getApmServices(range(window), cursor, signal),
    enabled: !switching,
    ...apmOptions,
  });
}

export function useApmRed(selection: ApmSelection, window: TimeWindow) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: queryKeys.apmService(ownerId, "red", window, selection),
    queryFn: ({ signal }) => api.getApmRed(selection, range(window), signal),
    enabled: !switching,
    ...apmOptions,
  });
}

export function useApmEndpoints(selection: ApmSelection, window: TimeWindow) {
  const { ownerId, api, switching } = useIdentity();
  const service = { service: selection.service, namespace: selection.namespace, environment: selection.environment };
  return useQuery({
    queryKey: queryKeys.apmService(ownerId, "endpoints", window, service),
    queryFn: ({ signal }) => api.getApmEndpoints(service, range(window), signal),
    enabled: !switching,
    ...apmOptions,
  });
}

export function useApmSamples(selection: ApmSelection, window: TimeWindow) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: queryKeys.apmService(ownerId, "samples", window, selection),
    queryFn: ({ signal }) => api.getApmSamples(selection, range(window), signal),
    enabled: !switching,
    ...apmOptions,
  });
}

/** The runtime, exception and database views cover the whole service. */
function useApmServiceView<T>(
  view: "runtime" | "exceptions" | "database",
  selection: ApmSelection,
  window: TimeWindow,
  fetch: (api: ApiClient, service: ApmSelection, range: ApmRange, signal: AbortSignal) => Promise<T>,
) {
  const { ownerId, api, switching } = useIdentity();
  const service = { service: selection.service, namespace: selection.namespace, environment: selection.environment };
  return useQuery({
    queryKey: queryKeys.apmService(ownerId, view, window, service),
    queryFn: ({ signal }) => fetch(api, service, range(window), signal),
    enabled: !switching,
    ...apmOptions,
  });
}

export function useApmRuntime(selection: ApmSelection, window: TimeWindow) {
  return useApmServiceView("runtime", selection, window, (api, ...args) => api.getApmRuntime(...args));
}

export function useApmExceptions(selection: ApmSelection, window: TimeWindow) {
  return useApmServiceView("exceptions", selection, window, (api, ...args) => api.getApmExceptions(...args));
}

export function useApmDatabase(selection: ApmSelection, window: TimeWindow) {
  return useApmServiceView("database", selection, window, (api, ...args) => api.getApmDatabase(...args));
}

export function useApmTrace(traceId: string) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: queryKeys.apmTrace(ownerId, traceId),
    queryFn: ({ signal }) => api.getApmTrace(traceId, signal),
    enabled: !switching,
    retry: false,
  });
}

export function useApmTraceSearch(
  window: TimeWindow,
  filters: { service: string; status: string; traceId: string },
  enabled: boolean,
) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: ["owner", ownerId, "apm", "trace-search", window, filters.service, filters.status, filters.traceId],
    queryFn: ({ signal }) => api.searchApmTraces(range(window), filters, signal),
    enabled: enabled && !switching && window !== "7d",
    ...apmOptions,
  });
}
