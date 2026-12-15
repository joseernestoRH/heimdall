"use client";
import { AlertTriangle, Inbox, RefreshCw } from "lucide-react";
import type { ReactNode } from "react";
import { adviceFor, asApiError } from "@/api/errors";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";

export function ErrorState({
  error,
  onRetry,
  className,
  compact,
}: {
  error: unknown;
  onRetry?: () => void;
  className?: string;
  compact?: boolean;
}) {
  const advice = adviceFor(asApiError(error));
  return (
    <div
      role="alert"
      className={cn(
        "flex items-start gap-3 rounded-md border border-unhealthy/40 bg-unhealthy/8 text-sm",
        compact ? "p-3" : "p-4",
        className,
      )}
    >
      <AlertTriangle aria-hidden className="mt-0.5 size-4 shrink-0 text-unhealthy-fg" />
      <div className="min-w-0 flex-1 space-y-1">
        <p className="font-medium">{advice.title}</p>
        <p className="text-muted-foreground">{advice.detail}</p>
      </div>
      {onRetry && advice.retryable && (
        <Button size="sm" variant="outline" onClick={onRetry}>
          <RefreshCw aria-hidden />
          Retry
        </Button>
      )}
    </div>
  );
}

export function EmptyState({
  title,
  children,
  action,
  icon,
  className,
}: {
  title: string;
  children?: ReactNode;
  action?: ReactNode;
  icon?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("flex flex-col items-center justify-center gap-2 px-4 py-10 text-center", className)}>
      <div className="rounded-full bg-muted p-3 text-muted-foreground">{icon ?? <Inbox aria-hidden className="size-5" />}</div>
      <p className="text-sm font-medium">{title}</p>
      {children && <div className="max-w-md text-sm text-muted-foreground">{children}</div>}
      {action && <div className="mt-2">{action}</div>}
    </div>
  );
}

export function PanelSkeleton({ rows = 4, className, label = "Loading" }: { rows?: number; className?: string; label?: string }) {
  return (
    <div role="status" aria-live="polite" aria-busy="true" className={cn("space-y-3", className)}>
      <span className="sr-only">{label}…</span>
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className="h-5 w-full" style={{ width: `${100 - ((i * 13) % 35)}%` }} />
      ))}
    </div>
  );
}

export function ChartSkeleton({ height = 240, label = "Loading chart" }: { height?: number; label?: string }) {
  return (
    <div role="status" aria-live="polite" aria-busy="true" className="relative" style={{ height }}>
      <span className="sr-only">{label}…</span>
      <Skeleton className="absolute inset-0" />
    </div>
  );
}
