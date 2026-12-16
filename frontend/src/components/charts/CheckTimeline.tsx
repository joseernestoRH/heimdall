"use client";
import { useState, type KeyboardEvent } from "react";
import type { Check } from "@/api/schemas";
import { formatUtc } from "@/lib/format";
import { cn } from "@/lib/utils";
import { checkCells, type CheckCell } from "./adapters";
import { cellSummary, describeCell } from "./checkCellText";

const CELL_CLASS: Record<CheckCell["outcome"], string> = {
  healthy: "bg-healthy",
  unhealthy: "bg-unhealthy",
  canceled: "bg-[repeating-linear-gradient(135deg,var(--status-neutral)_0_2px,transparent_2px_4px)] ring-1 ring-inset ring-neutral/60",
  unknown: "bg-unknown ring-1 ring-inset ring-unknown/50",
};

/** Compact, non-interactive strip for table rows (hover shows details). */
export function CheckStrip({ checks, limit, className }: { checks: Check[]; limit: number; className?: string }) {
  const cells = checkCells(checks);
  if (cells.length === 0) {
    return <span className={cn("text-xs text-muted-foreground", className)}>No checks in window</span>;
  }
  return (
    <div className={cn("flex items-center gap-2", className)}>
      <div className="flex h-5 items-stretch gap-[2px]" aria-hidden>
        {cells.map((c) => (
          <span key={c.id} title={describeCell(c)} className={cn("w-[5px] rounded-[1.5px]", CELL_CLASS[c.outcome])} />
        ))}
      </div>
      {cells.length < limit && (
        <span className="text-[11px] whitespace-nowrap text-muted-foreground tabular" aria-hidden>
          {cells.length}/{limit}
        </span>
      )}
      <span className="sr-only">{cellSummary(cells)}</span>
    </div>
  );
}

/**
 * Interactive check outcome timeline: one tab stop, arrow keys move through
 * checks and the details line announces the active check.
 */
export function CheckTimeline({ checks, label }: { checks: Check[]; label: string }) {
  const cells = checkCells(checks);
  const [active, setActive] = useState<number | null>(null);
  const current = active === null ? null : cells[Math.min(active, cells.length - 1)];

  function onKeyDown(e: KeyboardEvent) {
    if (cells.length === 0) return;
    const last = cells.length - 1;
    const idx = active ?? last;
    let next: number | null = null;
    if (e.key === "ArrowLeft") next = Math.max(0, idx - (active === null ? 0 : 1));
    else if (e.key === "ArrowRight") next = Math.min(last, idx + (active === null ? 0 : 1));
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = last;
    else if (e.key === "Escape") {
      setActive(null);
      return;
    }
    if (next !== null) {
      e.preventDefault();
      setActive(next);
    }
  }

  const oldest = cells[0];
  const newest = cells.at(-1);
  if (!oldest || !newest) {
    return <p className="text-sm text-muted-foreground">No checks recorded in this range.</p>;
  }

  return (
    <div className="space-y-2">
      <div
        role="group"
        tabIndex={0}
        aria-label={`${label}. ${cellSummary(cells, "checks")} Use left and right arrow keys to inspect each check.`}
        onKeyDown={onKeyDown}
        onBlur={() => setActive(null)}
        onMouseLeave={() => setActive(null)}
        className="flex h-8 w-full items-stretch gap-[2px] rounded-md p-0.5"
      >
        {cells.map((c, i) => (
          <span
            key={c.id}
            onMouseEnter={() => setActive(i)}
            className={cn(
              "min-w-[3px] flex-1 rounded-[2px] transition-opacity",
              CELL_CLASS[c.outcome],
              current && current.id !== c.id && "opacity-45",
              current?.id === c.id && "ring-2 ring-foreground",
            )}
          />
        ))}
      </div>
      <div className="flex justify-between text-[11px] text-muted-foreground tabular">
        <span>{formatUtc(new Date(oldest.t))}</span>
        <span>{formatUtc(new Date(newest.t))}</span>
      </div>
      <p aria-live="polite" className="min-h-5 font-mono text-xs tabular">
        {current ? describeCell(current) : <span className="font-sans text-muted-foreground">Hover or focus and use arrow keys to inspect a check.</span>}
      </p>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <span className="inline-flex items-center gap-1.5">
          <span className="size-2.5 rounded-sm bg-healthy" aria-hidden /> Healthy
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span className="size-2.5 rounded-sm bg-unhealthy" aria-hidden /> Failed
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span className={cn("size-2.5 rounded-sm", CELL_CLASS.canceled)} aria-hidden /> Canceled (not counted in uptime)
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span className={cn("size-2.5 rounded-sm", CELL_CLASS.unknown)} aria-hidden /> Unknown (not a service failure)
        </span>
      </div>
    </div>
  );
}
