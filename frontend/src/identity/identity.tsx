"use client";

import { useQueryClient } from "@tanstack/react-query";
import { createContext, use, useCallback, useMemo, useState, useTransition, type ReactNode } from "react";
import { createApiClient, type ApiClient } from "@/api/client";
import { isDevRuntime } from "@/lib/isDev";
import { switchDevOwner } from "./actions";
import { ownerIdSchema } from "./identity-schema";
import { ProductionBlocked } from "./ProductionBlocked";

export { ownerIdSchema } from "./identity-schema";

interface IdentityValue {
  ownerId: string;
  api: ApiClient;
  switchOwner: (next: string) => Promise<void>;
}

const IdentityContext = createContext<IdentityValue | null>(null);

function DevIdentityProvider({ initialOwnerId, children }: { initialOwnerId: string; children: ReactNode }) {
  const queryClient = useQueryClient();
  const [ownerId, setOwnerId] = useState(() => ownerIdSchema.parse(initialOwnerId));
  const [, startTransition] = useTransition();

  const switchOwner = useCallback(
    async (next: string) => {
      const parsed = ownerIdSchema.parse(next);
      if (parsed === ownerId) return;
      const result = await switchDevOwner(parsed);
      if (!result.ok) throw new Error(result.message);
      // Drop every cached response and in-flight request of the previous
      // identity before any component renders under the new one.
      await queryClient.cancelQueries();
      queryClient.clear();
      startTransition(() => setOwnerId(result.ownerId));
    },
    [ownerId, queryClient],
  );

  // Browser traffic goes through the Next.js proxy, which injects the owner
  // header from the httpOnly cookie. The client still receives ownerId so
  // query keys stay owner-scoped (AC-09).
  const value = useMemo(() => ({ ownerId, api: createApiClient(ownerId), switchOwner }), [ownerId, switchOwner]);
  return <IdentityContext value={value}>{children}</IdentityContext>;
}

/** Production identity (OIDC/RBAC) is T010. Until then production is blocked. */
export function IdentityProvider({ initialOwnerId, children }: { initialOwnerId: string; children: ReactNode }) {
  if (!isDevRuntime()) {
    return <ProductionBlocked />;
  }
  return <DevIdentityProvider initialOwnerId={initialOwnerId}>{children}</DevIdentityProvider>;
}

export function useIdentity(): IdentityValue {
  const value = use(IdentityContext);
  if (!value) throw new Error("useIdentity must be used inside IdentityProvider");
  return value;
}

export function TestIdentityProvider({
  ownerId,
  api,
  children,
}: {
  ownerId: string;
  api: ApiClient;
  children: ReactNode;
}) {
  const value = useMemo(
    () => ({ ownerId, api, switchOwner: async () => undefined }),
    [ownerId, api],
  );
  return <IdentityContext value={value}>{children}</IdentityContext>;
}
