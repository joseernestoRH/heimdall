"use client";
import Link from "next/link";
import type { Incident } from "@/api/schemas";
import { formatDuration, formatUtc, formatUtcAxis } from "@/lib/format";
import { cn } from "@/lib/utils";
import { incidentIntervals, incidentLocationId } from "./adapters";

interface IncidentTimelineProps {
  incidents: Incident[];
  from: number;
  to: number;
  now: number;
  incidentHref: (id: string) => string;
  monitorHref?: (monitorId: string) => string;
}

function axisTicks(from: number, to: number, count = 5) {
  const step = (to - from) / (count - 1);
  return Array.from({ length: count }, (_, i) => from + i * step);
}

/** Interval bars per monitor across [from, to]; open incidents run to now. */
export function IncidentTimeline({ incidents, from, to, now, incidentHref, monitorHref }: IncidentTimelineProps) {
  const intervals = incidentIntervals(incidents, from, to, now);
  const lanes = new Map<string, { name: string; monitorId: string; items: typeof intervals }>();
  for (const i of intervals) {
    const key = i.incident.monitorId;
    const lane = lanes.get(key) ?? { name: i.incident.monitorName ?? "Deleted monitor", monitorId: key, items: [] };
    lane.items.push(i);
    lanes.set(key, lane);
  }
  const ordered = [...lanes.values()].sort(
    (a, b) => Number(b.items.some((i) => i.open)) - Number(a.items.some((i) => i.open)) || a.name.localeCompare(b.name),
  );
  const span = to - from;

  if (ordered.length === 0) {
    return <p className="py-6 text-center text-sm text-muted-foreground">No incidents overlap this time range.</p>;
  }

  return (
    <div className="space-y-2">
      <ul className="space-y-2">
        {ordered.map((lane) => (
          <li key={lane.monitorId} className="grid grid-cols-[minmax(0,9rem)_minmax(0,1fr)] items-center gap-3 sm:grid-cols-[minmax(0,12rem)_minmax(0,1fr)]">
            <div className="truncate text-sm">
              {monitorHref && lane.name !== "Deleted monitor" ? (
                <Link href={monitorHref(lane.monitorId)} className="hover:underline">
                  {lane.name}
                </Link>
              ) : (
                <span className={cn(lane.name === "Deleted monitor" && "italic text-muted-foreground")}>{lane.name}</span>
              )}
            </div>
            <div className="relative h-7 rounded-md bg-muted/60">
              {lane.items.map((i) => {
                const label = `${lane.name}: incident ${i.open ? "open since" : "opened"} ${formatUtc(i.incident.openedAt)}${
                  i.incident.resolvedAt ? `, resolved ${formatUtc(i.incident.resolvedAt)}` : ""
                }, duration ${i.open ? `${formatDuration((now - Date.parse(i.incident.openedAt)) / 1000)} so far` : formatDuration(i.incident.durationSeconds)}, location ${incidentLocationId(i.incident)}`;
                return (
                  <Link
                    key={i.incident.id}
                    href={incidentHref(i.incident.id)}
                    aria-label={label}
                    title={label}
                    className={cn(
                      "absolute inset-y-1 min-w-2 rounded-sm bg-unhealthy/85 ring-1 ring-unhealthy transition hover:bg-unhealthy focus-visible:outline-2 focus-visible:outline-offset-2",
                      i.open && "rounded-r-none bg-[repeating-linear-gradient(135deg,var(--status-unhealthy)_0_6px,color-mix(in_oklab,var(--status-unhealthy)_70%,transparent)_6px_12px)]",
                      i.clippedStart && "rounded-l-none",
                    )}
                    style={{ left: `min(${i.left * 100}%, calc(100% - 0.5rem))`, width: `max(0.5rem, ${i.width * 100}%)` }}
                  />
                );
              })}
            </div>
          </li>
        ))}
      </ul>
      <div className="grid grid-cols-[minmax(0,9rem)_minmax(0,1fr)] gap-3 sm:grid-cols-[minmax(0,12rem)_minmax(0,1fr)]" aria-hidden>
        <span />
        <div className="relative h-4 text-[11px] text-muted-foreground tabular">
          {axisTicks(from, to).map((t, idx, all) => (
            <span
              key={t}
              className={cn(
                "absolute whitespace-nowrap",
                idx === 0 ? "left-0" : idx === all.length - 1 ? "right-0" : "hidden -translate-x-1/2 sm:block",
              )}
              style={idx === 0 || idx === all.length - 1 ? undefined : { left: `${((t - from) / span) * 100}%` }}
            >
              {formatUtcAxis(t, idx === 0 || idx === all.length - 1 ? Infinity : span)}
            </span>
          ))}
        </div>
      </div>
      <p className="text-xs text-muted-foreground">
        Times in UTC. Striped bars are still open and extend to now; a square left edge means the incident began before this
        range.
      </p>
    </div>
  );
}
