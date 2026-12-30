import type { ApmSelection, InfraFilter, LogFilters } from "./client";
import type { IncidentStatusFilter, TimeWindow } from "./schemas";

// Every key starts with the owner so cached data can never be served to a
// different identity, even if the cache were not cleared on switch.
export const queryKeys = {
  owner: (owner: string) => ["owner", owner] as const,
  role: (owner: string, subject: string | null) => ["owner", owner, "role", subject] as const,
  agents: (owner: string) => ["owner", owner, "agents"] as const,
  agent: (owner: string, id: string) => ["owner", owner, "agents", id] as const,
  overview: (owner: string, window: TimeWindow, cursor: string) =>
    ["owner", owner, "overview", window, cursor] as const,
  monitors: (owner: string) => ["owner", owner, "monitors"] as const,
  monitor: (owner: string, id: string) => ["owner", owner, "monitors", id] as const,
  summary: (owner: string, id: string, window: TimeWindow) =>
    ["owner", owner, "monitors", id, "summary", window] as const,
  checks: (owner: string, id: string, from: string, to: string, cursor: string) =>
    ["owner", owner, "monitors", id, "checks", from, to, cursor] as const,
  series: (owner: string, id: string, window: TimeWindow, maxPages: number, locationId = "") =>
    ["owner", owner, "monitors", id, "series", window, maxPages, locationId] as const,
  monitorIncidents: (owner: string, id: string, window: TimeWindow) =>
    ["owner", owner, "monitors", id, "incidents", window] as const,
  incidents: (owner: string, status: IncidentStatusFilter, cursor: string) =>
    ["owner", owner, "incidents", status, cursor] as const,
  incident: (owner: string, id: string) => ["owner", owner, "incident", id] as const,
  secrets: (owner: string) => ["owner", owner, "secrets"] as const,
  apmServices: (owner: string, window: TimeWindow, cursor: string) =>
    ["owner", owner, "apm", "services", window, cursor] as const,
  apmService: (owner: string, view: "red" | "endpoints" | "samples" | "runtime" | "exceptions" | "database", window: TimeWindow, selection: ApmSelection) =>
    [
      "owner",
      owner,
      "apm",
      view,
      window,
      selection.namespace,
      selection.service,
      selection.environment,
      selection.method ?? null,
      selection.route ?? "",
    ] as const,
  apmTrace: (owner: string, traceId: string) => ["owner", owner, "apm", "trace", traceId] as const,
  infraResources: (owner: string, window: TimeWindow, filter: InfraFilter, cursor: string) =>
    ["owner", owner, "infra", "resources", window, filter.kind, filter.scope, filter.namespace, cursor] as const,
  infraResource: (owner: string, window: TimeWindow, id: string) => ["owner", owner, "infra", "resource", window, id] as const,
  logs: (owner: string, window: TimeWindow, filters: LogFilters) =>
    [
      "owner",
      owner,
      "logs",
      window,
      filters.service ?? "",
      filters.namespace ?? "",
      filters.environment ?? "",
      filters.severity ?? "",
      filters.traceId ?? "",
      filters.spanId ?? "",
      filters.q ?? "",
      filters.cursor ?? "",
    ] as const,
};
