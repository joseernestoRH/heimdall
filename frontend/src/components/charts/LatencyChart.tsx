"use client";
import { Siren } from "lucide-react";
import { useId, useMemo, useState } from "react";
import {
  CartesianGrid,
  ComposedChart,
  Line,
  ReferenceArea,
  ResponsiveContainer,
  Scatter,
  Tooltip,
  XAxis,
  YAxis,
  type TooltipContentProps,
} from "recharts";
import { Button } from "@/components/ui/button";
import { failureLabel, formatCount, formatDuration, formatMs, formatUtc, formatUtcAxis, formatUtcCompact } from "@/lib/format";
import type { IncidentInterval, LatencyPoint, LatencySeries } from "./adapters";

interface LatencyChartProps {
  series: LatencySeries;
  from: number;
  to: number;
  incidents?: IncidentInterval[];
  onIncidentSelect?: (incidentId: string) => void;
  height?: number;
  /** Short caption describing where the data came from and its limits. */
  sourceNote?: string;
  /** Checks before this time were not loaded; the range is shaded, not empty. */
  notLoadedBefore?: number;
}

function ticks(from: number, to: number, count = 6): number[] {
  const step = (to - from) / (count - 1);
  return Array.from({ length: count }, (_, i) => Math.round(from + i * step));
}

function FailureMarker(props: { cx?: number; cy?: number }) {
  const { cx, cy } = props;
  if (cx === undefined || cy === undefined) return null;
  const s = 4;
  return (
    <g>
      <circle cx={cx} cy={cy} r={s + 2} fill="var(--card)" />
      <path
        d={`M${cx - s} ${cy - s} L${cx + s} ${cy + s} M${cx + s} ${cy - s} L${cx - s} ${cy + s}`}
        stroke="var(--status-unhealthy)"
        strokeWidth={2.25}
        strokeLinecap="round"
      />
    </g>
  );
}

function ChartTooltip({ active, payload }: TooltipContentProps) {
  if (!active || !payload?.length) return null;
  const p = payload[0]?.payload as LatencyPoint | undefined;
  if (!p) return null;
  if (p.checks === 0) {
    return (
      <div className="rounded-md border bg-popover px-3 py-2 text-xs text-popover-foreground shadow-md">
        <div className="font-mono tabular">{formatUtc(new Date(p.t))}</div>
        <div className="mt-1 text-muted-foreground">No checks recorded (gap)</div>
      </div>
    );
  }
  return (
    <div className="min-w-48 rounded-md border bg-popover px-3 py-2 text-xs text-popover-foreground shadow-md">
      <div className="font-mono tabular">{formatUtc(new Date(p.t))}</div>
      <dl className="mt-1.5 grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
        {p.latency !== null && (
          <>
            <dt className="text-muted-foreground">Latency</dt>
            <dd className="text-right font-mono tabular">{formatMs(p.latency)}</dd>
          </>
        )}
        {p.failure !== null && (
          <>
            <dt className="text-unhealthy-fg">Failed after</dt>
            <dd className="text-right font-mono tabular">{formatMs(p.failure)}</dd>
            <dt className="text-muted-foreground">Reason</dt>
            <dd className="text-right">
              {failureLabel((p.failureReason ?? null) as Parameters<typeof failureLabel>[0])}
              {p.statusCode ? ` (${p.statusCode})` : ""}
            </dd>
          </>
        )}
        {p.checks > 1 && (
          <>
            <dt className="text-muted-foreground">Checks in bucket</dt>
            <dd className="text-right font-mono tabular">{formatCount(p.checks)}</dd>
          </>
        )}
        {p.failureCount > 1 && (
          <>
            <dt className="text-muted-foreground">Failures</dt>
            <dd className="text-right font-mono tabular">{p.failureCount}</dd>
          </>
        )}
        {p.canceledCount > 0 && (
          <>
            <dt className="text-muted-foreground">Canceled</dt>
            <dd className="text-right font-mono tabular">{p.canceledCount}</dd>
          </>
        )}
      </dl>
    </div>
  );
}

export function LatencyChart({
  series,
  from,
  to,
  incidents = [],
  onIncidentSelect,
  height = 260,
  sourceNote,
  notLoadedBefore,
}: LatencyChartProps) {
  const hasUnloaded = notLoadedBefore !== undefined && notLoadedBefore > from;
  const [showTable, setShowTable] = useState(false);
  const tableId = useId();
  const span = to - from;
  const healthyLatencies = useMemo(
    () => series.points.flatMap((p) => (p.latency === null ? [] : [p.latency])),
    [series.points],
  );
  // Scatter gets only real failures: Recharts would place null values on
  // the chart edge, which would read as fabricated markers.
  const failurePoints = useMemo(() => series.points.filter((p) => p.failure !== null), [series.points]);

  const summary =
    series.rawChecks === 0
      ? `No checks between ${formatUtcCompact(new Date(from).toISOString())} and ${formatUtcCompact(new Date(to).toISOString())}.`
      : `${formatCount(series.rawChecks)} checks from ${formatUtcCompact(new Date(from).toISOString())} to ${formatUtcCompact(
          new Date(to).toISOString(),
        )}: ${formatCount(series.healthy)} healthy${
          healthyLatencies.length ? ` (${formatMs(Math.min(...healthyLatencies))} to ${formatMs(Math.max(...healthyLatencies))})` : ""
        }, ${formatCount(series.failed)} failed, ${formatCount(series.canceled)} canceled, ${series.gaps} gap${series.gaps === 1 ? "" : "s"}${
          incidents.length ? `, ${incidents.length} incident${incidents.length === 1 ? "" : "s"}` : ""
        }.`;

  return (
    <figure className="space-y-3">
      <div style={{ height }} aria-hidden className="relative -ml-2">
        {series.healthy + series.failed === 0 && (
          <div className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center">
            <span className="rounded-md border bg-card px-3 py-1.5 text-sm text-muted-foreground">
              {series.rawChecks === 0
                ? "No checks in this range"
                : "No measurable checks: every loaded check was canceled or unknown"}
            </span>
          </div>
        )}
        <ResponsiveContainer width="100%" height="100%">
          <ComposedChart data={series.points} margin={{ top: 8, right: 12, bottom: 0, left: 4 }}>
            <CartesianGrid stroke="var(--chart-grid)" vertical={false} />
            <XAxis
              dataKey="t"
              type="number"
              scale="time"
              domain={[from, to]}
              ticks={ticks(from, to)}
              tickFormatter={(v: number) => formatUtcAxis(v, span)}
              stroke="var(--chart-axis)"
              tick={{ fontSize: 11, fill: "var(--chart-axis)" }}
              tickLine={false}
              axisLine={{ stroke: "var(--chart-grid)" }}
              allowDataOverflow
            />
            <YAxis
              width={60}
              domain={[0, "auto"]}
              allowDecimals={false}
              tickFormatter={(v: number) => v.toLocaleString("en-US")}
              stroke="var(--chart-axis)"
              tick={{ fontSize: 11, fill: "var(--chart-axis)" }}
              tickLine={false}
              axisLine={false}
              label={{
                value: "Latency (ms)",
                angle: -90,
                position: "insideLeft",
                offset: 4,
                style: { textAnchor: "middle", fontSize: 11, fill: "var(--chart-axis)" },
              }}
            />
            {hasUnloaded && (
              <ReferenceArea
                x1={from}
                x2={notLoadedBefore}
                fill="var(--muted-foreground)"
                fillOpacity={0.08}
                ifOverflow="hidden"
                label={{ value: "Not loaded", position: "insideTop", fontSize: 11, fill: "var(--chart-axis)" }}
              />
            )}
            {incidents.map((i) => (
              <ReferenceArea
                key={i.incident.id}
                x1={i.start}
                x2={Math.max(i.end, i.start + span / 400)}
                fill="var(--status-unhealthy)"
                fillOpacity={0.14}
                stroke="var(--status-unhealthy)"
                strokeOpacity={0.4}
                ifOverflow="hidden"
                onClick={() => onIncidentSelect?.(i.incident.id)}
                style={{ cursor: onIncidentSelect ? "pointer" : undefined }}
              />
            ))}
            <Line
              dataKey="latency"
              type="linear"
              stroke="var(--chart-line)"
              strokeWidth={1.5}
              dot={series.points.length <= 60 ? { r: 2, fill: "var(--chart-line)", strokeWidth: 0 } : false}
              activeDot={{ r: 3.5 }}
              connectNulls={false}
              isAnimationActive={false}
              name="Healthy latency"
            />
            <Scatter
              data={failurePoints}
              dataKey="failure"
              shape={<FailureMarker />}
              isAnimationActive={false}
              name="Failed check"
            />
            <Tooltip content={(props) => <ChartTooltip {...props} />} cursor={{ stroke: "var(--chart-axis)", strokeDasharray: "3 3" }} />
          </ComposedChart>
        </ResponsiveContainer>
      </div>

      <figcaption className="space-y-2 text-xs text-muted-foreground">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
          <span className="inline-flex items-center gap-1.5">
            <span className="h-0.5 w-4 rounded bg-[var(--chart-line)]" aria-hidden /> Healthy check latency (ms)
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span aria-hidden className="font-bold text-unhealthy-fg">×</span> Failed check (time until failure)
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="h-3 w-4 rounded-sm bg-unhealthy/20 ring-1 ring-unhealthy/40" aria-hidden /> Incident
          </span>
          <span>Breaks in the line are intervals with no recorded checks.</span>
          {hasUnloaded && (
            <span className="inline-flex items-center gap-1.5">
              <span className="h-3 w-4 rounded-sm bg-muted-foreground/15" aria-hidden /> Not loaded (older than the
              newest checks fetched)
            </span>
          )}
        </div>
        <p>{summary}</p>
        {series.downsampled && (
          <p>
            Downsampled for display: {formatCount(series.rawChecks)} checks shown as the minimum and maximum latency per{" "}
            {formatDuration(series.bucketMs / 1000)} bucket, so spikes are kept.
          </p>
        )}
        {sourceNote && <p>{sourceNote}</p>}
      </figcaption>

      {incidents.length > 0 && onIncidentSelect && (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-xs text-muted-foreground">Incidents in range:</span>
          {incidents.map((i) => (
            <Button
              key={i.incident.id}
              size="sm"
              variant="outline"
              className="h-7 gap-1.5 px-2 text-xs"
              onClick={() => onIncidentSelect(i.incident.id)}
            >
              <Siren aria-hidden className="size-3.5 text-unhealthy-fg" />
              {formatUtcCompact(i.incident.openedAt)}
              <span className="text-muted-foreground">
                · {i.open ? "open" : formatDuration(i.incident.durationSeconds)}
              </span>
            </Button>
          ))}
        </div>
      )}

      {series.points.length > 0 && (
        <div>
          <Button
            variant="link"
            size="sm"
            className="h-auto px-0 text-xs"
            aria-expanded={showTable}
            aria-controls={tableId}
            onClick={() => setShowTable((v) => !v)}
          >
            {showTable ? "Hide data table" : "Show data table"}
          </Button>
          {showTable && (
            <div id={tableId} className="mt-2 max-h-72 overflow-auto rounded-md border">
              <table className="w-full text-xs">
                <caption className="sr-only">Latency data points (UTC)</caption>
                <thead className="sticky top-0 bg-muted text-left">
                  <tr>
                    <th scope="col" className="px-3 py-1.5 font-medium">Time (UTC)</th>
                    <th scope="col" className="px-3 py-1.5 text-right font-medium">Latency</th>
                    <th scope="col" className="px-3 py-1.5 text-right font-medium">Failed after</th>
                    <th scope="col" className="px-3 py-1.5 text-right font-medium">Checks</th>
                  </tr>
                </thead>
                <tbody className="font-mono tabular">
                  {[...series.points].reverse().map((p, idx) => (
                    <tr key={`${p.t}-${idx}`} className="border-t">
                      <td className="px-3 py-1">{formatUtc(new Date(p.t))}</td>
                      <td className="px-3 py-1 text-right">{p.checks === 0 ? "gap" : formatMs(p.latency)}</td>
                      <td className="px-3 py-1 text-right">{formatMs(p.failure)}</td>
                      <td className="px-3 py-1 text-right">{p.checks}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
    </figure>
  );
}
