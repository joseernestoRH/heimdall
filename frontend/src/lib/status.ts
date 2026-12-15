import { CircleCheck, CircleHelp, CirclePause, CircleX, Hourglass, type LucideIcon } from "lucide-react";
import type { MonitorStatus } from "@/api/schemas";

export interface StatusMeta {
  label: string;
  description: string;
  icon: LucideIcon;
  /** Text color class (AA contrast). */
  text: string;
  /** Fill/background class for marks. */
  fill: string;
  /** Soft tinted background for chips. */
  soft: string;
  /** CSS variable for chart marks. */
  color: string;
  /** Sort priority: lower is more urgent. */
  rank: number;
}

export const STATUS_ORDER: readonly MonitorStatus[] = ["unhealthy", "unknown", "healthy", "pending", "paused"];

export const STATUS_META: Record<MonitorStatus, StatusMeta> = {
  unhealthy: {
    label: "Unhealthy",
    description: "The newest eligible check failed.",
    icon: CircleX,
    text: "text-unhealthy-fg",
    fill: "bg-unhealthy",
    soft: "bg-unhealthy/12 ring-unhealthy/30",
    color: "var(--status-unhealthy)",
    rank: 0,
  },
  unknown: {
    label: "Unknown",
    description: "Status could not be determined within the read budget.",
    icon: CircleHelp,
    text: "text-unknown-fg",
    fill: "bg-unknown",
    soft: "bg-unknown/12 ring-unknown/30",
    color: "var(--status-unknown)",
    rank: 1,
  },
  healthy: {
    label: "Healthy",
    description: "The newest eligible check succeeded.",
    icon: CircleCheck,
    text: "text-healthy-fg",
    fill: "bg-healthy",
    soft: "bg-healthy/12 ring-healthy/30",
    color: "var(--status-healthy)",
    rank: 2,
  },
  pending: {
    label: "Pending",
    description: "No eligible check has completed yet.",
    icon: Hourglass,
    text: "text-neutral-fg",
    fill: "bg-neutral",
    soft: "bg-neutral/12 ring-neutral/30",
    color: "var(--status-neutral)",
    rank: 3,
  },
  paused: {
    label: "Paused",
    description: "Monitoring is disabled; no checks are scheduled.",
    icon: CirclePause,
    text: "text-neutral-fg",
    fill: "bg-neutral/60",
    soft: "bg-neutral/10 ring-neutral/25",
    color: "color-mix(in oklab, var(--status-neutral) 55%, var(--card))",
    rank: 4,
  },
};
