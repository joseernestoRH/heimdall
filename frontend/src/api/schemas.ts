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
  "tcp_refused",
  "nxdomain",
  "tls_expiry",
  "assert_failed",
  "step_failed",
  "semantic_failed",
  "agent_offline",
  "lease_expired",
  "agent_unavailable",
  "destination_denied",
  "agent_revoked",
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

export const ownerRoleSchema = z.enum(["viewer", "operator", "admin"]);
export type OwnerRole = z.infer<typeof ownerRoleSchema>;

export const membershipSchema = z.object({
  subject: z.string(),
  email: z.string().optional(),
  owners: z.array(z.object({ ownerId: z.string(), role: ownerRoleSchema })),
});
export type Membership = z.infer<typeof membershipSchema>;

export const aliasSchema = z
  .string()
  .regex(/^[A-Za-z0-9_-]{1,64}$/, "Use 1–64 letters, digits, underscores or hyphens.");

export const agentStatusSchema = z.enum(["pending_enrollment", "online", "degraded", "offline", "revoked"]);
export type AgentStatus = z.infer<typeof agentStatusSchema>;

export const agentSchema = z.object({
  id: z.string().min(1),
  ownerId: z.string().min(1),
  name: z.string(),
  status: agentStatusSchema,
  lastHeartbeatAt: timestamp.optional(),
  certificateExpiresAt: timestamp.optional(),
  capacity: z.number().int().nonnegative(),
  pending: z.number().int().nonnegative(),
  assignedMonitors: z.number().int().nonnegative(),
});
export type Agent = z.infer<typeof agentSchema>;
export const agentListSchema = z.object({ items: z.array(agentSchema), nextCursor: z.string() });
export type AgentList = z.infer<typeof agentListSchema>;
export const enrollmentSchema = z.object({ token: z.string().min(1), expiresAt: timestamp });
export type Enrollment = z.infer<typeof enrollmentSchema>;

export const monitorExecutionSchema = z.enum(["public_http", "private_agent"]);
export type MonitorExecution = z.infer<typeof monitorExecutionSchema>;

export const probeTypeSchema = z.enum(["http", "tcp", "dns", "tls_expiry", "http_assert", "multi_step"]);
export type ProbeType = z.infer<typeof probeTypeSchema>;

export const monitorLocationSchema = z.object({
  type: z.enum(["public", "agent"]),
  agentId: z.string().optional(),
  alias: z.string().optional(),
});
export type MonitorLocation = z.infer<typeof monitorLocationSchema>;

export const probeSpecSchema = z
  .object({
    type: probeTypeSchema,
    version: z.number().int().optional(),
    http: z.object({ url: z.string(), timeoutSeconds: z.number().int() }).optional(),
    tcp: z.object({ host: z.string(), port: z.number().int(), timeoutSeconds: z.number().int() }).optional(),
    dns: z
      .object({
        name: z.string(),
        qtype: z.string(),
        timeoutSeconds: z.number().int(),
        expect: z.string().optional(),
      })
      .optional(),
    tls: z
      .object({
        host: z.string(),
        port: z.number().int(),
        serverName: z.string().optional(),
        warnWithinDays: z.number().int(),
        timeoutSeconds: z.number().int(),
      })
      .optional(),
    assert: z
      .object({
        url: z.string().optional(),
        timeoutSeconds: z.number().int().optional(),
        expectStatus: z.number().int().optional(),
        headerName: z.string().optional(),
        headerValue: z.string().optional(),
        jsonPath: z.string().optional(),
        jsonEquals: z.string().optional(),
        jsonMustExist: z.boolean().optional(),
      })
      .optional(),
    steps: z
      .array(
        z.object({
          id: z.string(),
          url: z.string(),
          method: z.string().optional(),
          timeoutSeconds: z.number().int().optional(),
          secretHeader: z.string().optional(),
          assert: z
            .object({
              expectStatus: z.number().int().optional(),
              jsonPath: z.string().optional(),
              jsonEquals: z.string().optional(),
            })
            .optional(),
          extract: z.array(z.object({ name: z.string(), path: z.string() })).optional(),
        }),
      )
      .optional(),
  })
  .optional();
export type ProbeSpec = NonNullable<z.infer<typeof probeSpecSchema>>;

export const secretSchema = z.object({
  id: z.string(),
  ownerId: z.string(),
  name: z.string(),
  createdAt: timestamp,
  updatedAt: timestamp,
  version: z.number().int().min(1),
});
export type SecretMeta = z.infer<typeof secretSchema>;
export const secretListSchema = z.object({ items: z.array(secretSchema) });

export const monitorSchema = z
  .object({
    id: z.string(),
    ownerId: z.string(),
    name: z.string(),
    url: z.string().optional(),
    intervalSeconds: z.number().int(),
    timeoutSeconds: z.number().int(),
    enabled: z.boolean(),
    nextCheckAt: timestamp.optional(),
    version: z.number().int().min(1),
    createdAt: timestamp,
    updatedAt: timestamp,
    execution: monitorExecutionSchema.optional(),
    agentId: z.string().optional(),
    alias: z.string().optional(),
    probeType: probeTypeSchema.optional(),
    probe: probeSpecSchema,
    locations: z.array(monitorLocationSchema).optional(),
  })
  .superRefine((m, ctx) => {
    const execution = m.execution ?? "public_http";
    if (execution === "private_agent") {
      if (!m.agentId) {
        ctx.addIssue({ code: "custom", path: ["agentId"], message: "Private monitors require an agent." });
      }
      if (!m.alias || !/^[A-Za-z0-9_-]{1,64}$/.test(m.alias)) {
        ctx.addIssue({
          code: "custom",
          path: ["alias"],
          message: "Private monitors require a 1–64 character alias.",
        });
      }
      if (m.url !== undefined && m.url !== "") {
        ctx.addIssue({ code: "custom", path: ["url"], message: "Private monitors must not include a URL." });
      }
      return;
    }
    const probeType = m.probeType ?? "http";
    if (probeType === "http" && !m.url) {
      ctx.addIssue({ code: "custom", path: ["url"], message: "Public monitors require a URL." });
    }
  });
export type Monitor = z.infer<typeof monitorSchema>;

/** Absent execution means the legacy public HTTP path. */
export function monitorExecution(m: Pick<Monitor, "execution">): MonitorExecution {
  return m.execution === "private_agent" ? "private_agent" : "public_http";
}

export function isPrivateMonitor(m: Pick<Monitor, "execution" | "agentId" | "alias">): boolean {
  return monitorExecution(m) === "private_agent";
}

export function monitorDestination(m: Pick<Monitor, "execution" | "url" | "alias" | "agentId">): string {
  if (isPrivateMonitor(m)) {
    return m.alias && m.agentId ? `${m.alias} · agent ${m.agentId}` : (m.alias ?? m.agentId ?? "private agent");
  }
  return m.url ?? "";
}

export const monitorListSchema = z.object({
  items: z.array(monitorSchema),
  nextCursor: z.string(),
});
export type MonitorList = z.infer<typeof monitorListSchema>;

export const checkSchema = z.object({
  id: z.string(),
  monitorId: z.string(),
  locationId: z.string().optional(),
  scheduledAt: timestamp,
  checkedAt: timestamp,
  outcome: z.enum(["healthy", "unhealthy", "unknown"]),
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
  locations: z
    .array(
      z.object({
        locationId: z.string(),
        status: monitorStatusSchema,
        statusResolution: statusResolutionSchema,
        latestCheck: checkSchema.nullable(),
        coverage: coverageSchema,
        samples: sampleCountsSchema,
        uptimeRatio: ratio.nullable(),
        latencyMs: latencyStatsSchema.nullable(),
      }),
    )
    .optional(),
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
  locationId: z
    .string()
    .optional()
    .transform((value) => (value && value.trim() !== "" ? value : "public")),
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

interface MonitorSettings {
  name: string;
  intervalSeconds: number;
  timeoutSeconds: number;
}

export type MonitorInput = MonitorSettings & (
  | { execution?: "public_http"; url: string; probeType?: ProbeType; probe?: ProbeSpec; locations?: MonitorLocation[] }
  | { execution: "private_agent"; agentId: string; alias: string; locations?: MonitorLocation[] }
);
export type MonitorPatch =
  | (Partial<MonitorSettings> & { enabled?: boolean; url?: string; probeType?: ProbeType; probe?: ProbeSpec; locations?: MonitorLocation[] })
  | (Partial<MonitorSettings> & { enabled?: boolean; agentId: string; alias: string; locations?: MonitorLocation[] });

export const apmValueSchema = z.object({
  status: z.enum(["ok", "partial", "unknown"]),
  value: z.number().nullable(),
  reason: z.string(),
  atLeast: z.boolean(),
});
export type ApmValueData = z.infer<typeof apmValueSchema>;

export const apmSummarySchema = z.object({
  requests: apmValueSchema,
  errors: apmValueSchema,
  rate: apmValueSchema,
  errorRatio: apmValueSchema,
  p50: apmValueSchema,
  p95: apmValueSchema,
  p99: apmValueSchema,
});
export type ApmSummary = z.infer<typeof apmSummarySchema>;

export const apmServiceSchema = z.object({ namespace: z.string(), name: z.string(), environment: z.string() });
export type ApmService = z.infer<typeof apmServiceSchema>;

const apmRange = { from: timestamp, to: timestamp, lastSampleAt: timestamp.optional() };

export const apmServicesSchema = z.object({
  ...apmRange,
  unidentifiedRecords: z.number().int().nonnegative(),
  items: z.array(apmServiceSchema.extend({ summary: apmSummarySchema })),
  nextCursor: z.string().optional(),
});
export type ApmServices = z.infer<typeof apmServicesSchema>;

export const apmEndpointsSchema = z.object({
  ...apmRange,
  service: apmServiceSchema,
  items: z.array(z.object({ protocol: z.string(), method: z.string(), route: z.string(), summary: apmSummarySchema })),
  truncated: z.boolean(),
});
export type ApmEndpoints = z.infer<typeof apmEndpointsSchema>;

export const apmRedSchema = z.object({
  ...apmRange,
  service: apmServiceSchema,
  summary: apmSummarySchema,
  series: z.array(z.object({ at: timestamp, rate: apmValueSchema, errorRatio: apmValueSchema, p95: apmValueSchema })),
});
export type ApmRed = z.infer<typeof apmRedSchema>;

export const apmSpanStatusSchema = z.enum(["ok", "error", "unset"]);
export type ApmSpanStatus = z.infer<typeof apmSpanStatusSchema>;

export const apmSamplesSchema = z.object({
  ...apmRange,
  service: apmServiceSchema,
  items: z.array(
    z.object({
      traceId: z.string().min(1),
      spanId: z.string(),
      name: z.string(),
      status: apmSpanStatusSchema,
      startedAt: timestamp,
      duration: apmValueSchema,
    }),
  ),
});
export type ApmSamples = z.infer<typeof apmSamplesSchema>;

export const apmParentStatusSchema = z.enum(["root", "resolved", "missing", "cycle"]);
export type ApmParentStatus = z.infer<typeof apmParentStatusSchema>;

export const apmTraceSchema = z.object({
  traceId: z.string().min(1),
  spans: z.array(
    z.object({
      spanId: z.string(),
      parentSpanId: z.string(),
      service: z.string(),
      namespace: z.string().optional().default(""),
      environment: z.string().optional().default(""),
      name: z.string(),
      kind: z.string(),
      status: apmSpanStatusSchema,
      startedAt: timestamp,
      duration: apmValueSchema,
      parentStatus: apmParentStatusSchema.optional(),
      depth: z.number().int().nonnegative().optional().default(0),
      clockSkew: z.boolean().optional().default(false),
      peerService: z.string().optional(),
      serverAddress: z.string().optional(),
    }),
  ),
  truncated: z.boolean(),
  roots: z.array(z.string()).optional().default([]),
  incomplete: z.boolean().optional().default(false),
  reasons: z.array(z.string()).optional().default([]),
  coverage: z.literal("unknown").optional().default("unknown"),
  nextCursor: z.string().optional(),
});
export type ApmTrace = z.infer<typeof apmTraceSchema>;

export const apmTraceSearchSchema = z.object({
  from: timestamp,
  to: timestamp,
  coverage: z.literal("unknown"),
  items: z.array(
    z.object({
      traceId: z.string().min(1),
      startedAt: timestamp,
      duration: apmValueSchema,
      status: apmSpanStatusSchema,
      spanCount: z.number().int().nonnegative(),
      serviceCount: z.number().int().nonnegative(),
      incomplete: z.boolean(),
    }),
  ),
  nextCursor: z.string().optional(),
});
export type ApmTraceSearch = z.infer<typeof apmTraceSearchSchema>;

export const apmServiceMapSchema = z.object({
  from: timestamp,
  to: timestamp,
  coverage: z.literal("unknown"),
  nodes: z.array(apmServiceSchema),
  edges: z.array(z.object({ from: apmServiceSchema, to: apmServiceSchema, observations: z.number().int().positive() })),
  truncated: z.boolean(),
  incomplete: z.boolean(),
});
export type ApmServiceMap = z.infer<typeof apmServiceMapSchema>;

export const apmRuntimeSchema = z.object({
  ...apmRange,
  service: apmServiceSchema,
  series: z.array(
    z.object({
      id: z.string(),
      name: z.string(),
      latest: z.object({ at: timestamp, value: z.number() }),
      min: z.number(),
      max: z.number(),
      unit: z.string(),
      type: z.enum(["gauge", "sum"]),
      temporality: z.string(),
      monotonic: z.boolean(),
      instance: z.string(),
      labels: z.record(z.string(), z.string()),
      points: z.array(z.object({ at: timestamp, value: z.number() })),
    }),
  ),
  truncated: z.boolean(),
});
export type ApmRuntime = z.infer<typeof apmRuntimeSchema>;

export const apmExceptionsSchema = z.object({
  ...apmRange,
  service: apmServiceSchema,
  items: z.array(
    z.object({
      type: z.string(),
      message: z.string(),
      stackTrace: z.string(),
      count: z.number().int(),
      lastSeenAt: timestamp,
      traceId: z.string().min(1),
      spanId: z.string(),
    }),
  ),
  truncated: z.boolean(),
});
export type ApmExceptions = z.infer<typeof apmExceptionsSchema>;

export const apmDatabaseSchema = z.object({
  ...apmRange,
  service: apmServiceSchema,
  items: z.array(
    z.object({
      system: z.string(),
      operation: z.string(),
      statement: z.string(),
      count: z.number().int(),
      errors: z.number().int(),
      averageDuration: apmValueSchema,
      maxDuration: apmValueSchema,
      traceId: z.string().min(1),
      spanId: z.string(),
    }),
  ),
  truncated: z.boolean(),
});
export type ApmDatabase = z.infer<typeof apmDatabaseSchema>;

// Infrastructure (T015).
export const infraKindSchema = z.enum(["host", "node", "workload", "pod", "container"]);
export type InfraKind = z.infer<typeof infraKindSchema>;

export const infraUnitSchema = z.enum(["cores", "bytes", "bytes_per_second", "per_second", "ratio", "count", "threads", "state"]);
export type InfraUnit = z.infer<typeof infraUnitSchema>;

const infraStatusSchema = z.enum(["ok", "partial", "stale", "unknown"]);
// A missing value is never a number, and a present one is never null.
const infraConsistent = (m: { status: string; value: number | null }) =>
  (m.status === "ok" || m.status === "partial") === (m.value !== null);

export const infraMeasureSchema = z
  .object({
    status: infraStatusSchema,
    value: z.number().nullable(),
    unit: infraUnitSchema,
    reason: z.string(),
    label: z.string().optional(),
    observedAt: timestamp.nullable(),
    lastValue: z.number().nullable(),
  })
  .refine(infraConsistent);
export type InfraMeasure = z.infer<typeof infraMeasureSchema>;
const infraMeasuresSchema = z.record(z.string(), infraMeasureSchema);
export type InfraMeasures = z.infer<typeof infraMeasuresSchema>;

export const infraIdSchema = z.string().regex(/^[0-9a-f]{64}$/);
export const infraResourceSchema = z.object({
  id: infraIdSchema,
  kind: infraKindSchema,
  workloadKind: z.string(),
  scope: z.string(),
  namespace: z.string(),
  name: z.string(),
});
export type InfraResource = z.infer<typeof infraResourceSchema>;

const infraFreshness = { lastSampleAt: timestamp, freshness: z.enum(["fresh", "stale"]) };

export const infraItemSchema = infraResourceSchema.extend({ ...infraFreshness, summary: infraMeasuresSchema });
export type InfraItem = z.infer<typeof infraItemSchema>;

export const infraListSchema = z.object({
  from: timestamp,
  to: timestamp,
  items: z.array(infraItemSchema),
  nextCursor: z.string().optional(),
});
export type InfraList = z.infer<typeof infraListSchema>;

export const infraPointSchema = z
  .object({ at: timestamp, status: infraStatusSchema, value: z.number().nullable(), reason: z.string() })
  .refine(infraConsistent);
export type InfraPoint = z.infer<typeof infraPointSchema>;

export const infraSeriesSchema = z.object({ metric: z.string(), unit: infraUnitSchema, points: z.array(infraPointSchema) });
export type InfraSeries = z.infer<typeof infraSeriesSchema>;

export const infraEventSchema = z.object({
  at: timestamp,
  type: z.enum(["restart", "instance_changed"]),
  resourceId: z.string(),
  instance: z.string(),
});
export type InfraEvent = z.infer<typeof infraEventSchema>;

export const infraDetailSchema = z.object({
  from: timestamp,
  to: timestamp,
  step: z.number().int().positive(),
  ...infraFreshness,
  resource: infraResourceSchema,
  parent: infraResourceSchema.nullable(),
  current: infraMeasuresSchema,
  breakdowns: z.array(z.object({ dimension: z.string(), name: z.string(), current: infraMeasuresSchema })),
  series: z.array(infraSeriesSchema),
  children: z.array(infraItemSchema),
  childrenTruncated: z.boolean(),
  events: z.array(infraEventSchema),
  eventsTruncated: z.boolean(),
});
export type InfraDetail = z.infer<typeof infraDetailSchema>;

export const logItemSchema = z.object({
  id: z.string().min(1),
  timestamp: timestamp,
  severity: z.string(),
  severityNumber: z.number().int(),
  service: z.string(),
  namespace: z.string(),
  environment: z.string(),
  body: z.string(),
  attributes: z.record(z.string(), z.string()),
  traceId: z.string(),
  spanId: z.string(),
  truncatedBody: z.boolean(),
});
export type LogItem = z.infer<typeof logItemSchema>;

export const logSearchSchema = z.object({
  items: z.array(logItemSchema),
  nextCursor: z.string().optional(),
  coverage: z.literal("unknown"),
});
export type LogSearch = z.infer<typeof logSearchSchema>;
