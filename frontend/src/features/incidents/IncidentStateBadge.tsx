"use client";
import { CircleCheck, Siren } from "lucide-react";
import type { IncidentState } from "@/api/schemas";
import { cn } from "@/lib/utils";

export function IncidentStateBadge({ state, className }: { state: IncidentState; className?: string }) {
  const open = state === "open";
  const Icon = open ? Siren : CircleCheck;
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium",
        open ? "border-unhealthy/40 bg-unhealthy/10 text-unhealthy-fg" : "border-healthy/40 bg-healthy/10 text-healthy-fg",
        className,
      )}
    >
      <Icon aria-hidden className="size-3.5" />
      {open ? "Open" : "Resolved"}
    </span>
  );
}
