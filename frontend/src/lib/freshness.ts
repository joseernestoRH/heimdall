import { POLL_INTERVAL_MS } from "./query";

// Data older than two missed polls (plus slack) is stale.
export const STALE_AFTER_MS = POLL_INTERVAL_MS * 2 + 15_000;

export interface FreshnessInput {
  /** Server calculation time when available, otherwise client receipt time. */
  updatedAt: number;
  isFetching: boolean;
  /** The latest refresh failed while older data is still displayed. */
  refreshFailed: boolean;
}

export function freshnessState(input: FreshnessInput, now: number): "fresh" | "stale" {
  if (input.refreshFailed) return "stale";
  return now - input.updatedAt > STALE_AFTER_MS ? "stale" : "fresh";
}
