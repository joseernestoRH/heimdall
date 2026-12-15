"use client";
import type { TimeWindow } from "@/api/schemas";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { TIME_WINDOWS, WINDOW_LABELS, useTimeWindow } from "@/lib/timeWindow";

export function WindowSelector() {
  const [window, setWindow] = useTimeWindow();
  return (
    <ToggleGroup
      type="single"
      variant="outline"
      size="sm"
      value={window}
      onValueChange={(v) => v && setWindow(v as TimeWindow)}
      aria-label="Time window (UTC)"
    >
      {TIME_WINDOWS.map((w) => (
        <ToggleGroupItem key={w} value={w} aria-label={WINDOW_LABELS[w]} className="px-3 font-mono text-xs tabular">
          {w}
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  );
}
