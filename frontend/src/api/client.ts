import type { z } from "zod";
import { ApiRequestError, fromResponse } from "./errors";
import {
  agentListSchema,
  agentSchema,
  apiErrorBodySchema,
  checkListSchema,
  enrollmentSchema,
  incidentDetailSchema,
  incidentListSchema,
  membershipSchema,
  monitorIncidentListSchema,
  monitorListSchema,
  monitorSchema,
  monitorSummarySchema,
  overviewSchema,
  secretListSchema,
  secretSchema,
  type IncidentStatusFilter,
  type MonitorInput,
  type MonitorPatch,
  type TimeWindow,
} from "./schemas";

const API_BASE = "/api/v1";
const REQUEST_TIMEOUT_MS = 15_000;

export interface PageParams {
  limit?: number;
  cursor?: string;
}

export interface CheckRange extends PageParams {
  from?: string;
  to?: string;
  locationId?: string;
}

const EXPECTED_OWNER_HEADER = "X-Heimdall-Expected-Owner";

// Browser traffic uses the Next.js same-origin proxy, which injects
// X-Heimdall-Owner-Id and, in OIDC mode, Authorization from the HttpOnly
// session. The client sends Expected-Owner so the proxy can reject a
// cookie/React mismatch during an owner switch. Only Vitest talks to MSW/Go
// directly and also sends the owner header. Production bundles keep that
// header in the test-only branch so it is tree-shaken out of the client.
export function ownerHeaders(ownerId: string): Record<string, string> {
  if (process.env.NODE_ENV === "test") {
    return { "X-Heimdall-Owner-Id": ownerId, [EXPECTED_OWNER_HEADER]: ownerId };
  }
  return { [EXPECTED_OWNER_HEADER]: ownerId };
}

function query(params: Record<string, string | number | undefined>): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== "") search.set(key, String(value));
  }
  const text = search.toString();
  return text ? `?${text}` : "";
}

async function readErrorBody(response: Response) {
  try {
    const parsed = apiErrorBodySchema.safeParse(await response.json());
    return parsed.success ? parsed.data : null;
  } catch {
    return null;
  }
}

interface RequestOptions {
  method?: "GET" | "POST" | "PATCH" | "DELETE";
  body?: unknown;
  ifMatch?: number;
  signal?: AbortSignal;
}

export function createApiClient(ownerId: string, fetchImpl: typeof fetch = (...args) => fetch(...args)) {
  async function send(path: string, options: RequestOptions): Promise<Response> {
    const headers: Record<string, string> = { Accept: "application/json", ...ownerHeaders(ownerId) };
    if (options.body !== undefined) headers["Content-Type"] = "application/json";
    if (options.ifMatch !== undefined) headers["If-Match"] = String(options.ifMatch);

    const timeout = AbortSignal.timeout(REQUEST_TIMEOUT_MS);
    const signal = options.signal ? AbortSignal.any([options.signal, timeout]) : timeout;

    let response: Response;
    try {
      response = await fetchImpl(`${API_BASE}${path}`, {
        method: options.method ?? "GET",
        headers,
        body: options.body === undefined ? undefined : JSON.stringify(options.body),
        signal,
        cache: "no-store",
        credentials: "same-origin",
      });
    } catch (err) {
      if (options.signal?.aborted) throw err;
      if (timeout.aborted) {
        throw new ApiRequestError({ kind: "network", message: "The Heimdall API did not respond in time." });
      }
      throw new ApiRequestError({ kind: "network", message: "Could not reach the Heimdall API." });
    }
    if (!response.ok) {
      throw new ApiRequestError(fromResponse(response.status, await readErrorBody(response)));
    }
    return response;
  }

  async function request<S extends z.ZodType>(schema: S, path: string, options: RequestOptions = {}): Promise<z.infer<S>> {
    const response = await send(path, options);
    let json: unknown;
    try {
      json = await response.json();
    } catch {
      throw new ApiRequestError({ kind: "contract", message: "The API returned a non-JSON response." });
    }
    const parsed = schema.safeParse(json);
    if (!parsed.success) {
      throw new ApiRequestError({ kind: "contract", message: "The API response did not match the expected contract." });
    }
    return parsed.data;
  }

  const enc = encodeURIComponent;
  const owned = (value: { ownerId: string }) => value.ownerId === ownerId;
  const agent = agentSchema.refine(owned);
  const monitor = monitorSchema.refine(owned);

  return {
    ownerId,
    memberships: (signal?: AbortSignal) => request(membershipSchema, "/me", { signal }),
    listAgents: (p: PageParams = {}, signal?: AbortSignal) =>
      request(
        agentListSchema.refine((page) => page.items.every(owned)),
        `/agents${query({ limit: p.limit, cursor: p.cursor })}`,
        { signal },
      ),
    getAgent: (id: string, signal?: AbortSignal) =>
      request(agent.refine((a) => a.id === id), `/agents/${enc(id)}`, { signal }),
    createAgent: (name: string) => request(agent, "/agents", { method: "POST", body: { name } }),
    // Enrollment material is one-shot: callers must keep it out of React Query caches and logs.
    createEnrollment: (id: string) =>
      request(enrollmentSchema, `/agents/${enc(id)}/enrollments`, { method: "POST", body: {} }),
    revokeAgent: (id: string) =>
      request(agent.refine((a) => a.id === id), `/agents/${enc(id)}/revoke`, { method: "POST", body: {} }),
    listMonitors: (p: PageParams, signal?: AbortSignal) =>
      request(
        monitorListSchema.refine((page) => page.items.every(owned)),
        `/monitors${query({ limit: p.limit, cursor: p.cursor })}`,
        { signal },
      ),
    getMonitor: (id: string, signal?: AbortSignal) => request(monitor, `/monitors/${enc(id)}`, { signal }),
    createMonitor: (input: MonitorInput) => request(monitor, "/monitors", { method: "POST", body: input }),
    patchMonitor: (id: string, version: number, patch: MonitorPatch) =>
      request(monitor, `/monitors/${enc(id)}`, { method: "PATCH", body: patch, ifMatch: version }),
    deleteMonitor: async (id: string, version: number) => {
      await send(`/monitors/${enc(id)}`, { method: "DELETE", ifMatch: version });
    },
    listChecks: (id: string, r: CheckRange, signal?: AbortSignal) =>
      request(
        checkListSchema,
        `/monitors/${enc(id)}/checks${query({ limit: r.limit, cursor: r.cursor, from: r.from, to: r.to, locationId: r.locationId })}`,
        { signal },
      ),
    getSummary: (id: string, window: TimeWindow, signal?: AbortSignal) =>
      request(monitorSummarySchema, `/monitors/${enc(id)}/summary${query({ window })}`, { signal }),
    getOverview: (p: PageParams & { window: TimeWindow }, signal?: AbortSignal) =>
      request(
        overviewSchema.refine((page) => page.monitors.every((row) => owned(row.monitor))),
        `/overview${query({ window: p.window, limit: p.limit, cursor: p.cursor })}`,
        { signal },
      ),
    listMonitorIncidents: (id: string, window: TimeWindow, signal?: AbortSignal) =>
      request(monitorIncidentListSchema, `/monitors/${enc(id)}/incidents${query({ window, limit: 100 })}`, { signal }),
    listIncidents: (p: PageParams & { status: IncidentStatusFilter }, signal?: AbortSignal) =>
      request(incidentListSchema, `/incidents${query({ status: p.status, limit: p.limit, cursor: p.cursor })}`, {
        signal,
      }),
    getIncident: (id: string, signal?: AbortSignal) => request(incidentDetailSchema, `/incidents/${enc(id)}`, { signal }),
    listSecrets: (signal?: AbortSignal) => request(secretListSchema, "/secrets", { signal }),
    createSecret: (name: string, value: string) => request(secretSchema, "/secrets", { method: "POST", body: { name, value } }),
    deleteSecret: async (id: string, version: number) => {
      await send(`/secrets/${enc(id)}`, { method: "DELETE", ifMatch: version });
    },
  };
}

export type ApiClient = ReturnType<typeof createApiClient>;
