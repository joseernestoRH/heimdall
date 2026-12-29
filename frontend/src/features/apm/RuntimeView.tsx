"use client";

import type { ApmSelection } from "@/api/client";
import type { ApmRuntime, TimeWindow } from "@/api/schemas";
import { Freshness } from "@/components/states/Freshness";
import { EmptyState, ErrorState, PanelSkeleton } from "@/components/states/States";
import { formatUtc } from "@/lib/format";
import { useApmRuntime } from "./hooks";

type Series = ApmRuntime["series"][number];

const BYTES = ["B", "KiB", "MiB", "GiB", "TiB"];

/** The value in the unit the producer reported; only bytes are scaled. */
export function formatRuntimeValue(value: number, unit: string): string {
  if (unit === "By") {
    let scaled = value;
    let i = 0;
    for (; Math.abs(scaled) >= 1024 && i < BYTES.length - 1; i++) scaled /= 1024;
    return `${scaled.toFixed(i === 0 ? 0 : 1)} ${BYTES[i]}`;
  }
  const text = value.toLocaleString("en-US", { maximumFractionDigits: 4 });
  const suffix = unit === "1" ? "" : unit.replace(/[{}]/g, "");
  return suffix ? `${text} ${suffix}` : text;
}

function meaning(series: Series): string {
  if (series.type !== "sum") return "";
  if (series.temporality === "delta") return "per interval";
  return series.monotonic ? "total since start" : "";
}

export default function RuntimeView({ selection, window }: { selection: ApmSelection; window: TimeWindow }) {
  const query = useApmRuntime(selection, window);
  if (query.isPending) return <PanelSkeleton rows={6} className="p-4" label="Loading runtime metrics" />;
  if (!query.data) {
    return (
      <div className="p-4">
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      </div>
    );
  }
  const { series, truncated } = query.data;
  const freshness = (
    <div className="flex justify-end border-b px-4 py-1">
      <Freshness updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} refreshFailed={query.isRefetchError} />
    </div>
  );
  if (series.length === 0) {
    return (
      <>
        {freshness}
        <EmptyState title="Runtime unknown">No runtime metric was received for this service in this window.</EmptyState>
      </>
    );
  }
  return (
    <div className="overflow-x-auto">
      {freshness}
      <table className="w-full text-sm">
        <caption className="sr-only">Runtime metrics by instance</caption>
        <thead>
          <tr className="border-b text-left text-xs text-muted-foreground">
            <th scope="col" className="py-2 pr-3 pl-4 font-medium">Metric</th>
            <th scope="col" className="px-3 py-2 font-medium">Instance</th>
            <th scope="col" className="px-3 py-2 font-medium">Latest</th>
            <th scope="col" className="px-3 py-2 font-medium">Minimum</th>
            <th scope="col" className="py-2 pr-4 pl-3 font-medium">Maximum</th>
          </tr>
        </thead>
        <tbody>
          {series.map((item) => {
            const labels = Object.entries(item.labels)
              .map(([k, v]) => `${k}=${v}`)
              .join(", ");
            return (
              <tr key={item.id} className="border-b align-top last:border-0">
                <th scope="row" className="py-2 pr-3 pl-4 text-left font-normal">
                  <span className="font-mono text-xs">{item.name}</span>
                  {labels && <span className="block text-xs text-muted-foreground">{labels}</span>}
                </th>
                <td className="max-w-40 truncate px-3 py-2 font-mono text-xs" title={item.instance}>
                  {item.instance || "not set"}
                </td>
                <td className="px-3 py-2 whitespace-nowrap">
                  <span className="tabular">{formatRuntimeValue(item.latest.value, item.unit)}</span>
                  <span className="block text-xs text-muted-foreground">
                    {[meaning(item), formatUtc(item.latest.at)].filter(Boolean).join(" · ")}
                  </span>
                </td>
                <td className="tabular px-3 py-2 whitespace-nowrap">{formatRuntimeValue(item.min, item.unit)}</td>
                <td className="tabular py-2 pr-4 pl-3 whitespace-nowrap">{formatRuntimeValue(item.max, item.unit)}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
      {truncated && (
        <p className="border-t px-4 py-2 text-xs text-muted-foreground">Only the first {series.length} series are listed.</p>
      )}
    </div>
  );
}
