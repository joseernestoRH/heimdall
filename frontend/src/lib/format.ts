import type { FailureReason, TruncatedReason } from "@/api/schemas";

export const EM_DASH = "—";

export function formatMs(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return EM_DASH;
  if (value < 10) return `${value.toFixed(1)} ms`;
  if (value >= 10_000) return `${(value / 1000).toFixed(1)} s`;
  return `${Math.round(value).toLocaleString("en-US")} ms`;
}

// Uptime is truncated, not rounded, so 99.996% never displays as 100%.
// A null ratio means nothing was measured and is never shown as 100%.
export function formatRatio(value: number | null | undefined, digits = 2): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return EM_DASH;
  if (value >= 1) return "100%";
  const scale = 10 ** digits;
  return `${(Math.floor(value * 100 * scale + 1e-6) / scale).toFixed(digits)}%`;
}

export function formatCount(value: number): string {
  return value.toLocaleString("en-US");
}

const pad = (n: number) => String(n).padStart(2, "0");

export function formatUtc(iso: string | Date): string {
  const d = typeof iso === "string" ? new Date(iso) : iso;
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())} ${pad(d.getUTCHours())}:${pad(
    d.getUTCMinutes(),
  )}:${pad(d.getUTCSeconds())} UTC`;
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

export function formatUtcAxis(ms: number, spanMs: number): string {
  const d = new Date(ms);
  const hm = `${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}`;
  if (spanMs <= 36 * 3600_000) return hm;
  return `${MONTHS[d.getUTCMonth()]} ${d.getUTCDate()} ${hm}`;
}

export function formatUtcCompact(iso: string): string {
  const d = new Date(iso);
  return `${MONTHS[d.getUTCMonth()]} ${d.getUTCDate()}, ${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())} UTC`;
}

export function formatDuration(seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined || !Number.isFinite(seconds) || seconds < 0) return EM_DASH;
  if (seconds < 60) return `${Math.round(seconds)}s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  if (hours < 48) return `${hours}h ${minutes % 60}m`;
  return `${Math.floor(hours / 24)}d ${hours % 24}h`;
}

export function formatRelative(iso: string | number, now: number): string {
  const t = typeof iso === "number" ? iso : Date.parse(iso);
  const seconds = Math.max(0, Math.round((now - t) / 1000));
  if (seconds < 5) return "just now";
  if (seconds < 60) return `${seconds}s ago`;
  return `${formatDuration(seconds)} ago`;
}

export function formatInterval(seconds: number): string {
  if (seconds % 3600 === 0) return `${seconds / 3600}h`;
  if (seconds % 60 === 0) return `${seconds / 60}m`;
  return `${seconds}s`;
}

const FAILURE_LABELS: Record<FailureReason, string> = {
  dns: "DNS resolution failed",
  policy_denied: "Blocked by egress policy",
  connect: "Connection failed",
  tls: "TLS handshake failed",
  timeout: "Timed out",
  redirect_denied: "Redirect not allowed",
  response_too_large: "Response too large",
  http_4xx: "HTTP 4xx response",
  http_5xx: "HTTP 5xx response",
  invalid_url: "Invalid URL",
  canceled: "Canceled (not counted)",
  agent_offline: "Agent offline",
  lease_expired: "Lease expired",
  agent_unavailable: "Agent unavailable",
  destination_denied: "Destination denied by agent policy",
  agent_revoked: "Agent revoked",
  tcp_refused: "TCP refused",
  nxdomain: "NXDOMAIN",
  tls_expiry: "TLS certificate expiry",
  assert_failed: "Assertion failed",
  step_failed: "Multi-step failed",
  semantic_failed: "Semantic check failed",
};

export function failureLabel(reason: FailureReason | null): string {
  return reason ? FAILURE_LABELS[reason] : EM_DASH;
}

const TRUNCATION_LABELS: Record<TruncatedReason, string> = {
  sample_limit: "sample limit reached",
  page_limit: "page limit reached",
  read_limit: "read limit reached",
  deadline: "time budget exceeded",
  non_progressing_cursor: "storage cursor stalled",
};

export function truncationLabel(reason: TruncatedReason | null): string {
  return reason ? TRUNCATION_LABELS[reason] : "";
}
