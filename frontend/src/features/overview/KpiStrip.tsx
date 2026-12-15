"use client";
import { Activity, Siren } from "lucide-react";
import Link from "next/link";
import type { MonitorStatus, Overview, TimeWindow } from "@/api/schemas";
import { formatCount } from "@/lib/format";
import { STATUS_META } from "@/lib/status";
import { withWindow } from "@/lib/timeWindow";
import { cn } from "@/lib/utils";

const ORDER: MonitorStatus[] = ["unhealthy", "unknown", "healthy", "pending", "paused"];

function Card({
  to,
  label,
  value,
  icon,
  tone,
  emphasize,
  hint,
  incomplete,
}: {
  to: string;
  label: string;
  value: string;
  icon: React.ReactNode;
  tone: string;
  emphasize?: "unhealthy" | "unknown";
  hint: string;
  incomplete?: boolean;
}) {
  return (
    <Link
      href={to}
      aria-label={`${label}: ${value}. ${hint}`}
      className={cn(
        "group flex flex-col justify-between gap-2 rounded-lg border bg-card p-3.5 shadow-xs transition-colors hover:border-ring/60 hover:bg-accent/40",
        emphasize === "unhealthy" && "border-unhealthy/50 bg-unhealthy/[0.06]",
        emphasize === "unknown" && "border-unknown/50 bg-unknown/[0.06]",
        incomplete && "border-unknown/40",
      )}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs font-medium text-muted-foreground">{label}</span>
        <span className={tone}>{icon}</span>
      </div>
      <span className={cn("font-mono text-2xl font-semibold tracking-tight tabular", emphasize && tone)}>
        {value}
      </span>
    </Link>
  );
}

export function KpiStrip({ overview, window }: { overview: Overview; window: TimeWindow }) {
  const { counts } = overview;
  const pageScope = overview.scope.wholeFleet
    ? "all monitors for this owner"
    : `this page of ${overview.scope.monitors} monitors (not the whole fleet)`;
  const openLabel = overview.openIncidentsComplete
    ? formatCount(overview.openIncidents)
    : `≥${formatCount(overview.openIncidents)}`;
  const openHint = overview.openIncidentsComplete
    ? `Show open incidents (known on ${pageScope})`
    : `At least ${overview.openIncidents} open on this page; ${overview.openIncidentsUnknown} monitor(s) had an incomplete incident lookup`;

  return (
    <div className="grid grid-cols-2 gap-3 sm:grid-cols-4 xl:grid-cols-7">
      <Card
        to={withWindow("/monitors", window)}
        label="Total"
        value={formatCount(counts.total)}
        icon={<Activity aria-hidden className="size-4" />}
        tone="text-muted-foreground"
        hint={`Show monitors — counts are for ${pageScope}`}
      />
      {ORDER.map((status) => {
        const meta = STATUS_META[status];
        const Icon = meta.icon;
        return (
          <Card
            key={status}
            to={withWindow("/monitors", window, { status })}
            label={meta.label}
            value={formatCount(counts[status])}
            icon={<Icon aria-hidden className="size-4" />}
            tone={meta.text}
            emphasize={(status === "unhealthy" || status === "unknown") && counts[status] > 0 ? status : undefined}
            hint={`Show ${meta.label.toLowerCase()} monitors on ${pageScope}`}
          />
        );
      })}
      <Card
        to={withWindow("/incidents", window, { status: "open" })}
        label="Open incidents"
        value={openLabel}
        icon={<Siren aria-hidden className="size-4" />}
        tone="text-unhealthy-fg"
        emphasize={overview.openIncidents > 0 || !overview.openIncidentsComplete ? "unhealthy" : undefined}
        incomplete={!overview.openIncidentsComplete}
        hint={openHint}
      />
    </div>
  );
}
