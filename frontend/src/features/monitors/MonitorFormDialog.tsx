"use client";
import { zodResolver } from "@hookform/resolvers/zod";
import { GitCompareArrows, Loader2 } from "lucide-react";
import { useMemo, useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { ApiRequestError, asApiError } from "@/api/errors";
import type { Agent, Monitor } from "@/api/schemas";
import { isPrivateMonitor } from "@/api/schemas";
import { ErrorState } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useIdentity } from "@/identity/identity";
import { formatUtc } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useAgentsQuery } from "@/features/agents/queries";
import { useOwnerPermissions } from "@/features/shared/permissions";
import { MultiStepEditor } from "./MultiStepEditor";
import { useCreateMonitor, useUpdateMonitor } from "./mutations";
import {
  changedFields,
  DEFAULT_FORM,
  FIELD_LABELS,
  formFromMonitor,
  mapServerFields,
  mergeEdits,
  monitorFormSchema,
  toCreateInput,
  toPatchInput,
  type MonitorFormValues,
} from "./monitorForm";

export type MonitorDialogMode = { kind: "create" } | { kind: "edit"; monitor: Monitor };

// Mount only while open and key by target so each session starts fresh.
interface MonitorFormDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  mode: MonitorDialogMode;
  onSaved: (monitor: Monitor, created: boolean) => void;
}

type Conflict = { kind: "changed"; server: Monitor } | { kind: "deleted" };

function Field({
  id,
  label,
  error,
  help,
  children,
}: {
  id: string;
  label: string;
  error?: string;
  help?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {error ? (
        <p id={`${id}-error`} className="text-xs text-unhealthy-fg">
          {error}
        </p>
      ) : help ? (
        <p id={`${id}-help`} className="text-xs text-muted-foreground">
          {help}
        </p>
      ) : null}
    </div>
  );
}

function ConflictReview({
  conflict,
  base,
  mine,
  visibleFields,
  onReapply,
  onDiscard,
  busy,
}: {
  conflict: Extract<Conflict, { kind: "changed" }>;
  base: MonitorFormValues;
  mine: MonitorFormValues;
  visibleFields: (keyof MonitorFormValues)[];
  onReapply: (merged: MonitorFormValues) => void;
  onDiscard: () => void;
  busy: boolean;
}) {
  const server = formFromMonitor(conflict.server);
  const merged = mergeEdits(base, mine, server);
  const diff = new Set(changedFields(mine, server));
  return (
    <div role="alert" className="space-y-3 rounded-md border border-unknown/50 bg-unknown/8 p-3">
      <div className="flex items-start gap-2">
        <GitCompareArrows aria-hidden className="mt-0.5 size-4 shrink-0 text-unknown-fg" />
        <div className="text-sm">
          <p className="font-medium">This monitor was changed elsewhere</p>
          <p className="text-muted-foreground">
            The server now has version {conflict.server.version}, updated {formatUtc(conflict.server.updatedAt)}. Your edits were not
            saved. Review the differences and choose how to continue.
          </p>
        </div>
      </div>
      <div className="overflow-x-auto">
        <table className="w-full text-xs">
          <caption className="sr-only">Your values compared with the current server version</caption>
          <thead>
            <tr className="text-left text-muted-foreground">
              <th scope="col" className="py-1 pr-3 font-medium">Field</th>
              <th scope="col" className="py-1 pr-3 font-medium">Your edit</th>
              <th scope="col" className="py-1 pr-3 font-medium">Server (v{conflict.server.version})</th>
              <th scope="col" className="py-1 font-medium">If you apply</th>
            </tr>
          </thead>
          <tbody className="font-mono">
            {visibleFields.map((k) => (
              <tr key={k} className={cn("border-t border-unknown/20", diff.has(k) && "bg-unknown/10")}>
                <th scope="row" className="py-1 pr-3 text-left font-sans font-medium">
                  {FIELD_LABELS[k]}
                  {diff.has(k) && <span className="sr-only"> (differs)</span>}
                </th>
                <td className="max-w-48 truncate py-1 pr-3" title={String(mine[k])}>{String(mine[k])}</td>
                <td className="max-w-48 truncate py-1 pr-3" title={String(server[k])}>{String(server[k])}</td>
                <td className="max-w-48 truncate py-1" title={String(merged[k])}>{String(merged[k])}</td>
              </tr>
            ))}
            <tr className="border-t border-unknown/20">
              <th scope="row" className="py-1 pr-3 text-left font-sans font-medium">Paused</th>
              <td className="py-1 pr-3 text-muted-foreground">unchanged</td>
              <td className="py-1 pr-3">{conflict.server.enabled ? "no" : "yes"}</td>
              <td className="py-1">{conflict.server.enabled ? "no" : "yes"}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button type="button" size="sm" onClick={() => onReapply(merged)} disabled={busy}>
          {busy && <Loader2 aria-hidden className="animate-spin" />}
          Apply my edits to v{conflict.server.version}
        </Button>
        <Button type="button" size="sm" variant="outline" onClick={onDiscard} disabled={busy}>
          Discard my edits, load v{conflict.server.version}
        </Button>
      </div>
    </div>
  );
}

function selectableAgents(items: Agent[]): Agent[] {
  return items.filter((a) => a.status !== "revoked");
}

export function MonitorFormDialog({ open, onOpenChange, mode, onSaved }: MonitorFormDialogProps) {
  const { api } = useIdentity();
  const permissions = useOwnerPermissions();
  const create = useCreateMonitor();
  const update = useUpdateMonitor();
  const editing = mode.kind === "edit" ? mode.monitor : null;
  const privateEdit = editing ? isPrivateMonitor(editing) : false;
  const operatorTimingOnly = Boolean(editing && privateEdit && !permissions.canEditMonitorBinding);
  const canChoosePrivate = permissions.canCreatePrivateMonitor && !editing;
  const agentsQuery = useAgentsQuery("");
  const agents = useMemo(() => selectableAgents(agentsQuery.data?.items ?? []), [agentsQuery.data]);

  const [baseVersion, setBaseVersion] = useState(editing?.version ?? 1);
  const [base, setBase] = useState<MonitorFormValues>(() => (editing ? formFromMonitor(editing) : DEFAULT_FORM));
  const [conflict, setConflict] = useState<Conflict | null>(null);
  const [submitError, setSubmitError] = useState<unknown>(null);

  const form = useForm<MonitorFormValues>({
    resolver: zodResolver(monitorFormSchema),
    defaultValues: editing ? formFromMonitor(editing) : DEFAULT_FORM,
    mode: "onTouched",
  });
  const { register, handleSubmit, formState, reset, setError, getValues, control, setValue } = form;
  const errors = formState.errors;
  const execution = useWatch({ control, name: "execution" });
  const probeType = useWatch({ control, name: "probeType" });
  const stepsJson = useWatch({ control, name: "stepsJson" });
  const timeoutSeconds = useWatch({ control, name: "timeoutSeconds" });

  const visibleFields = useMemo(() => {
    if (operatorTimingOnly) return ["intervalSeconds", "timeoutSeconds"] as (keyof MonitorFormValues)[];
    if (execution === "private_agent") {
      return ["name", "agentId", "alias", "intervalSeconds", "timeoutSeconds"] as (keyof MonitorFormValues)[];
    }
    return ["name", "url", "intervalSeconds", "timeoutSeconds"] as (keyof MonitorFormValues)[];
  }, [execution, operatorTimingOnly]);

  async function save(values: MonitorFormValues, version: number) {
    setSubmitError(null);
    try {
      if (editing) {
        const saved = await update.mutateAsync({
          id: editing.id,
          version,
          input: toPatchInput(values, {
            includeBinding: permissions.canEditMonitorBinding || !privateEdit,
            includeName: !operatorTimingOnly,
          }),
        });
        onSaved(saved, false);
      } else {
        const saved = await create.mutateAsync(toCreateInput(values));
        onSaved(saved, true);
      }
    } catch (err) {
      const e = asApiError(err);
      if (e.kind === "validation") {
        const mapped = mapServerFields(e.fields);
        for (const m of mapped) setError(m.field, { type: "server", message: m.message });
        if (mapped.length === 0) setSubmitError(err);
        return;
      }
      if (e.kind === "conflict" && editing) {
        try {
          const latest = await api.getMonitor(editing.id);
          setConflict({ kind: "changed", server: latest });
        } catch (inner) {
          if (inner instanceof ApiRequestError && inner.error.kind === "not_found") setConflict({ kind: "deleted" });
          else setSubmitError(inner);
        }
        return;
      }
      if (e.kind === "not_found" && editing) {
        setConflict({ kind: "deleted" });
        return;
      }
      setSubmitError(err);
    }
  }

  const busy = create.isPending || update.isPending;
  const describedBy = (field: keyof MonitorFormValues, hasHelp = false) =>
    errors[field] ? `mf-${field}-error` : hasHelp ? `mf-${field}-help` : undefined;

  return (
    <Dialog open={open} onOpenChange={(o) => !busy && onOpenChange(o)}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{editing ? `Edit ${editing.name}` : "New monitor"}</DialogTitle>
          <DialogDescription>
            {editing
              ? operatorTimingOnly
                ? `Operator timing for version ${baseVersion}. Binding stays admin-managed.`
                : `Editing version ${baseVersion}. Execution mode cannot change after create.`
              : "Choose public HTTP or a private agent binding. Mode cannot be converted later."}
          </DialogDescription>
        </DialogHeader>

        <form
          id="monitor-form"
          noValidate
          className="space-y-4"
          onSubmit={handleSubmit((values) => save(values, baseVersion))}
        >
          {!operatorTimingOnly && (
            <Field id="mf-name" label="Name" error={errors.name?.message}>
              <Input
                id="mf-name"
                autoComplete="off"
                aria-invalid={errors.name ? true : undefined}
                aria-describedby={describedBy("name")}
                disabled={conflict !== null}
                {...register("name")}
              />
            </Field>
          )}

          {!editing && (
            <fieldset className="space-y-2" disabled={conflict !== null}>
              <legend className="text-sm font-medium">Execution</legend>
              <div className="grid gap-2 sm:grid-cols-2">
                <label className="flex cursor-pointer items-start gap-2 rounded-md border px-3 py-2 text-sm has-[:checked]:border-primary has-[:checked]:bg-primary/5">
                  <input
                    type="radio"
                    className="mt-1"
                    checked={execution === "public_http"}
                    onChange={() => setValue("execution", "public_http", { shouldValidate: true })}
                  />
                  <span>
                    <span className="font-medium">Public HTTP</span>
                    <span className="mt-0.5 block text-xs text-muted-foreground">Server probes an absolute URL.</span>
                  </span>
                </label>
                <label
                  className={cn(
                    "flex items-start gap-2 rounded-md border px-3 py-2 text-sm",
                    canChoosePrivate
                      ? "cursor-pointer has-[:checked]:border-primary has-[:checked]:bg-primary/5"
                      : "cursor-not-allowed opacity-60",
                  )}
                >
                  <input
                    type="radio"
                    className="mt-1"
                    checked={execution === "private_agent"}
                    disabled={!canChoosePrivate}
                    onChange={() => setValue("execution", "private_agent", { shouldValidate: true })}
                  />
                  <span>
                    <span className="font-medium">Private agent</span>
                    <span className="mt-0.5 block text-xs text-muted-foreground">
                      {canChoosePrivate
                        ? "Agent resolves a local alias. No URL is stored."
                        : "Admin only."}
                    </span>
                  </span>
                </label>
              </div>
            </fieldset>
          )}

          {editing && (
            <p className="rounded-md border bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
              Execution: {privateEdit ? "private agent" : "public HTTP"} (immutable)
            </p>
          )}

          {execution === "public_http" && !operatorTimingOnly && (
            <Field id="mf-probeType" label="Probe type" error={errors.probeType?.message} help="Non-HTTP probes run on the public worker only.">
              <select
                id="mf-probeType"
                className="flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs"
                aria-invalid={errors.probeType ? true : undefined}
                disabled={conflict !== null}
                {...register("probeType")}
              >
                <option value="http">HTTP</option>
                <option value="tcp">TCP</option>
                <option value="dns">DNS</option>
                <option value="tls_expiry">TLS expiry</option>
                <option value="http_assert">HTTP assert</option>
                <option value="multi_step">Multi-step</option>
              </select>
            </Field>
          )}

          {!operatorTimingOnly && execution === "public_http" && probeType === "tcp" && (
            <div className="grid grid-cols-2 gap-3">
              <Field id="mf-tcpHost" label="TCP host" error={errors.tcpHost?.message} help="Leave blank to use the URL host.">
                <Input id="mf-tcpHost" className="font-mono" disabled={conflict !== null} {...register("tcpHost")} />
              </Field>
              <Field id="mf-tcpPort" label="TCP port" error={errors.tcpPort?.message}>
                <Input id="mf-tcpPort" type="number" min={1} max={65535} className="font-mono" disabled={conflict !== null} {...register("tcpPort", { valueAsNumber: true })} />
              </Field>
            </div>
          )}
          {!operatorTimingOnly && execution === "public_http" && probeType === "dns" && (
            <div className="grid grid-cols-2 gap-3">
              <Field id="mf-dnsName" label="DNS name" error={errors.dnsName?.message}>
                <Input id="mf-dnsName" className="font-mono" disabled={conflict !== null} {...register("dnsName")} />
              </Field>
              <Field id="mf-dnsQType" label="Query type" error={errors.dnsQType?.message}>
                <select id="mf-dnsQType" className="flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm" disabled={conflict !== null} {...register("dnsQType")}>
                  <option value="A">A</option>
                  <option value="AAAA">AAAA</option>
                  <option value="BOTH">BOTH</option>
                </select>
              </Field>
            </div>
          )}
          {!operatorTimingOnly && execution === "public_http" && probeType === "tls_expiry" && (
            <div className="grid grid-cols-3 gap-3">
              <Field id="mf-tlsHost" label="TLS host" error={errors.tlsHost?.message}>
                <Input id="mf-tlsHost" className="font-mono" disabled={conflict !== null} {...register("tlsHost")} />
              </Field>
              <Field id="mf-tlsPort" label="Port" error={errors.tlsPort?.message}>
                <Input id="mf-tlsPort" type="number" className="font-mono" disabled={conflict !== null} {...register("tlsPort", { valueAsNumber: true })} />
              </Field>
              <Field id="mf-tlsWarnDays" label="Warn within (days)" error={errors.tlsWarnDays?.message}>
                <Input id="mf-tlsWarnDays" type="number" className="font-mono" disabled={conflict !== null} {...register("tlsWarnDays", { valueAsNumber: true })} />
              </Field>
            </div>
          )}
          {!operatorTimingOnly && execution === "public_http" && probeType === "http_assert" && (
            <div className="grid gap-3">
              <Field id="mf-assertExpectStatus" label="Expected status" error={errors.assertExpectStatus?.message}>
                <Input id="mf-assertExpectStatus" type="number" className="font-mono" disabled={conflict !== null} {...register("assertExpectStatus", { valueAsNumber: true })} />
              </Field>
              <Field id="mf-assertJsonPath" label="JSON path" error={errors.assertJsonPath?.message} help="Bounded dotted path, for example status.">
                <Input id="mf-assertJsonPath" className="font-mono" disabled={conflict !== null} {...register("assertJsonPath")} />
              </Field>
              <Field id="mf-assertJsonEquals" label="JSON equals" error={errors.assertJsonEquals?.message}>
                <Input id="mf-assertJsonEquals" className="font-mono" disabled={conflict !== null} {...register("assertJsonEquals")} />
              </Field>
            </div>
          )}
          {!operatorTimingOnly && execution === "public_http" && probeType === "multi_step" && (
            <MultiStepEditor
              value={stepsJson}
              timeoutSeconds={timeoutSeconds || 10}
              disabled={conflict !== null}
              error={errors.stepsJson?.message}
              onChange={(next) => setValue("stepsJson", next, { shouldDirty: true, shouldValidate: true })}
            />
          )}
          {!operatorTimingOnly && (execution === "public_http" ? probeType === "http" : true) && (
            <div className="grid gap-3 rounded-md border p-3">
              <p className="text-xs text-muted-foreground">Optional extra location. Results stay independent; the console never averages them.</p>
              <Field id="mf-extraAgentId" label="Additional agent ID" error={errors.extraAgentId?.message}>
                <Input id="mf-extraAgentId" className="font-mono" disabled={conflict !== null} {...register("extraAgentId")} />
              </Field>
              <Field id="mf-extraAgentAlias" label="Additional agent alias" error={errors.extraAgentAlias?.message}>
                <Input id="mf-extraAgentAlias" className="font-mono" disabled={conflict !== null} {...register("extraAgentAlias")} />
              </Field>
            </div>
          )}

          {!operatorTimingOnly && execution === "public_http" && (
            <Field
              id="mf-url"
              label="URL"
              error={errors.url?.message}
              help="Absolute http(s) URL. The server rejects private, loopback and metadata destinations."
            >
              <Input
                id="mf-url"
                type="url"
                inputMode="url"
                autoComplete="off"
                spellCheck={false}
                placeholder="https://"
                className="font-mono"
                aria-invalid={errors.url ? true : undefined}
                aria-describedby={describedBy("url", true)}
                disabled={conflict !== null}
                {...register("url")}
              />
            </Field>
          )}

          {!operatorTimingOnly && execution === "private_agent" && (
            <>
              <Field
                id="mf-agentId"
                label="Agent"
                error={errors.agentId?.message}
                help="Same-owner agent. Revoked agents cannot be selected."
              >
                <select
                  id="mf-agentId"
                  className="flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-50"
                  aria-invalid={errors.agentId ? true : undefined}
                  aria-describedby={describedBy("agentId", true)}
                  disabled={conflict !== null || agentsQuery.isPending}
                  {...register("agentId")}
                >
                  <option value="">Select an agent</option>
                  {agents.map((agent) => (
                    <option key={agent.id} value={agent.id}>
                      {agent.name} ({agent.status})
                    </option>
                  ))}
                </select>
              </Field>
              <Field
                id="mf-alias"
                label="Local alias"
                error={errors.alias?.message}
                help="1–64 characters: letters, digits, underscore or hyphen. Typed manually; not a URL."
              >
                <Input
                  id="mf-alias"
                  autoComplete="off"
                  spellCheck={false}
                  className="font-mono"
                  aria-invalid={errors.alias ? true : undefined}
                  aria-describedby={describedBy("alias", true)}
                  disabled={conflict !== null}
                  {...register("alias")}
                />
              </Field>
            </>
          )}

          <div className="grid grid-cols-2 gap-3">
            <Field id="mf-intervalSeconds" label="Interval (seconds)" error={errors.intervalSeconds?.message} help="Minimum 30.">
              <Input
                id="mf-intervalSeconds"
                type="number"
                min={30}
                step={1}
                inputMode="numeric"
                className="font-mono"
                aria-invalid={errors.intervalSeconds ? true : undefined}
                aria-describedby={describedBy("intervalSeconds", true)}
                disabled={conflict !== null}
                {...register("intervalSeconds", { valueAsNumber: true })}
              />
            </Field>
            <Field id="mf-timeoutSeconds" label="Timeout (seconds)" error={errors.timeoutSeconds?.message} help="1 to 60, at most the interval.">
              <Input
                id="mf-timeoutSeconds"
                type="number"
                min={1}
                max={60}
                step={1}
                inputMode="numeric"
                className="font-mono"
                aria-invalid={errors.timeoutSeconds ? true : undefined}
                aria-describedby={describedBy("timeoutSeconds", true)}
                disabled={conflict !== null}
                {...register("timeoutSeconds", { valueAsNumber: true })}
              />
            </Field>
          </div>

          {conflict?.kind === "changed" && (
            <ConflictReview
              conflict={conflict}
              base={base}
              mine={getValues()}
              visibleFields={visibleFields}
              busy={busy}
              onReapply={(merged) => {
                const version = conflict.server.version;
                reset(merged);
                setBase(formFromMonitor(conflict.server));
                setBaseVersion(version);
                setConflict(null);
                void save(merged, version);
              }}
              onDiscard={() => {
                const latest = formFromMonitor(conflict.server);
                reset(latest);
                setBase(latest);
                setBaseVersion(conflict.server.version);
                setConflict(null);
              }}
            />
          )}
          {conflict?.kind === "deleted" && (
            <div role="alert" className="rounded-md border border-unhealthy/40 bg-unhealthy/8 p-3 text-sm">
              This monitor no longer exists. It was deleted elsewhere, so your edits cannot be saved.
            </div>
          )}
          {submitError !== null && (
            <ErrorState compact error={submitError} />
          )}
        </form>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
            {conflict?.kind === "deleted" ? "Close" : "Cancel"}
          </Button>
          {conflict === null && (
            <Button type="submit" form="monitor-form" disabled={busy}>
              {busy && <Loader2 aria-hidden className="animate-spin" />}
              {editing ? "Save changes" : "Create monitor"}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
