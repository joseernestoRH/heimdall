import type { InfraEvent, InfraKind, InfraMeasure, InfraMeasures, InfraPoint, InfraResource, InfraUnit } from "@/api/schemas";
import { formatDuration } from "@/lib/format";

const REASONS = new Map(Object.entries({
  no_data: "no data",
  stale: "no recent sample",
  missing_baseline: "missing baseline",
  counter_reset: "counter reset",
  ambiguous_series: "series cannot be told apart",
  conflicting_points: "conflicting points",
  overlapping_points: "overlapping points",
  low_coverage: "low coverage",
  invalid_points: "invalid points",
  unsupported_type: "unsupported metric type",
  unsupported_unit: "unsupported unit",
  limit_not_set: "limit not set",
  request_not_set: "request not set",
  missing_members: "missing members",
  no_members: "no members",
  query_too_broad: "query too broad",
}));

export const reasonLabel = (reason: string) => REASONS.get(reason) ?? reason;

const trim = (v: number, digits: number) => v.toLocaleString("en-US", { maximumFractionDigits: digits });

/** A positive value too small for the shown digits is never printed as 0. */
function fixed(v: number, digits: number): string {
  const least = 10 ** -digits;
  return v > 0 && v < least ? `<${least}` : trim(v, digits);
}

const BYTE_UNITS = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
function bytes(v: number): string {
  let i = 0;
  while (v >= 1024 && i < BYTE_UNITS.length - 1) {
    v /= 1024;
    i++;
  }
  return `${fixed(v, i === 0 ? 0 : 1)} ${BYTE_UNITS[i]}`;
}

export function formatInfra(value: number, unit: InfraUnit, label?: string): string {
  switch (unit) {
    case "cores":
      return `${fixed(value, 2)} ${value === 1 ? "core" : "cores"}`;
    case "bytes":
      return bytes(value);
    case "bytes_per_second":
      return `${bytes(value)}/s`;
    case "per_second":
      return `${fixed(value, 2)}/s`;
    case "ratio":
      return `${fixed(value * 100, 1)}%`;
    case "count":
      return fixed(value, 1);
    case "threads":
      return `${fixed(value, 2)} threads`;
    case "state":
      return label ? label.replaceAll("_", " ") : `state ${value}`;
  }
}

/** Age of an observation at the end of the queried window. */
export function ageAt(observedAt: string, to: string): string {
  return `${formatDuration(Math.max(0, (Date.parse(to) - Date.parse(observedAt)) / 1000))} ago`;
}

export interface Described {
  status: InfraMeasure["status"];
  /** The current value, or the name of the state that replaces it. */
  text: string;
  note: string;
}

export function describeMeasure(m: InfraMeasure, to: string): Described {
  const reason = reasonLabel(m.reason);
  if (m.status === "stale") {
    const last = m.lastValue === null ? "" : `last ${formatInfra(m.lastValue, m.unit, m.label)}`;
    const age = m.observedAt === null ? "" : ageAt(m.observedAt, to);
    return { status: m.status, text: "Stale", note: [reason, [last, age].filter(Boolean).join(" ")].filter(Boolean).join(" · ") };
  }
  if (m.value === null) return { status: "unknown", text: "Unknown", note: reason };
  const text = formatInfra(m.value, m.unit, m.label);
  return { status: m.status, text, note: m.status === "partial" ? `partial: ${reason}` : "" };
}

const KINDS: Record<InfraKind, string> = { host: "Host", node: "Node", workload: "Workload", pod: "Pod", container: "Container" };
const WORKLOADS: Record<string, string> = { deployment: "Deployment", replicaset: "ReplicaSet", statefulset: "StatefulSet", daemonset: "DaemonSet" };

export function kindLabel(r: Pick<InfraResource, "kind" | "workloadKind">): string {
  return r.kind === "workload" && r.workloadKind ? (WORKLOADS[r.workloadKind] ?? r.workloadKind) : KINDS[r.kind];
}

export const scopeLabel = (kind: InfraKind) => (kind === "host" ? "Environment" : "Cluster");

export const eventLabel = (e: Pick<InfraEvent, "type">) => (e.type === "restart" ? "Restart" : "Instance changed");

/** Metrics in display order, with their names. */
const METRICS: [string, string][] = [
  ["usage", "Usage"],
  ["request", "Request"],
  ["limit", "Limit"],
  ["capacity", "Capacity"],
  ["utilization", "Utilization"],
  ["request_ratio", "Usage / request"],
  ["iowait", "I/O wait"],
  ["steal", "Steal"],
  ["1m", "1 min"],
  ["5m", "5 min"],
  ["15m", "15 min"],
  ["per_core", "Per core"],
  ["receive", "Receive"],
  ["transmit", "Transmit"],
  ["errors", "Errors"],
  ["dropped", "Dropped"],
  ["read", "Read"],
  ["write", "Write"],
  ["busy", "Busy"],
  ["desired", "Desired"],
  ["available", "Available"],
  ["missing", "Missing"],
  ["total", "Total"],
  ["increase", "In this window"],
];
const ORDER = new Map(METRICS.map(([k], i) => [k, i]));
const NAMES = new Map(METRICS);
const leaf = (metric: string) => metric.slice(metric.indexOf(".") + 1);

export function sortMetrics(metrics: string[]): string[] {
  return [...metrics].sort((a, b) => (ORDER.get(leaf(a)) ?? 99) - (ORDER.get(leaf(b)) ?? 99) || a.localeCompare(b));
}

export function metricLabel(metric: string, kind: InfraKind): string {
  if (metric === "phase") return "Phase";
  if (metric === "ready") return "Readiness";
  if (kind === "node" && leaf(metric) === "limit") return "Allocatable";
  return NAMES.get(leaf(metric)) ?? metric;
}

export const GROUPS = [
  { id: "cpu", title: "CPU" },
  { id: "memory", title: "Memory" },
  { id: "replicas", title: "Replicas" },
  { id: "state", title: "State" },
  { id: "load", title: "Load average" },
  { id: "filesystem", title: "Filesystem" },
  { id: "network", title: "Network" },
  { id: "restarts", title: "Restarts" },
  { id: "other", title: "Other" },
] as const;

export function groupMetrics(current: InfraMeasures) {
  const groupOf = (m: string) => {
    if (m === "phase" || m === "ready") return "state";
    const g = m.split(".")[0];
    return GROUPS.find((x) => x.id === g)?.id ?? "other";
  };
  return GROUPS.map((g) => ({ ...g, metrics: sortMetrics(Object.keys(current).filter((m) => groupOf(m) === g.id)) })).filter(
    (g) => g.metrics.length > 0,
  );
}

export interface Plotted {
  at: number;
  value: number;
  partial: string | null;
}

/** Runs of consecutive known points. Unknown steps end a run; they are never 0. */
export function segments(points: InfraPoint[]): Plotted[][] {
  const out: Plotted[][] = [];
  let run: Plotted[] = [];
  for (const p of points) {
    if (p.value === null || (p.status !== "ok" && p.status !== "partial")) {
      if (run.length > 0) out.push(run);
      run = [];
    } else {
      run.push({ at: Date.parse(p.at), value: p.value, partial: p.status === "partial" ? reasonLabel(p.reason) : null });
    }
  }
  if (run.length > 0) out.push(run);
  return out;
}

/** A round upper bound for a chart axis whose midpoint is round too. */
export function axisTop(peak: number, unit: InfraUnit): number {
  if (unit === "ratio") return Math.max(1, Math.ceil(peak * 2 - 1e-9) / 2);
  if (peak <= 0) return 1;
  if (unit === "count") return Math.ceil(peak / 2 - 1e-9) * 2;
  let scale = 1;
  if (unit === "bytes" || unit === "bytes_per_second") while (peak / scale >= 1024 && scale < 1024 ** 5) scale *= 1024;
  const v = peak / scale;
  const mag = 10 ** Math.floor(Math.log10(v));
  return ([1, 1.2, 1.6, 2, 2.4, 3, 4, 5, 6, 8, 10].find((m) => m * mag >= v * (1 - 1e-9)) ?? 10) * mag * scale;
}
