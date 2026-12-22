"use client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { queryKeys } from "@/api/queryKeys";
import { ErrorState, PanelSkeleton } from "@/components/states/States";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Panel } from "@/components/layout/Panel";
import { useIdentity } from "@/identity/identity";
import { useOwnerPermissions } from "@/features/shared/permissions";

/** Owner-scoped sealed secrets. Plaintext is sent once and never displayed again. */
export function SecretsPanel() {
  const { ownerId, api } = useIdentity();
  const { canOperate } = useOwnerPermissions();
  const qc = useQueryClient();
  const list = useQuery({
    queryKey: queryKeys.secrets(ownerId),
    queryFn: ({ signal }) => api.listSecrets(signal),
  });
  const [name, setName] = useState("");
  const [value, setValue] = useState("");
  const create = useMutation({
    mutationFn: () => api.createSecret(name.trim(), value),
    onSuccess: () => {
      setName("");
      setValue("");
      void qc.invalidateQueries({ queryKey: queryKeys.secrets(ownerId) });
    },
  });
  const remove = useMutation({
    mutationFn: ({ id, version }: { id: string; version: number }) => api.deleteSecret(id, version),
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.secrets(ownerId) }),
  });

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!name.trim() || !value) return;
    create.mutate();
  }

  return (
    <Panel
      title="Sealed secrets"
      description="Opaque IDs only. Values are sealed at rest and never shown in history, logs, or this list."
      className="xl:col-span-2"
    >
      {list.isPending ? (
        <PanelSkeleton rows={3} label="Loading secrets" />
      ) : list.isError ? (
        <ErrorState error={list.error} onRetry={() => void list.refetch()} />
      ) : (
        <ul className="mb-4 space-y-2 text-sm">
          {(list.data?.items ?? []).length === 0 ? (
            <li className="text-muted-foreground">No secrets stored for this owner.</li>
          ) : (
            (list.data?.items ?? []).map((s) => (
              <li key={s.id} className="flex flex-wrap items-center justify-between gap-2 rounded-md border px-3 py-2">
                <span>
                  <span className="font-medium">{s.name}</span>{" "}
                  <span className="font-mono text-xs text-muted-foreground">{s.id}</span>
                </span>
                {canOperate && (
                  <Button size="sm" variant="outline" onClick={() => remove.mutate({ id: s.id, version: s.version })}>
                    Delete
                  </Button>
                )}
              </li>
            ))
          )}
        </ul>
      )}
      {canOperate && (
        <form onSubmit={submit} className="grid gap-3 sm:grid-cols-3" noValidate>
          <div className="space-y-1.5">
            <Label htmlFor="secret-name">Name</Label>
            <Input id="secret-name" value={name} onChange={(e) => setName(e.target.value)} autoComplete="off" />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="secret-value">Value</Label>
            <Input
              id="secret-value"
              type="password"
              value={value}
              onChange={(e) => setValue(e.target.value)}
              autoComplete="new-password"
            />
          </div>
          <div className="flex items-end">
            <Button type="submit" disabled={create.isPending}>
              Store secret
            </Button>
          </div>
        </form>
      )}
      {create.isError && <ErrorState compact error={create.error} />}
    </Panel>
  );
}
