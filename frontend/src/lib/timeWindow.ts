import { useCallback } from "react";
import { useSearchParams } from "react-router";
import { timeWindowSchema, type TimeWindow } from "@/api/schemas";

export const TIME_WINDOWS: readonly TimeWindow[] = ["1h", "24h", "7d"];
export const DEFAULT_WINDOW: TimeWindow = "24h";

export const WINDOW_MS: Record<TimeWindow, number> = {
  "1h": 3600_000,
  "24h": 24 * 3600_000,
  "7d": 7 * 24 * 3600_000,
};

export const WINDOW_LABELS: Record<TimeWindow, string> = {
  "1h": "Last 1 hour",
  "24h": "Last 24 hours",
  "7d": "Last 7 days",
};

export function parseWindow(value: string | null): TimeWindow {
  const parsed = timeWindowSchema.safeParse(value);
  return parsed.success ? parsed.data : DEFAULT_WINDOW;
}

// The selected window lives in the URL (?window=) so it is shared by every
// panel, survives reloads and travels with links.
export function useTimeWindow(): [TimeWindow, (next: TimeWindow) => void] {
  const [params, setParams] = useSearchParams();
  const window = parseWindow(params.get("window"));
  const setWindow = useCallback(
    (next: TimeWindow) => {
      setParams(
        (prev) => {
          const copy = new URLSearchParams(prev);
          copy.set("window", next);
          copy.delete("cursor");
          return copy;
        },
        { replace: true },
      );
    },
    [setParams],
  );
  return [window, setWindow];
}

export function withWindow(path: string, window: TimeWindow, extra?: Record<string, string>): string {
  const [base, existing] = path.split("?");
  const params = new URLSearchParams(existing);
  params.set("window", window);
  for (const [k, v] of Object.entries(extra ?? {})) params.set(k, v);
  return `${base}?${params.toString()}`;
}
