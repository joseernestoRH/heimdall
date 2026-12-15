"use client";
import { Scissors, Timer } from "lucide-react";
import type { Overview } from "@/api/schemas";
import { formatCount, formatRatio } from "@/lib/format";

export function FleetUptime({ overview }: { overview: Overview }) {
  const { fleet } = overview;
  const measured = fleet.uptimeRatio !== null && fleet.samples.eligible > 0;
  const healthyPct = measured ? (fleet.samples.healthy / fleet.samples.eligible) * 100 : 0;
  const measuredMonitors = overview.monitors.filter((r) => r.samples.eligible > 0).length;
  return (
    <div className="space-y-3">
      <div>
        <div className="text-xs font-medium text-muted-foreground">Pooled observed uptime</div>
        <div className="font-mono text-3xl font-semibold tracking-tight tabular">
          {measured ? formatRatio(fleet.uptimeRatio) : "Not measured"}
        </div>
      </div>
      <div
        className="flex h-2.5 overflow-hidden rounded-full bg-muted"
        role="img"
        aria-label={
          measured
            ? `${formatCount(fleet.samples.healthy)} healthy of ${formatCount(fleet.samples.eligible)} eligible checks`
            : "No eligible checks"
        }
      >
        {measured && (
          <>
            <div className="bg-healthy" style={{ width: `${healthyPct}%` }} />
            <div className="bg-unhealthy" style={{ width: `${100 - healthyPct}%` }} />
          </>
        )}
      </div>
      <dl className="grid grid-cols-3 gap-2 text-xs">
        <div>
          <dt className="text-muted-foreground">Eligible</dt>
          <dd className="font-mono font-medium tabular">{formatCount(fleet.samples.eligible)}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">Failed</dt>
          <dd className="font-mono font-medium tabular">{formatCount(fleet.samples.unhealthy)}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">Excluded</dt>
          <dd className="font-mono font-medium tabular">{formatCount(fleet.samples.excluded)}</dd>
        </div>
      </dl>
      <p className="text-xs text-muted-foreground">
        Healthy ÷ eligible checks pooled across {measuredMonitors} of {overview.scope.monitors} monitors, each over the range it
        actually read. Percentiles are per monitor and are not combined.
      </p>
      {fleet.truncatedMonitors > 0 && (
        <p className="flex items-start gap-1.5 text-xs text-unknown-fg">
          <Scissors aria-hidden className="mt-px size-3.5 shrink-0" />
          {fleet.truncatedMonitors} monitor{fleet.truncatedMonitors === 1 ? "" : "s"} only partially covered by the read budget.
        </p>
      )}
      {fleet.retentionLimited && (
        <p className="flex items-start gap-1.5 text-xs text-muted-foreground">
          <Timer aria-hidden className="mt-px size-3.5 shrink-0" />
          The window starts before the {overview.retentionDays}-day retention horizon.
        </p>
      )}
    </div>
  );
}
