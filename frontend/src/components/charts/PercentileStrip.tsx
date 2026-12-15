"use client";
import type { LatencyStats } from "@/api/schemas";
import { formatCount, formatMs } from "@/lib/format";

interface PercentileStripProps {
  latency: LatencyStats | null;
  healthySamples: number;
}

const KEYS = [
  ["p50", "P50"],
  ["p95", "P95"],
  ["p99", "P99"],
] as const;

/**
 * Backend nearest-rank percentiles for one monitor and window. Values are
 * displayed as returned; they are never averaged or recombined.
 */
export function PercentileStrip({ latency, healthySamples }: PercentileStripProps) {
  if (!latency) {
    return (
      <div className="rounded-md border border-dashed p-4 text-sm text-muted-foreground">
        Percentiles unavailable: no healthy checks in the covered range.
      </div>
    );
  }
  const scale = Math.max(latency.max, 1);
  return (
    <div className="space-y-3">
      <dl className="grid grid-cols-3 gap-3">
        {KEYS.map(([key, label]) => (
          <div key={key} className="rounded-md bg-muted/50 px-3 py-2.5">
            <dt className="text-xs font-medium text-muted-foreground">{label}</dt>
            <dd className="mt-0.5 font-mono text-lg font-semibold tabular">{formatMs(latency[key])}</dd>
            <div className="mt-2 h-1.5 rounded-full bg-muted" aria-hidden>
              <div className="h-full rounded-full bg-[var(--chart-line)]" style={{ width: `${(latency[key] / scale) * 100}%` }} />
            </div>
          </div>
        ))}
      </dl>
      <p className="text-xs text-muted-foreground tabular">
        Min {formatMs(latency.min)} · Avg {formatMs(latency.avg)} · Max {formatMs(latency.max)} · from{" "}
        {formatCount(healthySamples)} healthy check{healthySamples === 1 ? "" : "s"} (nearest-rank; bars relative to max)
      </p>
    </div>
  );
}
