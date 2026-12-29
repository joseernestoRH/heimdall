import { describe, expect, it } from "vitest";
import { infraMeasureSchema, infraPointSchema } from "@/api/schemas";
import { infraMeasure, infraPoints, infraStale, T0 } from "@/test/fixtures";
import { ageAt, axisTop, describeMeasure, formatInfra, groupMetrics, kindLabel, metricLabel, reasonLabel, segments } from "./format";

describe("formatInfra", () => {
  it.each([
    [0.25, "cores", "0.25 cores"],
    [1, "cores", "1 core"],
    [0, "cores", "0 cores"],
    [0.001, "cores", "<0.01 cores"],
    [512, "bytes", "512 B"],
    [256 * 2 ** 20, "bytes", "256 MiB"],
    [1.5 * 2 ** 30, "bytes", "1.5 GiB"],
    [2048, "bytes_per_second", "2 KiB/s"],
    [0.5, "per_second", "0.5/s"],
    [0.5, "ratio", "50%"],
    [1.25, "ratio", "125%"],
    [0.0001, "ratio", "<0.1%"],
    [3, "count", "3"],
    [1.5, "threads", "1.5 threads"],
  ] as const)("%d %s is %s", (value, unit, text) => {
    expect(formatInfra(value, unit)).toBe(text);
  });

  it("names states", () => {
    expect(formatInfra(0, "state", "not_ready")).toBe("not ready");
  });
});

describe("describeMeasure", () => {
  it("qualifies every state that is not ok", () => {
    expect(describeMeasure(infraMeasure(0, "count"), T0)).toEqual({ status: "ok", text: "0", note: "" });
    expect(describeMeasure(infraMeasure(null, "cores", { reason: "limit_not_set" }), T0)).toMatchObject({ text: "Unknown", note: "limit not set" });
    expect(describeMeasure(infraMeasure(2, "cores", { status: "partial", reason: "low_coverage" }), T0)).toMatchObject({
      text: "2 cores",
      note: "partial: low coverage",
    });
    expect(describeMeasure(infraStale(0.5, "cores"), T0)).toMatchObject({ text: "Stale", note: "no recent sample · last 0.5 cores 6m ago" });
    expect(describeMeasure(infraStale(null, "cores"), T0).note).toBe("no recent sample · 6m ago");
  });

  it("keeps unfamiliar reasons and never reports a negative age", () => {
    expect(reasonLabel("constructor")).toBe("constructor");
    expect(ageAt("2026-12-15T12:00:05Z", T0)).toBe("0s ago");
  });
});

it("labels kinds and metrics", () => {
  expect(kindLabel({ kind: "workload", workloadKind: "statefulset" })).toBe("StatefulSet");
  expect(kindLabel({ kind: "pod", workloadKind: "" })).toBe("Pod");
  expect(metricLabel("cpu.limit", "node")).toBe("Allocatable");
  expect(metricLabel("cpu.limit", "pod")).toBe("Limit");
});

it("groups metrics in a fixed order and drops none", () => {
  const m = infraMeasure(1, "count");
  const groups = groupMetrics({ "replicas.desired": m, "cpu.limit": m, "cpu.usage": m, phase: m, "new.metric": m });
  expect(groups.map((g) => [g.id, g.metrics])).toEqual([
    ["cpu", ["cpu.usage", "cpu.limit"]],
    ["replicas", ["replicas.desired"]],
    ["state", ["phase"]],
    ["other", ["new.metric"]],
  ]);
});

it("splits a series at unknown steps", () => {
  const runs = segments(infraPoints([null, 1, 0, null, 3, null]));
  expect(runs.map((r) => r.map((p) => p.value))).toEqual([[1, 0], [3]]);
  expect(segments(infraPoints([null, null]))).toEqual([]);
});

it("rejects a value that contradicts its status", () => {
  expect(infraMeasureSchema.safeParse(infraMeasure(0, "cores", { status: "unknown" })).success).toBe(false);
  expect(infraMeasureSchema.safeParse(infraMeasure(null, "cores", { status: "ok" })).success).toBe(false);
  expect(infraPointSchema.safeParse({ at: T0, status: "unknown", value: 0, reason: "no_data" }).success).toBe(false);
});

it("rounds the top of an axis", () => {
  expect(axisTop(1.5, "cores")).toBe(1.6);
  expect(axisTop(0.5, "ratio")).toBe(1);
  expect(axisTop(1.2, "ratio")).toBe(1.5);
  expect(axisTop(3, "count")).toBe(4);
  expect(axisTop(768 * 2 ** 20, "bytes")).toBe(800 * 2 ** 20);
  expect(axisTop(0, "cores")).toBe(1);
});
