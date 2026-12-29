"use client";

import type { ApmValueData } from "@/api/schemas";
import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/states/States";
import { formatCount, formatMs } from "@/lib/format";

export type ApmUnit = "count" | "rate" | "ratio" | "seconds";

const REASONS: Record<string, string> = {
  no_data: "no data",
  no_requests: "no requests",
  missing_baseline: "missing baseline",
  incompatible_buckets: "incompatible buckets",
  unsupported_type: "unsupported metric type",
  unsupported_unit: "unsupported unit",
  invalid_points: "invalid points",
  missing_status: "missing status",
  ambiguous_series: "series cannot be told apart",
  query_too_broad: "query too broad",
};

export function reasonLabel(reason: string): string {
  return REASONS[reason] ?? reason;
}

export function formatApmNumber(value: number, unit: ApmUnit): string {
  switch (unit) {
    case "count":
      return formatCount(Math.round(value));
    case "rate":
      return `${value > 0 && value < 0.01 ? "<0.01" : value.toFixed(2)} req/s`;
    case "ratio":
      return value > 0 && value < 0.0001 ? "<0.01%" : `${(value * 100).toFixed(2)}%`;
    case "seconds":
      return formatMs(value * 1000);
  }
}

/** A value with its quality: unknown is stated as such, never drawn as zero. */
export function ApmValue({ value, unit }: { value: ApmValueData; unit: ApmUnit }) {
  if (value.status === "unknown" || value.value === null) {
    return (
      <span className="text-muted-foreground">
        Unknown{value.reason && <span className="text-xs"> · {reasonLabel(value.reason)}</span>}
      </span>
    );
  }
  return (
    <span className="tabular">
      {value.atLeast && "≥ "}
      {formatApmNumber(value.value, unit)}
      {value.status === "partial" && (
        <span className="text-xs text-unknown-fg"> · partial{value.reason && `: ${reasonLabel(value.reason)}`}</span>
      )}
    </span>
  );
}

export function UnsupportedWindow({ onSelect }: { onSelect: (window: "1h" | "24h") => void }) {
  return (
    <EmptyState
      title="APM covers at most 24 hours"
      action={
        <div className="flex gap-2">
          <Button size="sm" variant="outline" onClick={() => onSelect("1h")}>
            Show last hour
          </Button>
          <Button size="sm" variant="outline" onClick={() => onSelect("24h")}>
            Show last 24 hours
          </Button>
        </div>
      }
    >
      The 7 day window is not supported on APM pages. Pick a shorter window.
    </EmptyState>
  );
}
