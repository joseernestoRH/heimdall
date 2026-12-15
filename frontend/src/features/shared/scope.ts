import type { Overview, OverviewRow } from "@/api/schemas";
import { formatUtcCompact } from "@/lib/format";
import { STATUS_META } from "@/lib/status";
import { WINDOW_LABELS } from "@/lib/timeWindow";

export function scopeLabel(o: Overview): string {
  const n = o.scope.monitors;
  const noun = n === 1 ? "monitor" : "monitors";
  return o.scope.complete ? `${n} ${noun} · all monitors for this owner` : `${n} ${noun} in this page · more exist`;
}

export function windowLabel(o: Pick<Overview, "window">): string {
  return `${WINDOW_LABELS[o.window.duration]} · ${formatUtcCompact(o.window.from)} → ${formatUtcCompact(o.window.to)}`;
}

export function sortRows(rows: readonly OverviewRow[]): OverviewRow[] {
  return [...rows].sort((a, b) => {
    const incident = Number(Boolean(b.openIncident)) - Number(Boolean(a.openIncident));
    if (incident !== 0) return incident;
    const rank = STATUS_META[a.status].rank - STATUS_META[b.status].rank;
    if (rank !== 0) return rank;
    return a.monitor.name.localeCompare(b.monitor.name);
  });
}

export function needsAttention(row: OverviewRow): boolean {
  return row.openIncident !== null || row.status === "unhealthy" || row.status === "unknown";
}
