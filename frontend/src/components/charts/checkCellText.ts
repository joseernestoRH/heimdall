import { failureLabel, formatMs, formatUtc } from "@/lib/format";
import { summarizeCells, type CheckCell } from "./adapters";

export const OUTCOME_LABEL: Record<CheckCell["outcome"], string> = {
  healthy: "Healthy",
  unhealthy: "Failed",
  canceled: "Canceled",
  unknown: "Unknown",
};

export function describeCell(c: CheckCell): string {
  const parts = [formatUtc(new Date(c.t)), OUTCOME_LABEL[c.outcome]];
  if (c.statusCode) parts.push(`HTTP ${c.statusCode}`);
  if (c.outcome !== "healthy") parts.push(failureLabel(c.failureReason));
  parts.push(formatMs(c.durationMs));
  return parts.join(" · ");
}

export function cellSummary(cells: readonly CheckCell[], noun = "recent checks"): string {
  const newest = cells.at(-1);
  if (!newest) return `No ${noun}.`;
  const s = summarizeCells(cells);
  return `${cells.length} ${noun}: ${s.healthy} healthy, ${s.unhealthy} failed, ${s.unknown} unknown, ${s.canceled} canceled. Newest: ${OUTCOME_LABEL[
    newest.outcome
  ].toLowerCase()} at ${formatUtc(new Date(newest.t))}.`;
}
