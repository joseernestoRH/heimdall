import { useMutation, useQueryClient } from "@tanstack/react-query";
import { queryKeys } from "@/api/queryKeys";
import type { Agent, Enrollment } from "@/api/schemas";
import { useIdentity } from "@/identity/identity";

function useInvalidateAgents() {
  const { ownerId, switching } = useIdentity();
  const client = useQueryClient();
  return (agent?: Agent) => {
    if (switching) return;
    if (agent) client.setQueryData(queryKeys.agent(ownerId, agent.id), agent);
    void client.invalidateQueries({ queryKey: queryKeys.agents(ownerId) });
    void client.invalidateQueries({ queryKey: queryKeys.owner(ownerId) });
  };
}

export function useCreateAgent() {
  const { api, ownerId, switching } = useIdentity();
  const invalidate = useInvalidateAgents();
  const started = ownerId;
  return useMutation({
    mutationFn: async (name: string) => {
      if (switching) throw new Error("Identity switch in progress.");
      return api.createAgent(name);
    },
    onSuccess: (agent) => {
      if (switching || started !== ownerId) return;
      invalidate(agent);
    },
  });
}

export function useRevokeAgent() {
  const { api, ownerId, switching } = useIdentity();
  const invalidate = useInvalidateAgents();
  const started = ownerId;
  return useMutation({
    mutationFn: async (id: string) => {
      if (switching) throw new Error("Identity switch in progress.");
      return api.revokeAgent(id);
    },
    onSuccess: (agent) => {
      if (switching || started !== ownerId) return;
      invalidate(agent);
    },
  });
}

/**
 * Enrollment tokens are sensitive and one-shot. The mutation never writes the
 * token into React Query; the caller must keep it in local component state only.
 */
export function useCreateEnrollment() {
  const { api, switching } = useIdentity();
  return useMutation({
    mutationFn: async (id: string): Promise<Enrollment> => {
      if (switching) throw new Error("Identity switch in progress.");
      return api.createEnrollment(id);
    },
  });
}
