import type { ApmSummary, ApmValueData, Check, Coverage, Incident, InfraDetail, InfraItem, InfraMeasure, InfraPoint, InfraUnit, LatencyStats, Monitor, Overview, OverviewRow } from "@/api/schemas";

// Test-only builders. These values exist solely inside unit tests and are
// never bundled into the application.

export const T0 = "2026-12-15T12:00:00Z";

export function monitorFixture(over: Partial<Monitor> = {}): Monitor {
  return {
    id: "m1",
    ownerId: "owner-a",
    name: "Test monitor",
    url: "https://service.test.invalid/health",
    intervalSeconds: 60,
    timeoutSeconds: 5,
    enabled: true,
    version: 1,
    createdAt: "2026-12-14T12:00:00Z",
    updatedAt: "2026-12-14T12:00:00Z",
    ...over,
  };
}

export function checkFixture(over: Partial<Check> = {}): Check {
  return {
    id: "c1",
    monitorId: "m1",
    scheduledAt: T0,
    checkedAt: T0,
    outcome: "healthy",
    statusCode: 200,
    durationMs: 120,
    failureReason: null,
    ...over,
  };
}

export function coverageFixture(over: Partial<Coverage> = {}): Coverage {
  return {
    from: "2026-12-14T12:00:00Z",
    to: T0,
    complete: true,
    retentionLimited: false,
    truncatedReason: null,
    pagesRead: 1,
    recordsRead: 10,
    ...over,
  };
}

export const latencyFixture: LatencyStats = { min: 80, avg: 120.5, p50: 110, p95: 240, p99: 410, max: 520 };

export function rowFixture(over: Partial<OverviewRow> = {}): OverviewRow {
  return {
    monitor: monitorFixture(),
    status: "healthy",
    statusResolution: "resolved",
    latestCheck: checkFixture(),
    coverage: coverageFixture(),
    samples: { eligible: 100, healthy: 99, unhealthy: 1, excluded: 0 },
    uptimeRatio: 0.99,
    latencyMs: latencyFixture,
    truncated: false,
    recentChecks: [checkFixture()],
    openIncident: null,
    openIncidentKnown: true,
    ...over,
  };
}

export function overviewFixture(rows: OverviewRow[], over: Partial<Overview> = {}): Overview {
  const counts = { total: rows.length, healthy: 0, unhealthy: 0, unknown: 0, pending: 0, paused: 0 };
  for (const r of rows) counts[r.status] += 1;
  return {
    window: { duration: "24h", from: "2026-12-14T12:00:00Z", to: T0 },
    calculatedAt: T0,
    retentionDays: 7,
    scope: {
      monitors: rows.length,
      complete: true,
      hasMore: false,
      wholeFleet: true,
      nextCursor: "",
      pageLimit: 100,
      perMonitorSampleLimit: 2000,
      recentLimit: 30,
      deadlineMs: 5000,
    },
    counts,
    openIncidents: rows.filter((r) => r.openIncident).length,
    openIncidentsUnknown: rows.filter((r) => !r.openIncidentKnown).length,
    openIncidentsComplete: rows.every((r) => r.openIncidentKnown),
    fleet: {
      samples: { eligible: 100, healthy: 99, unhealthy: 1, excluded: 0 },
      uptimeRatio: 0.99,
      complete: true,
      truncatedMonitors: 0,
      retentionLimited: false,
    },
    monitors: rows,
    ...over,
  };
}

export function incidentFixture(over: Partial<Incident> = {}): Incident {
  return {
    id: "m1:2026-12-15T10:00:00.000000000Z",
    monitorId: "m1",
    monitorName: "Test monitor",
    locationId: "public",
    state: "resolved",
    openedAt: "2026-12-15T10:00:00Z",
    resolvedAt: "2026-12-15T10:05:00Z",
    durationSeconds: 300,
    ...over,
  };
}

export function apmValue(value: number | null, over: Partial<ApmValueData> = {}): ApmValueData {
  return { status: value === null ? "unknown" : "ok", value, reason: value === null ? "no_data" : "", atLeast: false, ...over };
}

export function apmSummaryFixture(over: Partial<ApmSummary> = {}): ApmSummary {
  return {
    requests: apmValue(300),
    errors: apmValue(15),
    rate: apmValue(5),
    errorRatio: apmValue(0.05),
    p50: apmValue(0.1),
    p95: apmValue(0.45),
    p99: apmValue(0.9),
    ...over,
  };
}

export const apmRangeFixture = { from: "2026-12-15T11:00:00Z", to: T0, lastSampleAt: "2026-12-15T11:59:30Z" };

export const infraId = (c: string) => c.repeat(64);
export const infraRangeFixture = { from: "2026-12-15T11:00:00Z", to: T0 };

export function infraMeasure(value: number | null, unit: InfraUnit, over: Partial<InfraMeasure> = {}): InfraMeasure {
  return value === null
    ? { status: "unknown", value, unit, reason: "no_data", observedAt: null, lastValue: null, ...over }
    : { status: "ok", value, unit, reason: "", observedAt: "2026-12-15T11:59:30Z", lastValue: null, ...over };
}

export function infraStale(lastValue: number | null, unit: InfraUnit, over: Partial<InfraMeasure> = {}): InfraMeasure {
  return { status: "stale", value: null, unit, reason: "stale", observedAt: "2026-12-15T11:54:00Z", lastValue, ...over };
}

export function infraItemFixture(over: Partial<InfraItem> = {}): InfraItem {
  return {
    id: infraId("a"),
    kind: "workload",
    workloadKind: "deployment",
    scope: "demo",
    namespace: "shop",
    name: "web",
    lastSampleAt: "2026-12-15T11:59:30Z",
    freshness: "fresh",
    summary: {
      "cpu.usage": infraMeasure(0.75, "cores"),
      "cpu.utilization": infraMeasure(0.75, "ratio"),
      "memory.usage": infraMeasure(256 * 2 ** 20, "bytes"),
      "memory.utilization": infraMeasure(0.5, "ratio"),
      "replicas.desired": infraMeasure(3, "count"),
      "replicas.available": infraMeasure(2, "count"),
    },
    ...over,
  };
}

/** One point per minute, ending at T0. */
export function infraPoints(values: (number | null)[]): InfraPoint[] {
  return values.map((value, i) => ({
    at: new Date(Date.parse(T0) - (values.length - 1 - i) * 60_000).toISOString(),
    status: value === null ? "unknown" : "ok",
    value,
    reason: value === null ? "no_data" : "",
  }));
}

export function infraDetailFixture(over: Partial<InfraDetail> = {}): InfraDetail {
  const { summary, lastSampleAt, freshness, ...resource } = infraItemFixture();
  return {
    ...infraRangeFixture,
    step: 60,
    lastSampleAt,
    freshness,
    resource,
    parent: null,
    current: {
      ...summary,
      "cpu.request": infraMeasure(0.5, "cores"),
      "cpu.limit": infraMeasure(1, "cores"),
      "memory.request": infraMeasure(128 * 2 ** 20, "bytes"),
      "memory.limit": infraMeasure(512 * 2 ** 20, "bytes"),
      "replicas.missing": infraMeasure(1, "count"),
    },
    breakdowns: [],
    series: [{ metric: "cpu.usage", unit: "cores", points: infraPoints([0.5, 0.6, 0.75]) }],
    children: [],
    childrenTruncated: false,
    events: [],
    eventsTruncated: false,
    ...over,
  };
}
