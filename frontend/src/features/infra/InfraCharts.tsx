"use client";

import { useId, useState, type PointerEvent } from "react";
import type { InfraDetail, InfraEvent, InfraKind, InfraSeries } from "@/api/schemas";
import { Button } from "@/components/ui/button";
import { formatUtc, formatUtcAxis } from "@/lib/format";
import { axisTop, eventLabel, formatInfra, metricLabel, reasonLabel, segments } from "./format";

const CHARTS = [
  { title: "CPU", metrics: ["cpu.usage", "cpu.request", "cpu.limit"] },
  { title: "Memory", metrics: ["memory.usage", "memory.request", "memory.limit"] },
  { title: "Utilization", metrics: ["cpu.utilization", "memory.utilization"] },
  { title: "Replicas", metrics: ["replicas.available", "replicas.desired"] },
  { title: "Load average (1 min)", metrics: ["load.1m"] },
  { title: "Network", metrics: ["network.receive", "network.transmit"] },
];

const style = (i: number): { color: string; dash?: string } =>
  i === 0 ? { color: "var(--primary)" } : i === 1 ? { color: "var(--muted-foreground)", dash: "2 3" } : { color: "var(--status-unhealthy)", dash: "6 3" };

const W = 560;
const H = 170;
const L = 78;
const R = 10;
const T = 18;
const B = 22;

function lineLabel(metric: string, kind: InfraKind): string {
  if (metric === "cpu.utilization") return "CPU";
  if (metric === "memory.utilization") return "Memory";
  if (metric === "load.1m") return "Load";
  return metricLabel(metric, kind);
}

function Chart({
  title,
  lines,
  lead,
  kind,
  from,
  to,
  events,
}: {
  title: string;
  lines: { index: number; series: InfraSeries }[];
  lead: InfraSeries;
  kind: InfraKind;
  from: number;
  to: number;
  events: InfraEvent[];
}) {
  const id = useId();
  const [hover, setHover] = useState<number | null>(null);
  const unit = lead.unit;
  const drawn = lines.map((l) => ({ ...l, runs: segments(l.series.points) }));
  const all = drawn.flatMap((l) => l.runs.flat());
  const peak = Math.max(0, ...all.map((p) => p.value));
  const top = axisTop(unit === "ratio" ? peak : peak * 1.05, unit);
  const x = (at: number) => L + ((Math.min(to, Math.max(from, at)) - from) / (to - from)) * (W - L - R);
  const y = (v: number) => H - B - (v / top) * (H - T - B);
  const steps = lead.points;
  const visible = steps.filter((p) => Date.parse(p.at) > from);
  const gaps = visible.filter((p) => p.value === null).length;
  const partial = all.some((p) => p.partial !== null);

  const move = (e: PointerEvent<SVGSVGElement>) => {
    const box = e.currentTarget.getBoundingClientRect();
    const at = from + ((((e.clientX - box.left) / box.width) * W - L) / (W - L - R)) * (to - from);
    // A point stands for the step that ends at its time.
    const i = steps.findIndex((p) => Date.parse(p.at) >= at);
    setHover(i < 0 ? null : i);
  };
  const hovered = hover === null ? undefined : steps[hover];

  return (
    <figure aria-labelledby={id} className="min-w-0 rounded-md border p-3">
      <figcaption id={id} className="text-xs font-medium">
        {title}
        <span className="ml-2 font-normal text-muted-foreground">
          {gaps > 0 && `${gaps} of ${visible.length} steps without data`}
          {gaps > 0 && partial && " · "}
          {partial && "some values partial"}
        </span>
      </figcaption>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        className="mt-1 w-full"
        role="img"
        aria-label={`${title} chart, highest value ${formatInfra(peak, unit)}`}
        onPointerMove={move}
        onPointerLeave={() => setHover(null)}
      >
        {[0, 0.5, 1].map((f) => (
          <g key={f}>
            <line x1={L} x2={W - R} y1={y(top * f)} y2={y(top * f)} stroke="var(--border)" strokeDasharray="3 3" />
            <text x={L - 6} y={y(top * f) + 4} textAnchor="end" fontSize={11} fill="var(--muted-foreground)">
              {formatInfra(top * f, unit)}
            </text>
          </g>
        ))}
        {[0, 0.5, 1].map((f) => (
          <text
            key={f}
            x={x(from + f * (to - from))}
            y={H - 6}
            textAnchor={f === 0 ? "start" : f === 1 ? "end" : "middle"}
            fontSize={11}
            fill="var(--muted-foreground)"
          >
            {formatUtcAxis(from + f * (to - from), to - from)}
          </text>
        ))}
        {events.map((e, i) => {
          const at = x(Date.parse(e.at));
          return (
            <g key={i} data-event={e.type}>
              <title>{`${eventLabel(e)} at ${formatUtc(e.at)}`}</title>
              <line x1={at} x2={at} y1={T - 4} y2={H - B} stroke="var(--status-unknown-fg)" strokeWidth={1.5} />
              <text x={at} y={T - 5} textAnchor="middle" fontSize={10} fontWeight={600} fill="var(--status-unknown-fg)">
                {e.type === "restart" ? "R" : "I"}
              </text>
            </g>
          );
        })}
        {[...drawn].reverse().map((l) => {
          const s = style(l.index);
          return (
            <g key={l.series.metric} data-series={l.series.metric}>
              {l.runs.map((run, n) => (
                <g key={n} data-segment="">
                  {run.length === 1 ? (
                    run.map((p) => <circle key={p.at} cx={x(p.at)} cy={y(p.value)} r={2.5} fill={s.color} />)
                  ) : (
                    <polyline
                      points={run.map((p) => `${x(p.at).toFixed(1)},${y(p.value).toFixed(1)}`).join(" ")}
                      fill="none"
                      stroke={s.color}
                      strokeWidth={l.index === 0 ? 2 : 1.5}
                      strokeDasharray={s.dash}
                    />
                  )}
                  {l.index === 0 &&
                    run
                      .filter((p) => p.partial !== null)
                      .map((p) => <circle key={p.at} cx={x(p.at)} cy={y(p.value)} r={2.5} fill="var(--card)" stroke={s.color} strokeWidth={1.5} />)}
                </g>
              ))}
            </g>
          );
        })}
        {hovered && <line x1={x(Date.parse(hovered.at))} x2={x(Date.parse(hovered.at))} y1={T} y2={H - B} stroke="var(--muted-foreground)" />}
      </svg>
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        {hovered && <li>{formatUtc(hovered.at)}</li>}
        {drawn.map((l) => {
          const s = style(l.index);
          const p = hover === null ? undefined : l.series.points[hover];
          const last = l.runs.at(-1)?.at(-1);
          let text = last ? formatInfra(last.value, unit) : "";
          if (p) {
            text = p.value === null ? `Unknown · ${reasonLabel(p.reason)}` : formatInfra(p.value, unit);
            if (p.status === "partial") text += ` (partial: ${reasonLabel(p.reason)})`;
          }
          return (
            <li key={l.series.metric} className="flex items-center gap-1.5">
              <svg width="16" height="4" aria-hidden>
                <line x1="0" x2="16" y1="2" y2="2" stroke={s.color} strokeWidth="2" strokeDasharray={s.dash} />
              </svg>
              {lineLabel(l.series.metric, kind)} <span className="tabular text-foreground">{text}</span>
            </li>
          );
        })}
        {!hovered && <li>(latest known values, times in UTC)</li>}
      </ul>
    </figure>
  );
}

export function InfraCharts({ detail }: { detail: InfraDetail }) {
  const [focused, setFocused] = useState(false);
  const byMetric = new Map(detail.series.map((s) => [s.metric, s]));
  const charts = CHARTS.flatMap((c) => {
    const lines = c.metrics.flatMap((m, index) => {
      const series = byMetric.get(m);
      return series && series.points.some((p) => p.value !== null) ? [{ index, series }] : [];
    });
    return lines[0] ? [{ title: c.title, lines, lead: lines[0].series }] : [];
  });
  if (charts.length === 0) return <p className="text-sm text-muted-foreground">No known values to chart in this window.</p>;
  const from = Date.parse(detail.from);
  const to = Date.parse(detail.to);
  const step = detail.step * 1000;
  const first = Math.min(...charts.flatMap((c) => c.lines.map((l) => Date.parse(l.series.points.find((p) => p.value !== null)?.at ?? detail.to))));
  // Keep events that precede the first point, such as the restart behind it.
  const earliest = Math.min(first, ...detail.events.map((e) => Date.parse(e.at)));
  const start = Math.max(from, earliest - step);
  const canFocus = start - from > (to - from) / 10;
  return (
    <div className="space-y-3">
      {canFocus && (
        <Button size="sm" variant="outline" onClick={() => setFocused(!focused)}>
          {focused ? "Show whole window" : "Zoom to available data"}
        </Button>
      )}
      <div className="grid gap-4 xl:grid-cols-2">
        {charts.map((c) => (
          <Chart
            key={c.title}
            title={c.title}
            lines={c.lines}
            lead={c.lead}
            kind={detail.resource.kind}
            from={focused && canFocus ? start : from}
            to={to}
            events={detail.events}
          />
        ))}
      </div>
    </div>
  );
}
