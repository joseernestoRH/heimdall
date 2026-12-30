"use client";

import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo } from "react";
import type { LogFilters } from "@/api/client";
import { queryKeys } from "@/api/queryKeys";
import type { TimeWindow } from "@/api/schemas";
import { useIdentity } from "@/identity/identity";
import { pollingOptions } from "@/lib/query";
import { useUrlSearchParams } from "@/lib/searchParams";
import { parseWindow, WINDOW_MS } from "@/lib/timeWindow";

/** Logs answer at most 24 h and open on 1 h, matching the APM window rule. */
export function useLogWindow(): [TimeWindow, (next: TimeWindow) => void] {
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

function range(window: TimeWindow) {
  const to = Date.now();
  return { from: new Date(to - WINDOW_MS[window]).toISOString(), to: new Date(to).toISOString() };
}

const logOptions = { ...pollingOptions, retry: false } as const;

export function useLogSearch(window: TimeWindow, filters: LogFilters) {
  const { ownerId, api, switching } = useIdentity();
  // The cursor is bound to the issued from/to. Recomputing Date.now() on the
  // next page would reject that cursor as an invalid log query.
  const frozenKey = [
    ownerId,
    window,
    filters.service ?? "",
    filters.namespace ?? "",
    filters.environment ?? "",
    filters.severity ?? "",
    filters.traceId ?? "",
    filters.spanId ?? "",
    filters.q ?? "",
  ].join("\0");
  const frozen = useMemo(() => {
    void frozenKey;
    return range(window);
  }, [frozenKey, window]);
  return useQuery({
    queryKey: queryKeys.logs(ownerId, window, filters),
    queryFn: ({ signal }) => api.searchLogs(frozen, filters, signal),
    enabled: !switching && window !== "7d",
    ...logOptions,
  });
}
