import type { Check, Incident, Monitor, MonitorStatus, StatusCounts } from "@/api/schemas";
import { STATUS_ORDER } from "@/lib/status";

// Presentation adapters: they map API payloads to chart-ready data without
// computing new statistics. Missing samples stay null so charts render gaps;
// nothing is ever filled with zero or interpolated.

export interface LatencyPoint {
  /** Epoch ms of scheduledAt. */
  t: number;
  /** Healthy check latency in ms; null breaks the line (missing data). */
  latency: number | null;
  /** Duration of a failed check (time until failure); plotted as a marker. */
  failure: number | null;
  failureCount: number;
  canceledCount: number;
  /** Number of raw checks this point represents (1 unless downsampled). */
  checks: number;
  checkId?: string;
  failureReason?: string | null;
  statusCode?: number | null;
}

export interface LatencySeries {
  points: LatencyPoint[];
  rawChecks: number;
  healthy: number;
  failed: number;
  canceled: number;
  gaps: number;
  downsampled: boolean;
  bucketMs: number;
}

export interface LatencySeriesOptions {
  intervalSeconds: number;
  maxPoints?: number;
  /** A gap longer than this many intervals is rendered as missing data. */
  gapFactor?: number;
}

const DEFAULT_MAX_POINTS = 480;

function gapPoint(t: number): LatencyPoint {
  return { t, latency: null, failure: null, failureCount: 0, canceledCount: 0, checks: 0 };
}

function isExcludedCheck(c: Check): boolean {
  return c.outcome === "unknown" || c.failureReason === "canceled";
}

export function checkLocationId(c: Pick<Check, "locationId">): string {
  return c.locationId || "public";
}

export function checksForLocation(checks: readonly Check[], locationId: string): Check[] {
  return checks.filter((c) => checkLocationId(c) === locationId);
}

export function incidentLocationId(incident: Pick<Incident, "locationId">): string {
  return incident.locationId || "public";
}

export function incidentsForLocation(incidents: readonly Incident[], locationId: string): Incident[] {
  return incidents.filter((incident) => incidentLocationId(incident) === locationId);
}

export function currentLocationIds(monitor: Pick<Monitor, "locations" | "execution" | "agentId">): string[] {
  if (monitor.locations && monitor.locations.length > 0) {
    return monitor.locations.map((loc) => (loc.type === "agent" ? `agent:${loc.agentId ?? ""}` : "public"));
  }
  if (monitor.execution === "private_agent" && monitor.agentId) {
    return [`agent:${monitor.agentId}`];
  }
  return ["public"];
}

function pointFromCheck(c: Check): LatencyPoint {
  const t = Date.parse(c.scheduledAt);
  const excluded = isExcludedCheck(c);
  const healthy = c.outcome === "healthy";
  return {
    t,
    latency: healthy ? c.durationMs : null,
    failure: !healthy && !excluded ? c.durationMs : null,
    failureCount: !healthy && !excluded ? 1 : 0,
    canceledCount: excluded ? 1 : 0,
    checks: 1,
    checkId: c.id,
    failureReason: c.failureReason,
    statusCode: c.statusCode,
  };
}

/**
 * Builds a latency series from raw checks. When there are more checks than
 * maxPoints, each time bucket keeps its minimum and maximum healthy latency
 * (so spikes survive) and its slowest failure; empty buckets become gaps.
 */
export function buildLatencySeries(checks: readonly Check[], opts: LatencySeriesOptions): LatencySeries {
  const maxPoints = Math.max(8, opts.maxPoints ?? DEFAULT_MAX_POINTS);
  const gapMs = opts.intervalSeconds * 1000 * (opts.gapFactor ?? 2.5);
  const sorted = [...checks].sort((a, b) => Date.parse(a.scheduledAt) - Date.parse(b.scheduledAt));

  let healthy = 0;
  let failed = 0;
  let canceled = 0;
  for (const c of sorted) {
    if (isExcludedCheck(c)) canceled++;
    else if (c.outcome === "healthy") healthy++;
    else failed++;
  }
  const base = { rawChecks: sorted.length, healthy, failed, canceled };

  if (sorted.length <= maxPoints) {
    const points: LatencyPoint[] = [];
    let gaps = 0;
    let prev: number | null = null;
    for (const c of sorted) {
      const p = pointFromCheck(c);
      if (prev !== null && p.t - prev > gapMs) {
        points.push(gapPoint(prev + Math.round((p.t - prev) / 2)));
        gaps++;
      }
      points.push(p);
      prev = p.t;
    }
    return { ...base, points, gaps, downsampled: false, bucketMs: 0 };
  }

  const oldest = sorted[0];
  const newest = sorted.at(-1);
  if (!oldest || !newest) return { ...base, points: [], gaps: 0, downsampled: false, bucketMs: 0 };
  const first = Date.parse(oldest.scheduledAt);
  const last = Date.parse(newest.scheduledAt);
  const bucketCount = Math.floor(maxPoints / 2);
  const bucketMs = Math.max(1, Math.ceil((last - first + 1) / bucketCount));

  interface Bucket {
    min?: Check;
    max?: Check;
    worstFailure?: Check;
    failures: number;
    canceled: number;
    checks: number;
  }
  const buckets: Bucket[] = Array.from({ length: bucketCount }, () => ({ failures: 0, canceled: 0, checks: 0 }));
  for (const c of sorted) {
    const idx = Math.min(bucketCount - 1, Math.floor((Date.parse(c.scheduledAt) - first) / bucketMs));
    const b = buckets[idx];
    if (!b) continue;
    b.checks++;
    if (isExcludedCheck(c)) {
      b.canceled++;
    } else if (c.outcome === "healthy") {
      if (!b.min || c.durationMs < b.min.durationMs) b.min = c;
      if (!b.max || c.durationMs > b.max.durationMs) b.max = c;
    } else {
      b.failures++;
      if (!b.worstFailure || c.durationMs > b.worstFailure.durationMs) b.worstFailure = c;
    }
  }

  const points: LatencyPoint[] = [];
  let gaps = 0;
  let lastWasGap = false;
  buckets.forEach((b, i) => {
    const start = first + i * bucketMs;
    if (b.checks === 0) {
      // Only a bucket wider than the expected gap can be truly missing data.
      if (bucketMs > gapMs && !lastWasGap) {
        points.push(gapPoint(start + bucketMs / 2));
        gaps++;
        lastWasGap = true;
      }
      return;
    }
    lastWasGap = false;
    const unique: Check[] = [];
    if (b.min) unique.push(b.min);
    if (b.max && b.max.id !== b.min?.id) unique.push(b.max);
    unique.sort((x, y) => Date.parse(x.scheduledAt) - Date.parse(y.scheduledAt));
    const share = (n: number) => (unique.length ? Math.round(n / unique.length) : n);
    if (unique.length === 0) {
      const t = b.worstFailure ? Date.parse(b.worstFailure.scheduledAt) : start;
      points.push({
        t,
        latency: null,
        failure: b.worstFailure?.durationMs ?? null,
        failureCount: b.failures,
        canceledCount: b.canceled,
        checks: b.checks,
        failureReason: b.worstFailure?.failureReason ?? null,
      });
      return;
    }
    unique.forEach((c, j) => {
      points.push({
        t: Date.parse(c.scheduledAt),
        latency: c.durationMs,
        failure: j === 0 && b.worstFailure ? b.worstFailure.durationMs : null,
        failureCount: j === 0 ? b.failures : 0,
        canceledCount: j === 0 ? b.canceled : 0,
        checks: j === 0 ? b.checks - share(b.checks) * (unique.length - 1) : share(b.checks),
        failureReason: j === 0 ? (b.worstFailure?.failureReason ?? null) : null,
      });
    });
  });

  return { ...base, points, gaps, downsampled: true, bucketMs };
}

export interface DistributionSlice {
  status: MonitorStatus;
  count: number;
  share: number;
}

export function healthDistribution(counts: StatusCounts): DistributionSlice[] {
  return STATUS_ORDER.map((status) => ({
    status,
    count: counts[status],
    share: counts.total > 0 ? counts[status] / counts.total : 0,
  }));
}

export type CellOutcome = "healthy" | "unhealthy" | "canceled" | "unknown";

export interface CheckCell {
  id: string;
  t: number;
  outcome: CellOutcome;
  durationMs: number;
  statusCode: number | null;
  failureReason: Check["failureReason"];
}

function cellOutcome(c: Check): CellOutcome {
  if (c.outcome === "unknown") return "unknown";
  if (c.failureReason === "canceled") return "canceled";
  return c.outcome;
}

/** Recent checks oldest to newest. Never padded: fewer checks, fewer cells. */
export function checkCells(checks: readonly Check[]): CheckCell[] {
  return [...checks]
    .sort((a, b) => Date.parse(a.scheduledAt) - Date.parse(b.scheduledAt))
    .map((c) => ({
      id: c.id,
      t: Date.parse(c.scheduledAt),
      outcome: cellOutcome(c),
      durationMs: c.durationMs,
      statusCode: c.statusCode,
      failureReason: c.failureReason,
    }));
}

export function summarizeCells(cells: readonly CheckCell[]) {
  const s = { healthy: 0, unhealthy: 0, canceled: 0, unknown: 0 };
  for (const c of cells) s[c.outcome]++;
  return s;
}

export interface IncidentInterval {
  incident: Incident;
  start: number;
  end: number;
  /** Fraction of the window, 0..1, after clamping. */
  left: number;
  width: number;
  clippedStart: boolean;
  open: boolean;
}

/** Clamps incident intervals to [from, to]; open incidents extend to now. */
export function incidentIntervals(incidents: readonly Incident[], from: number, to: number, now: number): IncidentInterval[] {
  const span = Math.max(1, to - from);
  return incidents
    .map((incident) => {
      const opened = Date.parse(incident.openedAt);
      const resolved = incident.resolvedAt ? Date.parse(incident.resolvedAt) : Math.min(now, to);
      const start = Math.max(from, opened);
      const end = Math.min(to, Math.max(resolved, start));
      return {
        incident,
        start,
        end,
        left: (start - from) / span,
        width: Math.max(0, (end - start) / span),
        clippedStart: opened < from,
        open: incident.state === "open",
      };
    })
    .filter((i) => i.end >= from && i.start <= to)
    .sort((a, b) => a.start - b.start);
}

/** Healthy latencies of recent checks, oldest first; failures are gaps. */
export function sparklineData(checks: readonly Check[]): { t: number; latency: number | null }[] {
  return checkCells(checks).map((c) => ({ t: c.t, latency: c.outcome === "healthy" ? c.durationMs : null }));
}
