import type { AgentStatus } from "@/api/schemas";

export const AGENT_STATUS_META: Record<
  AgentStatus,
  { label: string; className: string }
> = {
  pending_enrollment: {
    label: "Pending enrollment",
    className: "bg-unknown/12 text-unknown-fg ring-unknown/30",
  },
  online: {
    label: "Online",
    className: "bg-healthy/12 text-healthy-fg ring-healthy/30",
  },
  degraded: {
    label: "Degraded",
    className: "bg-unknown/12 text-unknown-fg ring-unknown/30",
  },
  offline: {
    label: "Offline",
    className: "bg-neutral/12 text-neutral-fg ring-neutral/30",
  },
  revoked: {
    label: "Revoked",
    className: "bg-unhealthy/12 text-unhealthy-fg ring-unhealthy/30",
  },
};
