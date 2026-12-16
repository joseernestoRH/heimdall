import { useQuery } from "@tanstack/react-query";
import { queryKeys } from "@/api/queryKeys";
import type { OwnerRole } from "@/api/schemas";
import { useIdentity } from "@/identity/identity";

export interface OwnerPermissions {
  role: OwnerRole;
  /** Create/delete monitors, create/rebind private monitors, manage agents. */
  canAdmin: boolean;
  /** Pause/resume and edit timing (and public monitor fields when not private). */
  canOperate: boolean;
  canCreatePublicMonitor: boolean;
  canCreatePrivateMonitor: boolean;
  canManageAgents: boolean;
  canEditMonitorBinding: boolean;
  canDeleteMonitor: boolean;
}

function permissionsFor(role: OwnerRole): OwnerPermissions {
  const canAdmin = role === "admin";
  const canOperate = role === "admin" || role === "operator";
  return {
    role,
    canAdmin,
    canOperate,
    canCreatePublicMonitor: canOperate,
    canCreatePrivateMonitor: canAdmin,
    canManageAgents: canAdmin,
    canEditMonitorBinding: canAdmin,
    canDeleteMonitor: canAdmin,
  };
}

/**
 * Resolves the caller's role for the active owner.
 * Dev-owner mode matches the backend grant (admin). OIDC uses GET /me and
 * scopes the result to the current owner; missing membership is treated as viewer.
 */
export function useOwnerPermissions(): OwnerPermissions & { loading: boolean } {
  const { ownerId, api, switching, mode, subject } = useIdentity();
  const memberships = useQuery({
    queryKey: queryKeys.role(ownerId, subject),
    queryFn: ({ signal }) => api.memberships(signal),
    enabled: mode === "oidc" && !switching,
    staleTime: 30_000,
  });

  if (mode !== "oidc") {
    return { ...permissionsFor("admin"), loading: false };
  }

  const grant = memberships.data?.owners.find((o) => o.ownerId === ownerId)?.role;
  return {
    ...permissionsFor(grant ?? "viewer"),
    loading: memberships.isPending || switching,
  };
}
