"use client";
import { Loader2, MoreHorizontal, Pause, Pencil, Play, Trash2 } from "lucide-react";
import { useState } from "react";
import { ApiRequestError, asApiError } from "@/api/errors";
import type { Monitor } from "@/api/schemas";
import { useNotice } from "@/components/states/Notice";
import { ErrorState } from "@/components/states/States";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useIdentity } from "@/identity/identity";
import { useOwnerPermissions } from "@/features/shared/permissions";
import { useDeleteMonitor, useSetEnabled } from "./mutations";

type Pending = { kind: "toggle"; enable: boolean } | { kind: "delete" };

interface MonitorActionsProps {
  monitor: Monitor;
  onEdit: (monitor: Monitor) => void;
  onDeleted?: () => void;
  layout?: "menu" | "buttons";
}

export function MonitorActions({ monitor, onEdit, onDeleted, layout = "menu" }: MonitorActionsProps) {
  const { api } = useIdentity();
  const { notify } = useNotice();
  const permissions = useOwnerPermissions();
  const setEnabled = useSetEnabled();
  const remove = useDeleteMonitor();
  const [pending, setPending] = useState<Pending | null>(null);
  const [target, setTarget] = useState<Monitor>(monitor);
  const [error, setError] = useState<unknown>(null);
  const [staleNote, setStaleNote] = useState<string | null>(null);
  const busy = setEnabled.isPending || remove.isPending;

  if (!permissions.canOperate) return null;

  function open(p: Pending) {
    setTarget(monitor);
    setError(null);
    setStaleNote(null);
    setPending(p);
  }

  async function handleConflict(err: unknown) {
    if (asApiError(err).kind !== "conflict") {
      setError(err);
      return;
    }
    try {
      const latest = await api.getMonitor(monitor.id);
      setTarget(latest);
      setStaleNote(
        `This monitor changed elsewhere (now version ${latest.version}${latest.enabled ? "" : ", paused"}). Nothing was changed. Review and confirm again.`,
      );
    } catch (inner) {
      if (inner instanceof ApiRequestError && inner.error.kind === "not_found") {
        setStaleNote("This monitor was deleted elsewhere.");
      } else {
        setError(inner);
      }
    }
  }

  async function confirm() {
    if (!pending) return;
    setError(null);
    try {
      if (pending.kind === "toggle") {
        await setEnabled.mutateAsync({ id: target.id, version: target.version, enabled: pending.enable });
        notify(pending.enable ? `Resumed ${target.name}.` : `Paused ${target.name}.`);
      } else {
        await remove.mutateAsync({ id: target.id, version: target.version });
        notify(`Deleted ${target.name}.`);
        onDeleted?.();
      }
      setPending(null);
    } catch (err) {
      await handleConflict(err);
    }
  }

  const toggleLabel = monitor.enabled ? "Pause" : "Resume";
  const ToggleIcon = monitor.enabled ? Pause : Play;
  const canDelete = permissions.canDeleteMonitor;

  const triggers =
    layout === "buttons" ? (
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" onClick={() => onEdit(monitor)}>
          <Pencil aria-hidden /> Edit
        </Button>
        <Button size="sm" variant="outline" onClick={() => open({ kind: "toggle", enable: !monitor.enabled })}>
          <ToggleIcon aria-hidden /> {toggleLabel}
        </Button>
        {canDelete && (
          <Button size="sm" variant="outline" className="text-unhealthy-fg" onClick={() => open({ kind: "delete" })}>
            <Trash2 aria-hidden /> Delete
          </Button>
        )}
      </div>
    ) : (
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon" className="size-8" aria-label={`Actions for ${monitor.name}`}>
            <MoreHorizontal aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={() => onEdit(monitor)}>
            <Pencil aria-hidden /> Edit
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => open({ kind: "toggle", enable: !monitor.enabled })}>
            <ToggleIcon aria-hidden /> {toggleLabel}
          </DropdownMenuItem>
          {canDelete && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem variant="destructive" onSelect={() => open({ kind: "delete" })}>
                <Trash2 aria-hidden /> Delete
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    );

  const title =
    pending?.kind === "delete"
      ? `Delete ${target.name}?`
      : pending?.enable
        ? `Resume ${target.name}?`
        : `Pause ${target.name}?`;
  const description =
    pending?.kind === "delete"
      ? "The monitor is removed and no further checks run. Its incident history remains; check history expires with retention. This cannot be undone."
      : pending?.enable
        ? "Checks are scheduled again from now. Paused time is never counted as downtime."
        : "No checks run while paused. The paused period produces no samples and is not counted in uptime.";
  const deletedElsewhere = staleNote === "This monitor was deleted elsewhere.";

  return (
    <>
      {triggers}
      <AlertDialog open={pending !== null} onOpenChange={(o) => !busy && !o && setPending(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{title}</AlertDialogTitle>
            <AlertDialogDescription>{description}</AlertDialogDescription>
          </AlertDialogHeader>
          {staleNote && (
            <p role="alert" className="rounded-md border border-unknown/50 bg-unknown/8 p-3 text-sm">
              {staleNote}
            </p>
          )}
          {error !== null && <ErrorState compact error={error} />}
          <AlertDialogFooter>
            <AlertDialogCancel disabled={busy}>{deletedElsewhere ? "Close" : "Cancel"}</AlertDialogCancel>
            {!deletedElsewhere && (
              <Button
                variant={pending?.kind === "delete" ? "destructive" : "default"}
                onClick={() => void confirm()}
                disabled={busy}
              >
                {busy && <Loader2 aria-hidden className="animate-spin" />}
                {pending?.kind === "delete" ? "Delete monitor" : pending?.enable ? "Resume monitor" : "Pause monitor"}
              </Button>
            )}
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
