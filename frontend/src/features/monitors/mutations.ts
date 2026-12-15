import { useMutation, useQueryClient } from "@tanstack/react-query";
import { queryKeys } from "@/api/queryKeys";
import type { Monitor, MonitorInput } from "@/api/schemas";
import { useIdentity } from "@/identity/identity";

function useInvalidateOwner() {
  const { ownerId } = useIdentity();
  const client = useQueryClient();
  return (monitor?: Monitor) => {
    if (monitor) client.setQueryData(queryKeys.monitor(ownerId, monitor.id), monitor);
    return client.invalidateQueries({ queryKey: queryKeys.owner(ownerId) });
  };
}

export function useCreateMonitor() {
  const { api } = useIdentity();
  const invalidate = useInvalidateOwner();
  return useMutation({
    mutationFn: (input: MonitorInput) => api.createMonitor(input),
    onSuccess: (m) => invalidate(m),
  });
}

export function useUpdateMonitor() {
  const { api } = useIdentity();
  const invalidate = useInvalidateOwner();
  return useMutation({
    mutationFn: (v: { id: string; version: number; input: MonitorInput }) => api.patchMonitor(v.id, v.version, v.input),
    onSuccess: (m) => invalidate(m),
  });
}

export function useSetEnabled() {
  const { api } = useIdentity();
  const invalidate = useInvalidateOwner();
  return useMutation({
    mutationFn: (v: { id: string; version: number; enabled: boolean }) =>
      api.patchMonitor(v.id, v.version, { enabled: v.enabled }),
    onSuccess: (m) => invalidate(m),
    onError: () => invalidate(),
  });
}

export function useDeleteMonitor() {
  const { api, ownerId } = useIdentity();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (v: { id: string; version: number }) => api.deleteMonitor(v.id, v.version),
    onSuccess: (_d, v) => {
      client.removeQueries({ queryKey: queryKeys.monitor(ownerId, v.id) });
      return client.invalidateQueries({ queryKey: queryKeys.owner(ownerId) });
    },
  });
}
