import { useMutation, useQueryClient } from "@tanstack/react-query";
import { queryKeys } from "@/api/queryKeys";
import type { Monitor, MonitorInput, MonitorPatch } from "@/api/schemas";
import { useIdentity } from "@/identity/identity";

function useInvalidateOwner() {
  const { ownerId, switching } = useIdentity();
  const client = useQueryClient();
  return (monitor?: Monitor) => {
    if (switching) return;
    if (monitor) client.setQueryData(queryKeys.monitor(ownerId, monitor.id), monitor);
    void client.invalidateQueries({ queryKey: queryKeys.owner(ownerId) });
    void client.invalidateQueries({ queryKey: queryKeys.agents(ownerId) });
  };
}

export function useCreateMonitor() {
  const { api, ownerId, switching } = useIdentity();
  const invalidate = useInvalidateOwner();
  const started = ownerId;
  return useMutation({
    mutationFn: async (input: MonitorInput) => {
      if (switching) throw new Error("Identity switch in progress.");
      return api.createMonitor(input);
    },
    onSuccess: (m) => {
      if (switching || started !== ownerId) return;
      invalidate(m);
    },
  });
}

export function useUpdateMonitor() {
  const { api, ownerId, switching } = useIdentity();
  const invalidate = useInvalidateOwner();
  const started = ownerId;
  return useMutation({
    mutationFn: async (v: { id: string; version: number; input: MonitorPatch }) => {
      if (switching) throw new Error("Identity switch in progress.");
      return api.patchMonitor(v.id, v.version, v.input);
    },
    onSuccess: (m) => {
      if (switching || started !== ownerId) return;
      invalidate(m);
    },
  });
}

export function useSetEnabled() {
  const { api, ownerId, switching } = useIdentity();
  const invalidate = useInvalidateOwner();
  const started = ownerId;
  return useMutation({
    mutationFn: async (v: { id: string; version: number; enabled: boolean }) => {
      if (switching) throw new Error("Identity switch in progress.");
      return api.patchMonitor(v.id, v.version, { enabled: v.enabled });
    },
    onSuccess: (m) => {
      if (switching || started !== ownerId) return;
      invalidate(m);
    },
    onError: () => {
      if (switching || started !== ownerId) return;
      invalidate();
    },
  });
}

export function useDeleteMonitor() {
  const { api, ownerId, switching } = useIdentity();
  const client = useQueryClient();
  const started = ownerId;
  return useMutation({
    mutationFn: async (v: { id: string; version: number }) => {
      if (switching) throw new Error("Identity switch in progress.");
      return api.deleteMonitor(v.id, v.version);
    },
    onSuccess: (_d, v) => {
      if (switching || started !== ownerId) return;
      client.removeQueries({ queryKey: queryKeys.monitor(ownerId, v.id) });
      void client.invalidateQueries({ queryKey: queryKeys.owner(ownerId) });
    },
  });
}
