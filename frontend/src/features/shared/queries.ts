import { useQuery } from "@tanstack/react-query";
import type { ApiClient } from "@/api/client";
import { queryKeys } from "@/api/queryKeys";
import type { Check, TimeWindow } from "@/api/schemas";
import { useIdentity } from "@/identity/identity";
import { pollingOptions } from "@/lib/query";
import { WINDOW_MS } from "@/lib/timeWindow";

export const CHECK_PAGE_SIZE = 100;

export function useOverviewQuery(window: TimeWindow, cursor: string) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: queryKeys.overview(ownerId, window, cursor),
    queryFn: ({ signal }) => api.getOverview({ window, cursor: cursor || undefined }, signal),
    enabled: !switching,
    ...pollingOptions,
  });
}

export function useMonitorQuery(monitorId: string) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: queryKeys.monitor(ownerId, monitorId),
    queryFn: ({ signal }) => api.getMonitor(monitorId, signal),
    enabled: !switching,
  });
}

export function useSummaryQuery(monitorId: string, window: TimeWindow) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: queryKeys.summary(ownerId, monitorId, window),
    queryFn: ({ signal }) => api.getSummary(monitorId, window, signal),
    enabled: !switching,
    ...pollingOptions,
  });
}

export function useMonitorIncidentsQuery(monitorId: string | undefined, window: TimeWindow) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: queryKeys.monitorIncidents(ownerId, monitorId ?? "", window),
    queryFn: ({ signal }) => api.listMonitorIncidents(monitorId ?? "", window, signal),
    enabled: Boolean(monitorId) && !switching,
    ...pollingOptions,
  });
}

export interface LoadedSeries {
  checks: Check[];
  from: number;
  to: number;
  /** Oldest scheduledAt actually loaded; equals `from` when complete. */
  loadedFrom: number;
  complete: boolean;
  pages: number;
}

export interface UtcRange {
  fromMs: number;
  toMs: number;
}

/**
 * Loads up to maxPages newest-first check pages for one monitor inside a
 * fixed UTC [from, to] range. Prefer a shared server-anchored range when
 * available so charts, tables and incident markers agree. The page budget
 * keeps cost predictable; when it is hit the chart discloses how far back
 * it reaches.
 */
export async function loadSeries(
  api: ApiClient,
  monitorId: string,
  window: TimeWindow,
  maxPages: number,
  signal: AbortSignal,
  rangeUtc?: UtcRange,
  locationId?: string,
): Promise<LoadedSeries> {
  const to = rangeUtc?.toMs ?? Date.now();
  const from = rangeUtc?.fromMs ?? to - WINDOW_MS[window];
  const range = { from: new Date(from).toISOString(), to: new Date(to).toISOString() };
  const checks: Check[] = [];
  let cursor = "";
  let pages = 0;
  do {
    const page = await api.listChecks(
      monitorId,
      { ...range, limit: CHECK_PAGE_SIZE, cursor: cursor || undefined, locationId },
      signal,
    );
    checks.push(...page.items);
    cursor = page.nextCursor;
    pages++;
  } while (cursor && pages < maxPages);
  const complete = cursor === "";
  const oldest = checks.at(-1);
  return {
    checks,
    from,
    to,
    loadedFrom: complete || !oldest ? from : Date.parse(oldest.scheduledAt),
    complete,
    pages,
  };
}

export function useLatencySeriesQuery(
  monitorId: string | undefined,
  window: TimeWindow,
  maxPages: number,
  rangeUtc?: UtcRange,
  locationId?: string,
) {
  const { ownerId, api, switching } = useIdentity();
  const rangeKey = rangeUtc ? `${rangeUtc.fromMs}:${rangeUtc.toMs}` : "live";
  return useQuery({
    queryKey: [...queryKeys.series(ownerId, monitorId ?? "", window, maxPages, locationId ?? ""), rangeKey],
    queryFn: ({ signal }) => loadSeries(api, monitorId ?? "", window, maxPages, signal, rangeUtc, locationId),
    enabled: Boolean(monitorId) && !switching,
    ...pollingOptions,
  });
}
