"use client";

import { useId } from "react";
import { CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { ApmRed, ApmValueData } from "@/api/schemas";
import { formatUtc, formatUtcAxis } from "@/lib/format";
import { formatApmNumber, reasonLabel, type ApmUnit } from "./ApmValue";

const CHARTS = [
  { key: "rate", label: "Request rate", unit: "rate" },
  { key: "errorRatio", label: "Error ratio", unit: "ratio" },
  { key: "p95", label: "Latency p95", unit: "seconds" },
] as const satisfies readonly { key: string; label: string; unit: ApmUnit }[];

interface Point {
  at: number;
  value: number | null;
  atLeast: boolean;
  partial: string | null;
}

// A gap, not a zero, wherever the value is unknown.
const plotted = (at: number, v: ApmValueData): Point => ({
  at,
  value: v.status === "unknown" ? null : v.value,
  atLeast: v.atLeast,
  partial: v.status === "partial" ? reasonLabel(v.reason) : null,
});

function describe(point: Point, unit: ApmUnit): string {
  const text = `${point.atLeast ? "≥ " : ""}${formatApmNumber(point.value ?? 0, unit)}`;
  return point.partial === null ? text : `${text} (partial: ${point.partial})`;
}

// No line reaches a point between two unknown ones, so only a dot shows it.
const isolated = (points: Point[], i: number) => (points[i - 1]?.value ?? null) === null && (points[i + 1]?.value ?? null) === null;

// Partial and lower-bound points are drawn hollow so they differ from exact ones.
function QualityDot({ cx, cy, payload, all }: { cx?: number; cy?: number; payload?: Point; all: boolean }) {
  if (cx === undefined || cy === undefined || !payload || payload.value === null) return null;
  const qualified = payload.atLeast || payload.partial !== null;
  if (!qualified && !all) return null;
  return <circle cx={cx} cy={cy} r={3} stroke="var(--primary)" strokeWidth={1.5} fill={qualified ? "var(--card)" : "var(--primary)"} />;
}

function RedChart({ label, unit, points }: { label: string; unit: ApmUnit; points: Point[] }) {
  const titleId = useId();
  const known = points.filter((p) => p.value !== null);
  const peak = known.reduce<Point | undefined>((max, p) => (!max || (p.value ?? 0) > (max.value ?? 0) ? p : max), undefined);
  const atLeast = known.some((p) => p.atLeast);
  const partial = known.some((p) => p.partial !== null);
  const span = (points.at(-1)?.at ?? 0) - (points[0]?.at ?? 0);
  return (
    <figure aria-labelledby={titleId} className="min-w-0">
      <figcaption id={titleId} className="mb-1 text-xs font-medium">
        {label}
        <span className="ml-2 font-normal text-muted-foreground">
          {peak === undefined ? "no known values" : `peak ${atLeast ? "≥ " : ""}${formatApmNumber(peak.value ?? 0, unit)}`}
          {partial && " · some values partial"}
        </span>
      </figcaption>
      <div className="h-40">
        <ResponsiveContainer width="100%" height="100%">
          <LineChart data={points} margin={{ top: 4, right: 8, bottom: 0, left: 0 }}>
            <CartesianGrid stroke="var(--border)" strokeDasharray="3 3" vertical={false} />
            <XAxis
              dataKey="at"
              type="number"
              domain={["dataMin", "dataMax"]}
              tickFormatter={(at: number) => formatUtcAxis(at, span)}
              tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
              minTickGap={32}
            />
            <YAxis
              width={72}
              tickFormatter={(v: number) => formatApmNumber(v, unit)}
              tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
            />
            <Tooltip
              labelFormatter={(at) => formatUtc(new Date(Number(at)))}
              formatter={(_value, _name, item) => [describe(item.payload as Point, unit), label]}
              contentStyle={{ background: "var(--popover)", border: "1px solid var(--border)", fontSize: 12 }}
            />
            <Line
              type="linear"
              dataKey="value"
              stroke="var(--primary)"
              dot={({ key, cx, cy, payload, index }) => (
                <QualityDot key={key} cx={cx} cy={cy} payload={payload as Point} all={points.length < 3 || isolated(points, index)} />
              )}
              connectNulls={false}
              isAnimationActive={false}
            />
          </LineChart>
        </ResponsiveContainer>
      </div>
    </figure>
  );
}

export function RedCharts({ series }: { series: ApmRed["series"] }) {
  return (
    <div className="grid gap-4 lg:grid-cols-3">
      {CHARTS.map((chart) => (
        <RedChart
          key={chart.key}
          label={chart.label}
          unit={chart.unit}
          points={series.map((step) => plotted(Date.parse(step.at), step[chart.key]))}
        />
      ))}
    </div>
  );
}
