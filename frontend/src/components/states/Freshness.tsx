"use client";
import { Clock, Loader2, TriangleAlert } from "lucide-react";
import { formatRelative, formatUtc } from "@/lib/format";
import { freshnessState, type FreshnessInput } from "@/lib/freshness";
import { useNow } from "@/lib/useNow";
import { cn } from "@/lib/utils";

export function Freshness({ updatedAt, isFetching, refreshFailed, className }: FreshnessInput & { className?: string }) {
  const now = useNow(1000);
  if (!updatedAt) return null;
  const state = freshnessState({ updatedAt, isFetching, refreshFailed }, now);
  const stale = state === "stale";
  const reason = refreshFailed ? "refresh failed" : "not refreshed recently";
  return (
    <span
      role="status"
      title={`Calculated ${formatUtc(new Date(updatedAt))}`}
      className={cn(
        "inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-xs tabular",
        stale ? "bg-unknown/12 text-unknown-fg ring-1 ring-inset ring-unknown/30" : "text-muted-foreground",
        className,
      )}
    >
      {isFetching ? (
        <Loader2 aria-hidden className="size-3.5 animate-spin" />
      ) : stale ? (
        <TriangleAlert aria-hidden className="size-3.5" />
      ) : (
        <Clock aria-hidden className="size-3.5" />
      )}
      {stale ? `Stale (${reason}) · ` : "Updated "}
      {formatRelative(updatedAt, now)}
    </span>
  );
}
