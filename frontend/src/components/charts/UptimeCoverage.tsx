"use client";
import { CircleAlert, CircleCheck, Scissors, Timer } from "lucide-react";
import type { Coverage, SampleCounts } from "@/api/schemas";
import { formatCount, formatRatio, formatUtcCompact, truncationLabel } from "@/lib/format";
import { cn } from "@/lib/utils";

export const LOW_SAMPLE_THRESHOLD = 20;

interface UptimeCoverageProps {
  uptimeRatio: number | null;
  samples: SampleCounts;
  coverage: Coverage;
  windowFrom: string;
  className?: string;
}

export function CoverageBadge({ coverage, compact }: { coverage: Coverage; compact?: boolean }) {
  if (coverage.truncatedReason) {
    return (
      <span
        className="inline-flex items-center gap-1 rounded-full bg-unknown/12 px-2 py-0.5 text-xs font-medium text-unknown-fg ring-1 ring-inset ring-unknown/30"
        title={`Statistics cover only ${formatUtcCompact(coverage.from)} to ${formatUtcCompact(coverage.to)}`}
      >
        <Scissors aria-hidden className="size-3" />
        {compact ? "Partial" : `Partial: ${truncationLabel(coverage.truncatedReason)}`}
      </span>
    );
  }
  if (coverage.retentionLimited) {
    return (
      <span className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground ring-1 ring-inset ring-border">
        <Timer aria-hidden className="size-3" />
        {compact ? "Retention" : "Limited by retention"}
      </span>
    );
  }
  if (compact) return null;
  return (
    <span className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground ring-1 ring-inset ring-border">
      <CircleCheck aria-hidden className="size-3" />
      Full window
    </span>
  );
}

/**
 * Observed uptime = healthy / eligible over the covered range. Missing and
 * canceled intervals are never counted, and nothing is shown as 100% when
 * nothing was measured.
 */
export function UptimeCoverage({ uptimeRatio, samples, coverage, windowFrom, className }: UptimeCoverageProps) {
  const measured = samples.eligible > 0 && uptimeRatio !== null;
  const healthyPct = measured ? (samples.healthy / samples.eligible) * 100 : 0;
  const low = measured && samples.eligible < LOW_SAMPLE_THRESHOLD;
  const partial = coverage.from !== windowFrom && (coverage.truncatedReason !== null || coverage.retentionLimited);

  return (
    <div className={cn("space-y-3", className)}>
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <div>
          <div className="text-xs font-medium text-muted-foreground">Observed uptime</div>
          <div className="font-mono text-2xl font-semibold tracking-tight tabular">
            {measured ? formatRatio(uptimeRatio) : "Not measured"}
          </div>
        </div>
        <CoverageBadge coverage={coverage} />
      </div>

      <div
        className="flex h-2.5 overflow-hidden rounded-full bg-muted"
        role="img"
        aria-label={
          measured
            ? `${formatCount(samples.healthy)} healthy and ${formatCount(samples.unhealthy)} failed of ${formatCount(samples.eligible)} eligible checks`
            : "No eligible checks"
        }
      >
        {measured && (
          <>
            <div className="h-full bg-healthy" style={{ width: `${healthyPct}%` }} />
            <div className="h-full bg-unhealthy" style={{ width: `${100 - healthyPct}%` }} />
          </>
        )}
      </div>

      <dl className="grid grid-cols-3 gap-2 text-xs">
        <div>
          <dt className="text-muted-foreground">Eligible</dt>
          <dd className="font-mono font-medium tabular">n={formatCount(samples.eligible)}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">Failed</dt>
          <dd className="font-mono font-medium tabular">{formatCount(samples.unhealthy)}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">Excluded</dt>
          <dd className="font-mono font-medium tabular" title="Canceled checks are not counted in uptime">
            {formatCount(samples.excluded)}
          </dd>
        </div>
      </dl>

      {low && (
        <p className="flex items-start gap-1.5 text-xs text-unknown-fg">
          <CircleAlert aria-hidden className="mt-px size-3.5 shrink-0" />
          Low sample count: based on only {samples.eligible} check{samples.eligible === 1 ? "" : "s"}.
        </p>
      )}
      {!measured && (
        <p className="text-xs text-muted-foreground">
          No eligible checks in the covered range{samples.excluded > 0 ? ` (${samples.excluded} canceled excluded)` : ""}. Uptime is
          not computed rather than assumed.
        </p>
      )}
      <p className="text-xs text-muted-foreground tabular">
        Covers {formatUtcCompact(coverage.from)} → {formatUtcCompact(coverage.to)}
        {partial && " (less than the selected window)"}
      </p>
    </div>
  );
}
