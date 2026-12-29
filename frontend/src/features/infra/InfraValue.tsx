"use client";

import { asApiError } from "@/api/errors";
import type { InfraMeasure } from "@/api/schemas";
import { EmptyState, ErrorState } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { describeMeasure } from "./format";

/** A measurement with its quality. Missing data is named, never shown as 0. */
export function InfraValue({ measure, to, stacked = false }: { measure: InfraMeasure | undefined; to: string; stacked?: boolean }) {
  const d = describeMeasure(
    measure ?? { status: "unknown", value: null, unit: "count", reason: "no_data", observedAt: null, lastValue: null },
    to,
  );
  const missing = d.status === "unknown" || d.status === "stale";
  return (
    <span data-status={d.status} className={cn("tabular", missing && "font-normal text-muted-foreground")}>
      <span className={cn("whitespace-nowrap", d.status === "stale" && "text-unknown-fg")}>{d.text}</span>
      {d.note && (
        <span className={cn("text-xs font-normal", d.status === "partial" && "text-unknown-fg", stacked && "block")}>
          {stacked ? d.note : ` · ${d.note}`}
        </span>
      )}
    </span>
  );
}

export function InfraError({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  if (asApiError(error).kind === "too_broad") {
    return (
      <div role="alert" className="rounded-md border border-unhealthy/40 bg-unhealthy/8 p-4 text-sm">
        <p className="font-medium">Query too broad</p>
        <p className="mt-1 text-muted-foreground">This selection holds too much data to compute. Choose a shorter window or narrow the filters.</p>
      </div>
    );
  }
  return <ErrorState error={error} onRetry={onRetry} />;
}

export function UnsupportedWindow({ onSelect }: { onSelect: (window: "1h" | "24h") => void }) {
  return (
    <EmptyState
      title="Infrastructure covers at most 24 hours"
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
      The 7 day window is not supported on infrastructure pages. Pick a shorter window.
    </EmptyState>
  );
}
