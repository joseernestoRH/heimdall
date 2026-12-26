import { describe, expect, it } from "vitest";
import type { Check } from "@/api/schemas";
import { checkFixture, incidentFixture } from "@/test/fixtures";
import { buildLatencySeries, checkCells, checksForLocation, healthDistribution, incidentIntervals, incidentsForLocation, sparklineData } from "./adapters";

const BASE = Date.parse("2026-12-15T00:00:00Z");

function series(n: number, intervalS: number, fn?: (i: number) => Partial<Check>): Check[] {
  return Array.from({ length: n }, (_, i) => {
    const at = new Date(BASE + i * intervalS * 1000).toISOString();
    return checkFixture({ id: `c${i}`, scheduledAt: at, checkedAt: at, durationMs: 100 + (i % 7), ...fn?.(i) });
  });
}

describe("buildLatencySeries", () => {
  it("keeps raw points and never turns failures into zero latency", () => {
    const checks = series(5, 60, (i) =>
      i === 2 ? { outcome: "unhealthy", durationMs: 5000, statusCode: null, failureReason: "timeout" } : {},
    );
    const s = buildLatencySeries(checks, { intervalSeconds: 60 });
    expect(s.downsampled).toBe(false);
    expect(s.points).toHaveLength(5);
    expect(s.points[2]).toMatchObject({ latency: null, failure: 5000, failureCount: 1 });
    expect(s.points.some((p) => p.latency === 0)).toBe(false);
    expect(s).toMatchObject({ healthy: 4, failed: 1, canceled: 0 });
  });

  it("inserts a null gap for missing intervals instead of interpolating", () => {
    const checks = [...series(3, 60), ...series(3, 60).map((c, i) => {
      const at = new Date(BASE + (60 * 60 + i * 60) * 1000).toISOString();
      return { ...c, id: `late${i}`, scheduledAt: at, checkedAt: at };
    })];
    const s = buildLatencySeries(checks, { intervalSeconds: 60 });
    expect(s.gaps).toBe(1);
    const gap = s.points.find((p) => p.checks === 0);
    expect(gap?.latency).toBeNull();
    expect(gap?.failure).toBeNull();
  });

  it("excludes canceled checks from latency and failures", () => {
    const checks = series(3, 60, (i) => (i === 1 ? { outcome: "unhealthy", failureReason: "canceled", statusCode: null } : {}));
    const s = buildLatencySeries(checks, { intervalSeconds: 60 });
    expect(s.points[1]).toMatchObject({ latency: null, failure: null, canceledCount: 1 });
    expect(s.canceled).toBe(1);
  });

  it("excludes unknown agent outcomes from latency and failures", () => {
    const checks = series(2, 60, (i) =>
      i === 1
        ? { outcome: "unknown", failureReason: "agent_offline", statusCode: null, durationMs: 0 }
        : {},
    );
    const s = buildLatencySeries(checks, { intervalSeconds: 60 });
    expect(s.points[1]).toMatchObject({ latency: null, failure: null, canceledCount: 1, failureReason: "agent_offline" });
    expect(s.failed).toBe(0);
    expect(checkCells(checks)[1]?.outcome).toBe("unknown");
  });

  it("downsamples with min/max buckets and preserves spikes", () => {
    const checks = series(2000, 30, (i) => (i === 1234 ? { durationMs: 9876 } : {}));
    const s = buildLatencySeries(checks, { intervalSeconds: 30, maxPoints: 200 });
    expect(s.downsampled).toBe(true);
    expect(s.points.length).toBeLessThanOrEqual(200);
    expect(Math.max(...s.points.map((p) => p.latency ?? 0))).toBe(9876);
    expect(Math.min(...s.points.filter((p) => p.latency !== null).map((p) => p.latency!))).toBe(100);
    expect(s.points.reduce((n, p) => n + p.checks, 0)).toBe(2000);
    expect(s.rawChecks).toBe(2000);
  });

  it("keeps the worst failure of a downsampled bucket", () => {
    const checks = series(1000, 30, (i) =>
      i === 500 ? { outcome: "unhealthy", durationMs: 4321, statusCode: 503, failureReason: "http_5xx" } : {},
    );
    const s = buildLatencySeries(checks, { intervalSeconds: 30, maxPoints: 100 });
    const failures = s.points.filter((p) => p.failure !== null);
    expect(failures).toHaveLength(1);
    expect(failures[0]).toMatchObject({ failure: 4321, failureCount: 1, failureReason: "http_5xx" });
  });

  it("returns an empty series for zero checks", () => {
    const s = buildLatencySeries([], { intervalSeconds: 60 });
    expect(s.points).toEqual([]);
    expect(s.rawChecks).toBe(0);
  });

  it("never joins samples from different locations", () => {
    const publicCheck = checkFixture({ id: "pub", locationId: "public", durationMs: 40 });
    const agentCheck = checkFixture({
      id: "agt",
      locationId: "agent:agent-a",
      durationMs: 900,
      scheduledAt: new Date(BASE + 60_000).toISOString(),
      checkedAt: new Date(BASE + 60_000).toISOString(),
    });
    const publicSeries = buildLatencySeries(checksForLocation([publicCheck, agentCheck], "public"), { intervalSeconds: 60 });
    const agentSeries = buildLatencySeries(checksForLocation([publicCheck, agentCheck], "agent:agent-a"), { intervalSeconds: 60 });
    expect(publicSeries.points.map((p) => p.latency)).toEqual([40]);
    expect(agentSeries.points.map((p) => p.latency)).toEqual([900]);
  });
});

describe("healthDistribution", () => {
  it("lists all five states, including zero-count pending", () => {
    const slices = healthDistribution({ total: 4, healthy: 2, unhealthy: 1, unknown: 1, pending: 0, paused: 0 });
    expect(slices.map((s) => s.status)).toEqual(["unhealthy", "unknown", "healthy", "pending", "paused"]);
    expect(slices.find((s) => s.status === "pending")).toMatchObject({ count: 0, share: 0 });
    expect(slices.find((s) => s.status === "healthy")?.share).toBe(0.5);
  });

  it("does not divide by zero for an empty fleet", () => {
    const slices = healthDistribution({ total: 0, healthy: 0, unhealthy: 0, unknown: 0, pending: 0, paused: 0 });
    expect(slices.every((s) => s.share === 0)).toBe(true);
  });
});

describe("checkCells", () => {
  it("orders oldest first, labels canceled, and never pads", () => {
    const checks = series(3, 60, (i) => (i === 0 ? { outcome: "unhealthy", failureReason: "canceled", statusCode: null } : {})).reverse();
    const cells = checkCells(checks);
    expect(cells).toHaveLength(3);
    expect(cells[0]!.outcome).toBe("canceled");
    expect(cells[0]!.t).toBeLessThan(cells[2]!.t);
  });

  it("maps failures to gaps in sparkline data", () => {
    const data = sparklineData(series(2, 60, (i) => (i === 1 ? { outcome: "unhealthy", failureReason: "http_5xx" } : {})));
    expect(data[1]!.latency).toBeNull();
  });
});

describe("incidentIntervals", () => {
  const from = Date.parse("2026-12-15T00:00:00Z");
  const to = Date.parse("2026-12-16T00:00:00Z");

  it("clamps intervals that start before the window", () => {
    const [i] = incidentIntervals(
      [incidentFixture({ openedAt: "2026-12-14T23:00:00Z", resolvedAt: "2026-12-15T06:00:00Z" })],
      from,
      to,
      to,
    );
    expect(i).toMatchObject({ clippedStart: true, left: 0, width: 0.25 });
  });

  it("extends open incidents to now", () => {
    const now = Date.parse("2026-12-15T18:00:00Z");
    const [i] = incidentIntervals(
      [incidentFixture({ state: "open", openedAt: "2026-12-15T12:00:00Z", resolvedAt: null, durationSeconds: null })],
      from,
      to,
      now,
    );
    expect(i).toMatchObject({ open: true, left: 0.5, width: 0.25 });
  });
});

describe("incidentsForLocation", () => {
  it("keeps only the requested location and treats a missing location as public", () => {
    const items = incidentsForLocation(
      [
        incidentFixture({ id: "pub", locationId: "public" }),
        incidentFixture({ id: "legacy" }),
        incidentFixture({ id: "agent", locationId: "agent:agent-a" }),
      ],
      "public",
    );
    expect(items.map((i) => i.id)).toEqual(["pub", "legacy"]);
    expect(incidentsForLocation(items, "agent:agent-a")).toEqual([]);
  });
});
