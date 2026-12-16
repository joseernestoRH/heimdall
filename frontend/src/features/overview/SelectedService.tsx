"use client";
import { ArrowRight } from "lucide-react";
import Link from "next/link";
import type { OverviewRow, TimeWindow } from "@/api/schemas";
import { CoverageBadge } from "@/components/charts/UptimeCoverage";
import { Panel } from "@/components/layout/Panel";
import { StatusBadge } from "@/components/status/StatusBadge";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { failureLabel, formatCount, formatMs, formatRatio } from "@/lib/format";
import { withWindow } from "@/lib/timeWindow";
import { MonitorLatencySeries } from "@/features/shared/SeriesPanel";

const OVERVIEW_SERIES_PAGES = 15;

function Stat({ label, value, sub }: { label: string; value: React.ReactNode; sub?: React.ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs font-medium text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 truncate font-mono text-base font-semibold tabular">{value}</dd>
      {sub && <dd className="text-[11px] text-muted-foreground">{sub}</dd>}
    </div>
  );
}

interface SelectedServiceProps {
  rows: OverviewRow[];
  selected: OverviewRow;
  onSelect: (monitorId: string) => void;
  window: TimeWindow;
  /** Explicit UTC range from the overview payload so series match server windows. */
  rangeUtc: { from: string; to: string };
}

export function SelectedService({ rows, selected, onSelect, window, rangeUtc }: SelectedServiceProps) {
  const latest = selected.latestCheck;
  return (
    <Panel
      id="selected-service"
      title="Service latency"
      description="Latency in milliseconds, UTC time axis, with incident markers. Statistics are server-computed for the selected window."
      actions={
        <div className="flex flex-wrap items-center gap-2">
          <Select value={selected.monitor.id} onValueChange={onSelect}>
            <SelectTrigger size="sm" className="w-56 max-w-[60vw]" aria-label="Selected service">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {rows.map((r) => (
                <SelectItem key={r.monitor.id} value={r.monitor.id}>
                  {r.monitor.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button asChild size="sm" variant="outline">
            <Link href={withWindow(`/monitors/${encodeURIComponent(selected.monitor.id)}`, window)}>
              Details <ArrowRight aria-hidden />
            </Link>
          </Button>
        </div>
      }
    >
      <div className="space-y-4">
        <dl className="grid grid-cols-2 gap-x-4 gap-y-3 border-b pb-4 sm:grid-cols-3 lg:grid-cols-6">
          <Stat
            label="Status"
            value={<StatusBadge status={selected.status} size="sm" />}
          />
          <Stat
            label="Latest"
            value={
              !latest ? (
                "—"
              ) : latest.outcome === "healthy" ? (
                formatMs(latest.durationMs)
              ) : latest.outcome === "unknown" ? (
                <span className="text-unknown-fg">{failureLabel(latest.failureReason)}</span>
              ) : (
                <span className="text-unhealthy-fg">{latest.statusCode ? `HTTP ${latest.statusCode}` : failureLabel(latest.failureReason)}</span>
              )
            }
          />
          <Stat label="P50" value={formatMs(selected.latencyMs?.p50)} />
          <Stat label="P95" value={formatMs(selected.latencyMs?.p95)} />
          <Stat label="P99" value={formatMs(selected.latencyMs?.p99)} />
          <Stat
            label="Observed uptime"
            value={selected.samples.eligible > 0 ? formatRatio(selected.uptimeRatio) : "Not measured"}
            sub={
              <span className="inline-flex flex-wrap items-center gap-1.5">
                n={formatCount(selected.samples.eligible)}
                <CoverageBadge coverage={selected.coverage} compact />
              </span>
            }
          />
        </dl>
        <MonitorLatencySeries
          monitor={selected.monitor}
          window={window}
          maxPages={OVERVIEW_SERIES_PAGES}
          height={240}
          rangeUtc={{ fromMs: Date.parse(rangeUtc.from), toMs: Date.parse(rangeUtc.to) }}
        />
      </div>
    </Panel>
  );
}
