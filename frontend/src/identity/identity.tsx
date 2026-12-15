import { useQueryClient } from "@tanstack/react-query";
import { createContext, use, useCallback, useMemo, useState, type ReactNode } from "react";
import { z } from "zod";
import { createApiClient, type ApiClient } from "@/api/client";
import { ProductionBlocked } from "./ProductionBlocked";

export const ownerIdSchema = z
  .string()
  .trim()
  .regex(/^[A-Za-z0-9._-]{1,64}$/, "Use 1-64 letters, digits, dot, dash or underscore.");

const STORAGE_KEY = "heimdall.dev.owner";

interface IdentityValue {
  ownerId: string;
  api: ApiClient;
  switchOwner: (next: string) => void;
}

const IdentityContext = createContext<IdentityValue | null>(null);

function initialOwner(): string {
  const stored = ownerIdSchema.safeParse(sessionStorage.getItem(STORAGE_KEY));
  return stored.success ? stored.data : "dev-owner";
}

function DevIdentityProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();
  const [ownerId, setOwnerId] = useState(initialOwner);

  const switchOwner = useCallback(
    (next: string) => {
      const parsed = ownerIdSchema.parse(next);
      if (parsed === ownerId) return;
      // Drop every cached response and in-flight request of the previous
      // identity before any component renders under the new one.
      void queryClient.cancelQueries();
      queryClient.clear();
      sessionStorage.setItem(STORAGE_KEY, parsed);
      setOwnerId(parsed);
    },
    [ownerId, queryClient],
  );

  const value = useMemo(() => ({ ownerId, api: createApiClient(ownerId), switchOwner }), [ownerId, switchOwner]);
  return <IdentityContext value={value}>{children}</IdentityContext>;
}

// Production identity (OIDC/RBAC) is delivered by T010. Until then a
// production build renders a blocked screen and never calls the API.
export function IdentityProvider({ children }: { children: ReactNode }) {
  if (import.meta.env.DEV) {
    return <DevIdentityProvider>{children}</DevIdentityProvider>;
  }
  return <ProductionBlocked />;
}

export function useIdentity(): IdentityValue {
  const value = use(IdentityContext);
  if (!value) throw new Error("useIdentity must be used inside IdentityProvider");
  return value;
}

export function TestIdentityProvider({ ownerId, api, children }: { ownerId: string; api: ApiClient; children: ReactNode }) {
  const value = useMemo(() => ({ ownerId, api, switchOwner: () => undefined }), [ownerId, api]);
  return <IdentityContext value={value}>{children}</IdentityContext>;
}
