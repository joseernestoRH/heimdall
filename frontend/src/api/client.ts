import type { z } from "zod";
import { ApiRequestError, fromResponse } from "./errors";
import {
  apiErrorBodySchema,
  checkListSchema,
  incidentDetailSchema,
  incidentListSchema,
  monitorIncidentListSchema,
  monitorListSchema,
  monitorSchema,
  monitorSummarySchema,
  overviewSchema,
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
}

const EXPECTED_OWNER_HEADER = "X-Heimdall-Expected-Owner";

// Browser traffic uses the Next.js same-origin proxy, which injects the
// owner header from an httpOnly cookie. The client sends Expected-Owner so
// the proxy can reject cookie/React-state mismatches (identity switch races).
// Only Vitest (NODE_ENV=test) talks to MSW/Go directly and also sends the
// real owner header. Production builds never embed the auth header name as a
// write path for secrets (AC-12).
export function ownerHeaders(ownerId: string): Record<string, string> {
  if (process.env.NODE_ENV === "test") {
    return { "X-Heimdall-Owner-Id": ownerId, [EXPECTED_OWNER_HEADER]: ownerId };
  }
  if (process.env.NODE_ENV === "development") {
    return { [EXPECTED_OWNER_HEADER]: ownerId };
  }
  return {};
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

  return {
    ownerId,
    listMonitors: (p: PageParams, signal?: AbortSignal) =>
      request(monitorListSchema, `/monitors${query({ limit: p.limit, cursor: p.cursor })}`, { signal }),
    getMonitor: (id: string, signal?: AbortSignal) => request(monitorSchema, `/monitors/${enc(id)}`, { signal }),
    createMonitor: (input: MonitorInput) => request(monitorSchema, "/monitors", { method: "POST", body: input }),
    patchMonitor: (id: string, version: number, patch: MonitorPatch) =>
      request(monitorSchema, `/monitors/${enc(id)}`, { method: "PATCH", body: patch, ifMatch: version }),
    deleteMonitor: async (id: string, version: number) => {
      await send(`/monitors/${enc(id)}`, { method: "DELETE", ifMatch: version });
    },
    listChecks: (id: string, r: CheckRange, signal?: AbortSignal) =>
      request(
        checkListSchema,
        `/monitors/${enc(id)}/checks${query({ limit: r.limit, cursor: r.cursor, from: r.from, to: r.to })}`,
        { signal },
      ),
    getSummary: (id: string, window: TimeWindow, signal?: AbortSignal) =>
      request(monitorSummarySchema, `/monitors/${enc(id)}/summary${query({ window })}`, { signal }),
    getOverview: (p: PageParams & { window: TimeWindow }, signal?: AbortSignal) =>
      request(overviewSchema, `/overview${query({ window: p.window, limit: p.limit, cursor: p.cursor })}`, { signal }),
    listMonitorIncidents: (id: string, window: TimeWindow, signal?: AbortSignal) =>
      request(monitorIncidentListSchema, `/monitors/${enc(id)}/incidents${query({ window, limit: 100 })}`, { signal }),
    listIncidents: (p: PageParams & { status: IncidentStatusFilter }, signal?: AbortSignal) =>
      request(incidentListSchema, `/incidents${query({ status: p.status, limit: p.limit, cursor: p.cursor })}`, {
        signal,
      }),
    getIncident: (id: string, signal?: AbortSignal) => request(incidentDetailSchema, `/incidents/${enc(id)}`, { signal }),
  };
}

export type ApiClient = ReturnType<typeof createApiClient>;
