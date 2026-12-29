"use client";

import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import type { ApmRange, InfraFilter } from "@/api/client";
import { queryKeys } from "@/api/queryKeys";
import { infraKindSchema, type TimeWindow } from "@/api/schemas";
import { useIdentity } from "@/identity/identity";
import { pollingOptions } from "@/lib/query";
import { useUrlSearchParams } from "@/lib/searchParams";
import { parseWindow, WINDOW_MS, withWindow } from "@/lib/timeWindow";

/** Infrastructure answers at most 24 h and opens on 1 h. */
export function useInfraWindow(): [TimeWindow, (next: TimeWindow) => void] {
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

const FILTERS = ["kind", "scope", "namespace"] as const;

function readFilter(params: URLSearchParams): InfraFilter {
  const kind = infraKindSchema.safeParse(params.get("kind"));
  return { kind: kind.success ? kind.data : "", scope: params.get("scope") ?? "", namespace: params.get("namespace") ?? "" };
}

function writeFilter(params: URLSearchParams, filter: InfraFilter): URLSearchParams {
  for (const k of FILTERS) {
    if (filter[k]) params.set(k, filter[k]);
    else params.delete(k);
  }
  return params;
}

/** Filters live in the URL and travel with links, so going back restores them. */
export function useInfraFilter(): [InfraFilter, (next: InfraFilter) => void] {
  const [params, setParams] = useUrlSearchParams();
  return [readFilter(params), (next) => setParams((prev) => writeFilter(new URLSearchParams(prev), next))];
}

export function infraHref(id: string | null, window: TimeWindow, filter: InfraFilter): string {
  const base = id === null ? "/infrastructure" : `/infrastructure/${encodeURIComponent(id)}`;
  return withWindow(`${base}?${writeFilter(new URLSearchParams(), filter).toString()}`, window);
}

function range(window: TimeWindow): ApmRange {
  const to = Date.now();
  return { from: new Date(to - WINDOW_MS[window]).toISOString(), to: new Date(to).toISOString() };
}

// No automatic retries: an owner has few queries in flight. No placeholder
// data: a response is only ever shown for the owner, filter and window it answers.
const options = { ...pollingOptions, retry: false } as const;

export function useInfraResources(window: TimeWindow, filter: InfraFilter, cursor: string) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: queryKeys.infraResources(ownerId, window, filter, cursor),
    queryFn: ({ signal }) => api.getInfraResources(filter, range(window), cursor, signal),
    enabled: !switching,
    ...options,
  });
}

export function useInfraResource(id: string, window: TimeWindow) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: queryKeys.infraResource(ownerId, window, id),
    queryFn: ({ signal }) => api.getInfraResource(id, range(window), signal),
    enabled: !switching,
    ...options,
  });
}
