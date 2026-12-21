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
  type ProbeSpec,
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
    extraAgentId: z.string(),
    extraAgentAlias: z.string(),
    includePublic: z.boolean(),
    tcpHost: z.string(),
    tcpPort: z.number().int(),
    dnsName: z.string(),
    dnsQType: z.string(),
    tlsHost: z.string(),
    tlsPort: z.number().int(),
    tlsWarnDays: z.number().int(),
    assertExpectStatus: z.number().int(),
    assertJsonPath: z.string(),
    assertJsonEquals: z.string(),
    stepsJson: z.string(),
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
      if (v.probeType === "tcp" && (v.tcpPort < 1 || v.tcpPort > 65535)) {
        ctx.addIssue({ code: "custom", path: ["tcpPort"], message: "TCP port must be 1–65535." });
      }
      if (v.probeType === "multi_step") {
        try {
          const steps = JSON.parse(v.stepsJson) as unknown;
          if (!Array.isArray(steps) || steps.length < 1 || steps.length > 5) {
            ctx.addIssue({ code: "custom", path: ["stepsJson"], message: "Provide 1–5 static steps." });
          } else {
            for (const step of steps) {
              const url = typeof step === "object" && step && "url" in step ? String((step as { url: unknown }).url) : "";
              if (url.includes("{{") || url.includes("}}")) {
                ctx.addIssue({ code: "custom", path: ["stepsJson"], message: "Step destinations must be static; do not interpolate variables." });
              }
            }
          }
        } catch {
          ctx.addIssue({ code: "custom", path: ["stepsJson"], message: "Steps must be valid JSON." });
        }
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
  extraAgentId: "",
  extraAgentAlias: "",
  includePublic: false,
  tcpHost: "",
  tcpPort: 443,
  dnsName: "",
  dnsQType: "A",
  tlsHost: "",
  tlsPort: 443,
  tlsWarnDays: 30,
  assertExpectStatus: 200,
  assertJsonPath: "",
  assertJsonEquals: "",
  stepsJson: '[{"id":"s1","url":"https://","method":"GET","assert":{"expectStatus":200}}]',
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
    extraAgentId: (m.locations ?? []).filter((l) => l.type === "agent" && l.agentId !== m.agentId).map((l) => l.agentId ?? "")[0] ?? "",
    extraAgentAlias: (m.locations ?? []).filter((l) => l.type === "agent" && l.agentId !== m.agentId).map((l) => l.alias ?? "")[0] ?? "",
    includePublic: (m.locations ?? []).some((l) => l.type === "public"),
    tcpHost: m.probe?.tcp?.host ?? "",
    tcpPort: m.probe?.tcp?.port ?? 443,
    dnsName: m.probe?.dns?.name ?? "",
    dnsQType: m.probe?.dns?.qtype ?? "A",
    tlsHost: m.probe?.tls?.host ?? "",
    tlsPort: m.probe?.tls?.port ?? 443,
    tlsWarnDays: m.probe?.tls?.warnWithinDays ?? 30,
    assertExpectStatus: m.probe?.assert?.expectStatus ?? 200,
    assertJsonPath: m.probe?.assert?.jsonPath ?? "",
    assertJsonEquals: m.probe?.assert?.jsonEquals ?? "",
    stepsJson: m.probe?.steps ? JSON.stringify(m.probe.steps) : DEFAULT_FORM.stepsJson,
  };
}

function hostPort(url: string): { host: string; port: number } {
  try {
    const u = new URL(url);
    const port = u.port ? Number(u.port) : u.protocol === "https:" ? 443 : 80;
    return { host: u.hostname, port };
  } catch {
    return { host: url, port: 443 };
  }
}

function probeFromForm(v: MonitorFormValues): ProbeSpec {
  const timeoutSeconds = v.timeoutSeconds;
  const url = v.url.trim();
  switch (v.probeType) {
    case "tcp": {
      const hp = hostPort(url);
      return { type: "tcp", version: 1, tcp: { host: v.tcpHost.trim() || hp.host, port: v.tcpPort || hp.port, timeoutSeconds } };
    }
    case "dns":
      return { type: "dns", version: 1, dns: { name: v.dnsName.trim() || hostPort(url).host, qtype: v.dnsQType || "A", timeoutSeconds } };
    case "tls_expiry": {
      const hp = hostPort(url);
      return {
        type: "tls_expiry",
        version: 1,
        tls: { host: v.tlsHost.trim() || hp.host, port: v.tlsPort || hp.port, warnWithinDays: v.tlsWarnDays || 30, timeoutSeconds },
      };
    }
    case "http_assert":
      return {
        type: "http_assert",
        version: 1,
        assert: {
          url,
          timeoutSeconds,
          expectStatus: v.assertExpectStatus || 200,
          jsonPath: v.assertJsonPath.trim() || undefined,
          jsonEquals: v.assertJsonEquals,
          jsonMustExist: Boolean(v.assertJsonPath.trim()),
        },
      };
    case "multi_step":
      return { type: "multi_step", version: 1, steps: JSON.parse(v.stepsJson) as NonNullable<Monitor["probe"]>["steps"] };
    default:
      return { type: "http", version: 1, http: { url, timeoutSeconds } };
  }
}

function locationsFromForm(v: MonitorFormValues): MonitorInput["locations"] {
  const locs: NonNullable<MonitorInput["locations"]> = [];
  if (v.execution === "private_agent") {
    locs.push({ type: "agent", agentId: v.agentId.trim(), alias: v.alias.trim() });
  } else {
    locs.push({ type: "public" });
    if (v.extraAgentId.trim()) locs.push({ type: "agent", agentId: v.extraAgentId.trim(), alias: v.extraAgentAlias.trim() || "private" });
  }
  if (v.execution === "private_agent" && v.extraAgentId.trim() && v.extraAgentId.trim() !== v.agentId.trim()) {
    locs.push({ type: "agent", agentId: v.extraAgentId.trim(), alias: v.extraAgentAlias.trim() || "private" });
  }
  return locs;
}

export function toCreateInput(v: MonitorFormValues): MonitorInput {
  const name = v.name.trim();
  const intervalSeconds = v.intervalSeconds;
  const timeoutSeconds = v.timeoutSeconds;
  if (v.execution === "private_agent") {
    const locations = locationsFromForm(v);
    return {
      name,
      intervalSeconds,
      timeoutSeconds,
      execution: "private_agent",
      agentId: v.agentId.trim(),
      alias: v.alias.trim(),
      ...(locations && locations.length > 1 ? { locations } : {}),
    };
  }
  // Absent execution means public_http on the server.
  const locations = locationsFromForm(v);
  return {
    name,
    intervalSeconds,
    timeoutSeconds,
    url: v.url.trim(),
    ...(v.probeType && v.probeType !== "http" ? { probeType: v.probeType, probe: probeFromForm(v) } : {}),
    ...(locations && locations.length > 1 ? { locations } : {}),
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
    const locations = locationsFromForm(v);
    return {
      ...patch,
      url: v.url.trim(),
      probeType: v.probeType,
      probe: probeFromForm(v),
      locations,
    };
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
  extraAgentId: "Additional agent",
  extraAgentAlias: "Additional alias",
  includePublic: "Public location",
  tcpHost: "TCP host",
  tcpPort: "TCP port",
  dnsName: "DNS name",
  dnsQType: "DNS query type",
  tlsHost: "TLS host",
  tlsPort: "TLS port",
  tlsWarnDays: "TLS warn days",
  assertExpectStatus: "Expected status",
  assertJsonPath: "JSON path",
  assertJsonEquals: "JSON equals",
  stepsJson: "Steps",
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
