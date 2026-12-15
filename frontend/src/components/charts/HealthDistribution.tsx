"use client";
import { Pie, PieChart, ResponsiveContainer } from "recharts";
import type { MonitorStatus, StatusCounts } from "@/api/schemas";
import { formatCount } from "@/lib/format";
import { STATUS_META } from "@/lib/status";
import { cn } from "@/lib/utils";
import { healthDistribution } from "./adapters";

interface HealthDistributionProps {
  counts: StatusCounts;
  /** e.g. "7 monitors in this page" — the denominator is always explicit. */
  scopeLabel: string;
  onSelect?: (status: MonitorStatus) => void;
}

export function HealthDistribution({ counts, scopeLabel, onSelect }: HealthDistributionProps) {
  const slices = healthDistribution(counts);
  const data = slices
    .filter((s) => s.count > 0)
    .map((s) => ({ ...s, name: STATUS_META[s.status].label, fill: STATUS_META[s.status].color }));

  return (
    <div className="@container">
    <div className="grid items-center gap-5 @[26rem]:grid-cols-[148px_minmax(0,1fr)]">
      <div className="relative mx-auto size-[148px]" aria-hidden>
        {counts.total > 0 ? (
          <ResponsiveContainer width="100%" height="100%">
            <PieChart>
              <Pie
                data={data}
                dataKey="count"
                nameKey="name"
                innerRadius="68%"
                outerRadius="100%"
                paddingAngle={data.length > 1 ? 2 : 0}
                stroke="var(--card)"
                strokeWidth={2}
                isAnimationActive={false}
                onClick={(entry) => onSelect?.((entry.payload as { status: MonitorStatus }).status)}
                className={cn(onSelect && "cursor-pointer")}
              />
            </PieChart>
          </ResponsiveContainer>
        ) : (
          <div className="size-full rounded-full border-[14px] border-muted" />
        )}
        <div className="pointer-events-none absolute inset-0 grid place-items-center text-center">
          <div>
            <div className="text-3xl font-semibold tracking-tight tabular">{formatCount(counts.total)}</div>
            <div className="text-xs text-muted-foreground">monitors</div>
          </div>
        </div>
      </div>

      <div className="min-w-0">
        <ul aria-label={`Health distribution, ${scopeLabel}`} className="space-y-1">
          {slices.map((s) => {
            const meta = STATUS_META[s.status];
            const Icon = meta.icon;
            const pct = counts.total > 0 ? `${Math.round(s.share * 100)}%` : "—";
            const content = (
              <>
                <span className={cn("h-2.5 w-2.5 shrink-0 rounded-sm", meta.fill)} aria-hidden />
                <Icon aria-hidden className={cn("size-4 shrink-0", meta.text)} />
                <span className="flex-1 truncate text-left">{meta.label}</span>
                <span className="font-mono text-sm font-medium tabular">{formatCount(s.count)}</span>
                <span className="w-10 text-right font-mono text-xs text-muted-foreground tabular">{pct}</span>
              </>
            );
            return (
              <li key={s.status}>
                {onSelect ? (
                  <button
                    type="button"
                    onClick={() => onSelect(s.status)}
                    aria-label={`${meta.label}: ${s.count} of ${counts.total}. Show ${meta.label.toLowerCase()} monitors`}
                    className="flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-sm transition-colors hover:bg-accent"
                  >
                    {content}
                  </button>
                ) : (
                  <div className="flex items-center gap-2.5 px-2 py-1.5 text-sm">{content}</div>
                )}
              </li>
            );
          })}
        </ul>
        <p className="mt-2 px-2 text-xs text-muted-foreground">{scopeLabel}</p>
      </div>
    </div>
    </div>
  );
}
