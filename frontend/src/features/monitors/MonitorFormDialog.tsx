"use client";
import { zodResolver } from "@hookform/resolvers/zod";
import { GitCompareArrows, Loader2 } from "lucide-react";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { ApiRequestError, asApiError } from "@/api/errors";
import type { Monitor } from "@/api/schemas";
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
import { useCreateMonitor, useUpdateMonitor } from "./mutations";
import {
  changedFields,
  DEFAULT_FORM,
  FIELD_LABELS,
  formFromMonitor,
  mapServerFields,
  mergeEdits,
  monitorFormSchema,
  toInput,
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
  onReapply,
  onDiscard,
  busy,
}: {
  conflict: Extract<Conflict, { kind: "changed" }>;
  base: MonitorFormValues;
  mine: MonitorFormValues;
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
            {(Object.keys(FIELD_LABELS) as (keyof MonitorFormValues)[]).map((k) => (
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

export function MonitorFormDialog({ open, onOpenChange, mode, onSaved }: MonitorFormDialogProps) {
  const { api } = useIdentity();
  const create = useCreateMonitor();
  const update = useUpdateMonitor();
  const editing = mode.kind === "edit" ? mode.monitor : null;
  const [baseVersion, setBaseVersion] = useState(editing?.version ?? 1);
  const [base, setBase] = useState<MonitorFormValues>(() => (editing ? formFromMonitor(editing) : DEFAULT_FORM));
  const [conflict, setConflict] = useState<Conflict | null>(null);
  const [submitError, setSubmitError] = useState<unknown>(null);

  const form = useForm<MonitorFormValues>({
    resolver: zodResolver(monitorFormSchema),
    defaultValues: editing ? formFromMonitor(editing) : DEFAULT_FORM,
    mode: "onTouched",
  });
  const { register, handleSubmit, formState, reset, setError, getValues } = form;
  const errors = formState.errors;
  async function save(values: MonitorFormValues, version: number) {
    setSubmitError(null);
    try {
      if (editing) {
        const saved = await update.mutateAsync({ id: editing.id, version, input: toInput(values) });
        onSaved(saved, false);
      } else {
        const saved = await create.mutateAsync(toInput(values));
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
              ? `Editing version ${baseVersion}. Changes apply from the next scheduled check.`
              : "Heimdall checks the URL on the interval you choose and records status and latency."}
          </DialogDescription>
        </DialogHeader>

        <form
          id="monitor-form"
          noValidate
          className="space-y-4"
          onSubmit={handleSubmit((values) => save(values, baseVersion))}
        >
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