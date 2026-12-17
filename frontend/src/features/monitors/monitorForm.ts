import { z } from "zod";
import type { FieldError } from "@/api/errors";
import {
  aliasSchema,
  isPrivateMonitor,
  monitorExecution,
  probeTypeSchema,
  type Monitor,
  type MonitorInput,
  type MonitorPatch,
  type ProbeType,
} from "@/api/schemas";

// Mirrors the backend domain rules for fast feedback only; the server stays
// authoritative (including SSRF policy on the URL and alias uniqueness).
function isHttpUrl(value: string): boolean {
  try {
    const u = new URL(value);
    return (u.protocol === "http:" || u.protocol === "https:") && u.hostname !== "";
  } catch {
    return false;
  }
}

const seconds = (label: string) =>
  z.number({ error: `Enter ${label} as whole seconds.` }).int(`${label} must be whole seconds.`);

const timingFields = {
  intervalSeconds: seconds("Interval").min(30, "Interval must be at least 30 seconds."),
  timeoutSeconds: seconds("Timeout")
    .min(1, "Timeout must be at least 1 second.")
    .max(60, "Timeout must be at most 60 seconds."),
};

export const monitorFormSchema = z
  .object({
    name: z.string().trim().min(1, "Name is required.").max(120, "Name must be at most 120 characters."),
    execution: z.enum(["public_http", "private_agent"]),
    probeType: probeTypeSchema,
    url: z.string(),
    agentId: z.string(),
    alias: z.string(),
    ...timingFields,
  })
  .superRefine((v, ctx) => {
    if (v.timeoutSeconds > v.intervalSeconds) {
      ctx.addIssue({
        code: "custom",
        path: ["timeoutSeconds"],
        message: "Timeout must not exceed the interval.",
      });
    }
    if (v.execution === "public_http") {
      if (v.probeType !== "http") {
        // Non-HTTP synthetics still take a host target via the URL field (scheme + host[:port]).
      }
      const url = v.url.trim();
      if (!url) {
        ctx.addIssue({ code: "custom", path: ["url"], message: "Target URL is required." });
      } else if (url.length > 2048) {
        ctx.addIssue({ code: "custom", path: ["url"], message: "URL is too long." });
      } else if (v.probeType === "http" && !isHttpUrl(url)) {
        ctx.addIssue({ code: "custom", path: ["url"], message: "Use an absolute http:// or https:// URL." });
      } else if (v.probeType !== "http" && !isHttpUrl(url) && !url.includes("://")) {
        ctx.addIssue({ code: "custom", path: ["url"], message: "Use an absolute http(s) URL including host." });
      }
      return;
    }
    if (!v.agentId.trim()) {
      ctx.addIssue({ code: "custom", path: ["agentId"], message: "Select an agent." });
    }
    const alias = aliasSchema.safeParse(v.alias.trim());
    if (!alias.success) {
      ctx.addIssue({
        code: "custom",
        path: ["alias"],
        message: alias.error.issues[0]?.message ?? "Invalid alias.",
      });
    }
  });

export type MonitorFormValues = z.infer<typeof monitorFormSchema>;

export const DEFAULT_FORM: MonitorFormValues = {
  name: "",
  execution: "public_http",
  probeType: "http",
  url: "",
  agentId: "",
  alias: "",
  intervalSeconds: 60,
  timeoutSeconds: 10,
};

export function formFromMonitor(m: Monitor): MonitorFormValues {
  const privateMonitor = isPrivateMonitor(m);
  return {
    name: m.name,
    execution: monitorExecution(m),
    probeType: (m.probeType ?? "http") as ProbeType,
    url: privateMonitor ? "" : (m.url ?? ""),
    agentId: privateMonitor ? (m.agentId ?? "") : "",
    alias: privateMonitor ? (m.alias ?? "") : "",
    intervalSeconds: m.intervalSeconds,
    timeoutSeconds: m.timeoutSeconds,
  };
}

export function toCreateInput(v: MonitorFormValues): MonitorInput {
  const name = v.name.trim();
  const intervalSeconds = v.intervalSeconds;
  const timeoutSeconds = v.timeoutSeconds;
  if (v.execution === "private_agent") {
    return {
      name,
      intervalSeconds,
      timeoutSeconds,
      execution: "private_agent",
      agentId: v.agentId.trim(),
      alias: v.alias.trim(),
    };
  }
  // Absent execution means public_http on the server.
  return {
    name,
    intervalSeconds,
    timeoutSeconds,
    url: v.url.trim(),
    probeType: v.probeType,
  };
}

/** PATCH body: never sends execution; private rebind is agentId+alias only for admins. */
export function toPatchInput(
  v: MonitorFormValues,
  options: { includeBinding: boolean; includeName: boolean },
): MonitorPatch {
  const patch: MonitorPatch = {
    intervalSeconds: v.intervalSeconds,
    timeoutSeconds: v.timeoutSeconds,
  };
  if (options.includeName) patch.name = v.name.trim();
  if (options.includeBinding) {
    if (v.execution === "private_agent") {
      return {
        name: patch.name,
        intervalSeconds: patch.intervalSeconds,
        timeoutSeconds: patch.timeoutSeconds,
        agentId: v.agentId.trim(),
        alias: v.alias.trim(),
      };
    }
    return { ...patch, url: v.url.trim() };
  }
  return patch;
}

const FIELD_MAP: Record<string, keyof MonitorFormValues> = {
  name: "name",
  url: "url",
  agentId: "agentId",
  alias: "alias",
  execution: "execution",
  probeType: "probeType",
  probe: "probeType",
  interval: "intervalSeconds",
  intervalSeconds: "intervalSeconds",
  timeout: "timeoutSeconds",
  timeoutSeconds: "timeoutSeconds",
};

export function mapServerFields(fields: FieldError[]): { field: keyof MonitorFormValues; message: string }[] {
  return fields.flatMap((f) => {
    const field = FIELD_MAP[f.field];
    return field ? [{ field, message: f.message }] : [];
  });
}

export const FIELD_LABELS: Record<keyof MonitorFormValues, string> = {
  name: "Name",
  execution: "Execution",
  probeType: "Probe type",
  url: "URL",
  agentId: "Agent",
  alias: "Alias",
  intervalSeconds: "Interval (s)",
  timeoutSeconds: "Timeout (s)",
};

export function changedFields(a: MonitorFormValues, b: MonitorFormValues): (keyof MonitorFormValues)[] {
  return (Object.keys(FIELD_LABELS) as (keyof MonitorFormValues)[]).filter(
    (k) => String(a[k]).trim() !== String(b[k]).trim(),
  );
}

/** Three-way merge: the server's latest values plus only the fields this user edited since `base`. */
export function mergeEdits(base: MonitorFormValues, mine: MonitorFormValues, server: MonitorFormValues): MonitorFormValues {
  const merged = { ...server };
  for (const k of changedFields(base, mine)) {
    Object.assign(merged, { [k]: mine[k] });
  }
  return merged;
}
