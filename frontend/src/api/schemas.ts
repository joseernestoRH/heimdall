import { z } from "zod";

// Runtime schemas for every API response the console consumes. They mirror
// docs/api/openapi.yaml; responses are validated at the network boundary so
// a contract drift surfaces as a typed error instead of a wrong chart.

const timestamp = z.iso.datetime({ offset: true });

export const timeWindowSchema = z.enum(["1h", "24h", "7d"]);
export type TimeWindow = z.infer<typeof timeWindowSchema>;

export const monitorStatusSchema = z.enum(["pending", "paused", "healthy", "unhealthy", "unknown"]);
export type MonitorStatus = z.infer<typeof monitorStatusSchema>;

export const statusResolutionSchema = z.enum(["resolved", "no_eligible_checks", "incomplete"]);
export type StatusResolution = z.infer<typeof statusResolutionSchema>;

export const failureReasonSchema = z.enum([
  "dns",
  "policy_denied",
  "connect",
  "tls",
  "timeout",
  "redirect_denied",
  "response_too_large",
  "http_4xx",
  "http_5xx",
  "invalid_url",
  "canceled",
]);
export type FailureReason = z.infer<typeof failureReasonSchema>;

export const truncatedReasonSchema = z.enum([
  "sample_limit",
  "page_limit",
  "read_limit",
  "deadline",
  "non_progressing_cursor",
]);
export type TruncatedReason = z.infer<typeof truncatedReasonSchema>;

export const monitorSchema = z.object({
  id: z.string(),
  ownerId: z.string(),
  name: z.string(),
  url: z.string(),
  intervalSeconds: z.number().int(),
  timeoutSeconds: z.number().int(),
  enabled: z.boolean(),
  nextCheckAt: timestamp.optional(),
  version: z.number().int().min(1),
  createdAt: timestamp,
  updatedAt: timestamp,
});
export type Monitor = z.infer<typeof monitorSchema>;

export const monitorListSchema = z.object({
  items: z.array(monitorSchema),
  nextCursor: z.string(),
});
export type MonitorList = z.infer<typeof monitorListSchema>;

export const checkSchema = z.object({
  id: z.string(),
  monitorId: z.string(),
  scheduledAt: timestamp,
  checkedAt: timestamp,
  outcome: z.enum(["healthy", "unhealthy"]),
  statusCode: z.number().int().nullable(),
  durationMs: z.number().int(),
  failureReason: failureReasonSchema.nullable(),
});
export type Check = z.infer<typeof checkSchema>;

export const checkListSchema = z.object({
  items: z.array(checkSchema),
  nextCursor: z.string(),
});
export type CheckList = z.infer<typeof checkListSchema>;

export const windowRangeSchema = z.object({
  duration: timeWindowSchema,
  from: timestamp,
  to: timestamp,
});
export type WindowRange = z.infer<typeof windowRangeSchema>;

export const coverageSchema = z.object({
  from: timestamp,
  to: timestamp,
  complete: z.boolean(),
  retentionLimited: z.boolean(),
  truncatedReason: truncatedReasonSchema.nullable(),
  pagesRead: z.number().int().min(0),
  recordsRead: z.number().int().min(0),
});
export type Coverage = z.infer<typeof coverageSchema>;

export const sampleCountsSchema = z.object({
  eligible: z.number().int().min(0),
  healthy: z.number().int().min(0),
  unhealthy: z.number().int().min(0),
  excluded: z.number().int().min(0),
});
export type SampleCounts = z.infer<typeof sampleCountsSchema>;

export const latencyStatsSchema = z.object({
  min: z.number(),
  avg: z.number(),
  p50: z.number(),
  p95: z.number(),
  p99: z.number(),
  max: z.number(),
});
export type LatencyStats = z.infer<typeof latencyStatsSchema>;

const ratio = z.number().min(0).max(1);

export const monitorSummarySchema = z.object({
  monitorId: z.string(),
  status: monitorStatusSchema,
  statusResolution: statusResolutionSchema,
  latestCheck: checkSchema.nullable(),
  window: windowRangeSchema,
  coverage: coverageSchema,
  samples: sampleCountsSchema,
  uptimeRatio: ratio.nullable(),
  latencyMs: latencyStatsSchema.nullable(),
  truncated: z.boolean(),
  calculatedAt: timestamp,
  retentionDays: z.number().int(),
});
export type MonitorSummary = z.infer<typeof monitorSummarySchema>;

export const overviewRowSchema = z.object({
  monitor: monitorSchema,
  status: monitorStatusSchema,
  statusResolution: statusResolutionSchema,
  latestCheck: checkSchema.nullable(),
  coverage: coverageSchema,
  samples: sampleCountsSchema,
  uptimeRatio: ratio.nullable(),
  latencyMs: latencyStatsSchema.nullable(),
  truncated: z.boolean(),
  recentChecks: z.array(checkSchema),
  openIncident: z.object({ id: z.string(), openedAt: timestamp }).nullable(),
  openIncidentKnown: z.boolean(),
});
export type OverviewRow = z.infer<typeof overviewRowSchema>;

export const statusCountsSchema = z.object({
  total: z.number().int().min(0),
  healthy: z.number().int().min(0),
  unhealthy: z.number().int().min(0),
  unknown: z.number().int().min(0),
  pending: z.number().int().min(0),
  paused: z.number().int().min(0),
});
export type StatusCounts = z.infer<typeof statusCountsSchema>;

export const overviewSchema = z.object({
  window: windowRangeSchema,
  calculatedAt: timestamp,
  retentionDays: z.number().int(),
  scope: z.object({
    monitors: z.number().int().min(0),
    complete: z.boolean(),
    hasMore: z.boolean(),
    wholeFleet: z.boolean(),
    nextCursor: z.string(),
    pageLimit: z.number().int(),
    perMonitorSampleLimit: z.number().int(),
    recentLimit: z.number().int(),
    deadlineMs: z.number().int(),
  }),
  counts: statusCountsSchema,
  openIncidents: z.number().int().min(0),
  openIncidentsUnknown: z.number().int().min(0),
  openIncidentsComplete: z.boolean(),
  fleet: z.object({
    samples: sampleCountsSchema,
    uptimeRatio: ratio.nullable(),
    complete: z.boolean(),
    truncatedMonitors: z.number().int().min(0),
    retentionLimited: z.boolean(),
  }),
  monitors: z.array(overviewRowSchema),
});
export type Overview = z.infer<typeof overviewSchema>;

export const incidentStateSchema = z.enum(["open", "resolved"]);
export type IncidentState = z.infer<typeof incidentStateSchema>;

export const incidentSchema = z.object({
  id: z.string(),
  monitorId: z.string(),
  monitorName: z.string().nullable(),
  state: incidentStateSchema,
  openedAt: timestamp,
  resolvedAt: timestamp.nullable(),
  durationSeconds: z.number().nullable(),
});
export type Incident = z.infer<typeof incidentSchema>;

export const incidentListSchema = z.object({
  items: z.array(incidentSchema),
  nextCursor: z.string(),
});
export type IncidentList = z.infer<typeof incidentListSchema>;

export const deliverySchema = z.object({
  type: z.enum(["opened", "resolved"]),
  state: z.enum(["pending", "delivered", "dead_lettered"]),
  attempts: z.number().int().min(0),
  lastError: z.string().nullable(),
  nextAttemptAt: timestamp.nullable(),
  createdAt: timestamp,
  updatedAt: timestamp,
});
export type Delivery = z.infer<typeof deliverySchema>;

export const incidentDetailSchema = incidentSchema.extend({
  deliveries: z.array(deliverySchema),
});
export type IncidentDetail = z.infer<typeof incidentDetailSchema>;

export const monitorIncidentListSchema = z.object({
  monitorId: z.string(),
  window: windowRangeSchema,
  items: z.array(incidentSchema),
  complete: z.boolean(),
  nextCursor: z.string(),
});
export type MonitorIncidentList = z.infer<typeof monitorIncidentListSchema>;

export const apiErrorBodySchema = z.object({
  error: z.object({
    code: z.string(),
    message: z.string(),
    details: z.array(z.object({ field: z.string(), message: z.string() })).optional(),
  }),
});
export type ApiErrorBody = z.infer<typeof apiErrorBodySchema>;

export const incidentStatusFilterSchema = z.enum(["all", "open", "resolved"]);
export type IncidentStatusFilter = z.infer<typeof incidentStatusFilterSchema>;

export interface MonitorInput {
  name: string;
  url: string;
  intervalSeconds: number;
  timeoutSeconds: number;
}

export type MonitorPatch = Partial<MonitorInput> & { enabled?: boolean };
