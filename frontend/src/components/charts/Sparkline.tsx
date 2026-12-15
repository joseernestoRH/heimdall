"use client";
import { Line, LineChart, YAxis } from "recharts";
import type { Check } from "@/api/schemas";
import { sparklineData } from "./adapters";

/** Healthy latency of the bounded recent checks; failures render as gaps. */
export function Sparkline({ checks, width = 96, height = 28 }: { checks: Check[]; width?: number; height?: number }) {
  const data = sparklineData(checks);
  if (!data.some((d) => d.latency !== null)) {
    return <span className="text-xs text-muted-foreground">—</span>;
  }
  return (
    <LineChart width={width} height={height} data={data} margin={{ top: 2, right: 2, bottom: 2, left: 2 }} aria-hidden>
      <YAxis hide domain={["dataMin", "dataMax"]} />
      <Line
        dataKey="latency"
        type="linear"
        stroke="var(--chart-line)"
        strokeWidth={1.25}
        dot={false}
        connectNulls={false}
        isAnimationActive={false}
      />
    </LineChart>
  );
}
