"use client";
import type { MonitorStatus } from "@/api/schemas";
import { STATUS_META } from "@/lib/status";
import { cn } from "@/lib/utils";

interface StatusBadgeProps {
  status: MonitorStatus;
  size?: "sm" | "md";
  className?: string;
}

export function StatusBadge({ status, size = "md", className }: StatusBadgeProps) {
  const meta = STATUS_META[status];
  const Icon = meta.icon;
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full font-medium ring-1 ring-inset whitespace-nowrap",
        size === "sm" ? "px-2 py-0.5 text-xs" : "px-2.5 py-1 text-xs",
        meta.soft,
        meta.text,
        className,
      )}
    >
      <Icon aria-hidden className={size === "sm" ? "size-3.5" : "size-4"} />
      {meta.label}
    </span>
  );
}

export function StatusIcon({ status, className }: { status: MonitorStatus; className?: string }) {
  const meta = STATUS_META[status];
  const Icon = meta.icon;
  return <Icon role="img" aria-label={meta.label} className={cn("size-4 shrink-0", meta.text, className)} />;
}
