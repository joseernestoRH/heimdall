import { useQuery } from "@tanstack/react-query";
import { queryKeys } from "@/api/queryKeys";
import { useIdentity } from "@/identity/identity";
import { pollingOptions } from "@/lib/query";

export function useAgentsQuery(cursor: string) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: [...queryKeys.agents(ownerId), cursor],
    queryFn: ({ signal }) => api.listAgents({ cursor: cursor || undefined, limit: 50 }, signal),
    enabled: !switching,
    ...pollingOptions,
  });
}

export function useAgentQuery(agentId: string) {
  const { ownerId, api, switching } = useIdentity();
  return useQuery({
    queryKey: queryKeys.agent(ownerId, agentId),
    queryFn: ({ signal }) => api.getAgent(agentId, signal),
    enabled: Boolean(agentId) && !switching,
    ...pollingOptions,
  });
}
