import { z } from "zod";
import type { FieldError } from "@/api/errors";
import type { Monitor, MonitorInput } from "@/api/schemas";

// Mirrors the backend domain rules for fast feedback only; the server stays
// authoritative (including SSRF policy on the URL).
function isHttpUrl(value: string): boolean {
  try {
    const u = new URL(value);
    return (u.protocol === "http:" || u.protocol === "https:") && u.hostname !== "";
  } catch {
    return false;
  }
}

const seconds = (label: string) => z.number({ error: `Enter ${label} as whole seconds.` }).int(`${label} must be whole seconds.`);

export const monitorFormSchema = z
  .object({
    name: z.string().trim().min(1, "Name is required.").max(120, "Name must be at most 120 characters."),
    url: z
      .string()
      .trim()
      .min(1, "URL is required.")
      .max(2048, "URL is too long.")
      .refine(isHttpUrl, "Use an absolute http:// or https:// URL."),
    intervalSeconds: seconds("Interval").min(30, "Interval must be at least 30 seconds."),
    timeoutSeconds: seconds("Timeout").min(1, "Timeout must be at least 1 second.").max(60, "Timeout must be at most 60 seconds."),
  })
  .refine((v) => v.timeoutSeconds <= v.intervalSeconds, {
    path: ["timeoutSeconds"],
    message: "Timeout must not exceed the interval.",
  });

export type MonitorFormValues = z.infer<typeof monitorFormSchema>;

export const DEFAULT_FORM: MonitorFormValues = { name: "", url: "", intervalSeconds: 60, timeoutSeconds: 10 };

export function formFromMonitor(m: Monitor): MonitorFormValues {
  return { name: m.name, url: m.url, intervalSeconds: m.intervalSeconds, timeoutSeconds: m.timeoutSeconds };
}

export function toInput(v: MonitorFormValues): MonitorInput {
  return { name: v.name.trim(), url: v.url.trim(), intervalSeconds: v.intervalSeconds, timeoutSeconds: v.timeoutSeconds };
}

const FIELD_MAP: Record<string, keyof MonitorFormValues> = {
  name: "name",
  url: "url",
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
  url: "URL",
  intervalSeconds: "Interval (s)",
  timeoutSeconds: "Timeout (s)",
};

export function changedFields(a: MonitorFormValues, b: MonitorFormValues): (keyof MonitorFormValues)[] {
  return (Object.keys(FIELD_LABELS) as (keyof MonitorFormValues)[]).filter((k) => String(a[k]).trim() !== String(b[k]).trim());
}

/** Three-way merge: the server's latest values plus only the fields this user edited since `base`. */
export function mergeEdits(base: MonitorFormValues, mine: MonitorFormValues, server: MonitorFormValues): MonitorFormValues {
  const merged = { ...server };
  for (const k of changedFields(base, mine)) {
    Object.assign(merged, { [k]: mine[k] });
  }
  return merged;
}
