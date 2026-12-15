"use client";

import { useQueryClient } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import {
  createContext,
  use,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { flushSync } from "react-dom";
import { createApiClient, type ApiClient } from "@/api/client";
import { isDevRuntime } from "@/lib/isDev";
import { switchDevOwner } from "./actions";
import { ownerIdSchema } from "./identity-schema";
import { LoginGate } from "./LoginGate";
import { switchOidcOwner } from "./oidc/actions";
import { ProductionBlocked } from "./ProductionBlocked";

export { ownerIdSchema } from "./identity-schema";

const IDENTITY_CHANNEL = "heimdall.dev.identity";

interface IdentityValue {
  ownerId: string;
  api: ApiClient;
  switchOwner: (next: string) => Promise<void>;
  switching: boolean;
  mode: "dev" | "oidc";
  owners: readonly string[];
  subject: string | null;
  email: string | null;
}

export type IdentityMode = "dev" | "oidc" | "none";

const IdentityContext = createContext<IdentityValue | null>(null);

function DevIdentityProvider({ initialOwnerId, children }: { initialOwnerId: string; children: ReactNode }) {
  const queryClient = useQueryClient();
  const router = useRouter();
  const [ownerId, setOwnerId] = useState(() => ownerIdSchema.parse(initialOwnerId));
  const [switching, setSwitching] = useState(false);
  const ownerRef = useRef(ownerId);
  const switchGen = useRef(0);

  useEffect(() => {
    ownerRef.current = ownerId;
  }, [ownerId]);

  const applyOwner = useCallback(
    async (next: string, persistCookie: boolean) => {
      const parsed = ownerIdSchema.parse(next);
      if (parsed === ownerRef.current && !persistCookie) return;
      const gen = ++switchGen.current;
      // Paint pointer-events-none before any await so a same-tick Monitors
      // click (e2e regression) cannot navigate and abort the cookie write.
      flushSync(() => setSwitching(true));
      try {
        // Cancel and clear under the current identity before the cookie moves,
        // so in-flight fetches cannot land under the wrong query key.
        await queryClient.cancelQueries();
        queryClient.clear();
        if (persistCookie) {
          const result = await switchDevOwner(parsed);
          if (!result.ok) throw new Error(result.message);
          if (gen !== switchGen.current) return;
          // Synchronous — not startTransition. Next.js navigations also use
          // transitions and can interrupt a deferred setOwnerId, leaving the
          // httpOnly cookie on the new owner while React/Expected-Owner lag on
          // the old one (409 identity_mismatch + stale primary-owner data).
          flushSync(() => {
            setOwnerId(result.ownerId);
            ownerRef.current = result.ownerId;
          });
          queryClient.clear();
          router.refresh();
          try {
            const bc = new BroadcastChannel(IDENTITY_CHANNEL);
            bc.postMessage({ ownerId: result.ownerId });
            bc.close();
          } catch {
            /* BroadcastChannel unavailable */
          }
        } else {
          if (gen !== switchGen.current) return;
          flushSync(() => {
            setOwnerId(parsed);
            ownerRef.current = parsed;
          });
          queryClient.clear();
        }
      } finally {
        if (gen === switchGen.current) setSwitching(false);
      }
    },
    [queryClient, router],
  );

  const switchOwner = useCallback(
    async (next: string) => {
      const parsed = ownerIdSchema.parse(next);
      if (parsed === ownerRef.current) return;
      await applyOwner(parsed, true);
    },
    [applyOwner],
  );

  useEffect(() => {
    let bc: BroadcastChannel | null = null;
    try {
      bc = new BroadcastChannel(IDENTITY_CHANNEL);
      bc.onmessage = (ev: MessageEvent<{ ownerId?: string }>) => {
        const next = ev.data?.ownerId;
        if (typeof next !== "string" || next === ownerRef.current) return;
        void applyOwner(next, false);
      };
    } catch {
      /* ignore */
    }
    return () => bc?.close();
  }, [applyOwner]);

  // Browser traffic goes through the Next.js proxy, which injects the owner
  // header from the httpOnly cookie. The client still receives ownerId so
  // query keys stay owner-scoped (AC-09) and sends Expected-Owner for mismatch detection.
  const value = useMemo(
    () => ({
      ownerId,
      api: createApiClient(ownerId),
      switchOwner,
      switching,
      mode: "dev" as const,
      owners: [],
      subject: null,
      email: null,
    }),
    [ownerId, switchOwner, switching],
  );
  return <IdentityContext value={value}>{children}</IdentityContext>;
}

const OIDC_CHANNEL = "heimdall.oidc.identity";

function OidcIdentityProvider({
  initialOwnerId,
  owners,
  subject,
  email,
  children,
}: {
  initialOwnerId: string;
  owners: readonly string[];
  subject: string | null;
  email: string | null;
  children: ReactNode;
}) {
  const queryClient = useQueryClient();
  const router = useRouter();
  const [ownerId, setOwnerId] = useState(() => ownerIdSchema.parse(initialOwnerId));
  const [switching, setSwitching] = useState(false);
  const ownerRef = useRef(ownerId);
  const switchGen = useRef(0);
  const choices = useMemo(() => (owners.length > 0 ? owners : [initialOwnerId]), [owners, initialOwnerId]);

  useEffect(() => {
    ownerRef.current = ownerId;
  }, [ownerId]);

  const applyOwner = useCallback(
    async (next: string, persistCookie: boolean) => {
      const parsed = ownerIdSchema.parse(next);
      if (parsed === ownerRef.current && !persistCookie) return;
      const gen = ++switchGen.current;
      flushSync(() => setSwitching(true));
      try {
        await queryClient.cancelQueries();
        queryClient.clear();
        if (persistCookie) {
          const result = await switchOidcOwner(parsed);
          if (!result.ok) throw new Error(result.message);
          if (gen !== switchGen.current) return;
          flushSync(() => {
            setOwnerId(result.ownerId);
            ownerRef.current = result.ownerId;
          });
          queryClient.clear();
          router.refresh();
          try {
            const bc = new BroadcastChannel(OIDC_CHANNEL);
            bc.postMessage({ ownerId: result.ownerId });
            bc.close();
          } catch {
            /* BroadcastChannel unavailable */
          }
        } else {
          if (gen !== switchGen.current) return;
          flushSync(() => {
            setOwnerId(parsed);
            ownerRef.current = parsed;
          });
          queryClient.clear();
        }
      } finally {
        if (gen === switchGen.current) setSwitching(false);
      }
    },
    [queryClient, router],
  );

  const switchOwner = useCallback(
    async (next: string) => {
      const parsed = ownerIdSchema.parse(next);
      if (parsed === ownerRef.current) return;
      if (!choices.includes(parsed)) throw new Error("That owner is not available for this session.");
      await applyOwner(parsed, true);
    },
    [applyOwner, choices],
  );

  useEffect(() => {
    let bc: BroadcastChannel | null = null;
    try {
      bc = new BroadcastChannel(OIDC_CHANNEL);
      bc.onmessage = (ev: MessageEvent<{ ownerId?: string }>) => {
        const next = ev.data?.ownerId;
        if (typeof next !== "string" || next === ownerRef.current) return;
        void applyOwner(next, false);
      };
    } catch {
      /* ignore */
    }
    return () => bc?.close();
  }, [applyOwner]);

  const value = useMemo(
    () => ({
      ownerId,
      api: createApiClient(ownerId),
      switchOwner,
      switching,
      mode: "oidc" as const,
      owners: choices,
      subject,
      email,
    }),
    [ownerId, switchOwner, switching, choices, subject, email],
  );
  return <IdentityContext value={value}>{children}</IdentityContext>;
}

/** Dev stub, OIDC session, or production-blocked when auth is not configured. */
export function IdentityProvider({
  mode = isDevRuntime() ? "dev" : "none",
  initialOwnerId,
  authenticated = true,
  owners = [],
  subject = null,
  email = null,
  children,
}: {
  mode?: IdentityMode;
  initialOwnerId: string;
  authenticated?: boolean;
  owners?: readonly string[];
  subject?: string | null;
  email?: string | null;
  children: ReactNode;
}) {
  if (mode === "oidc") {
    if (!authenticated) return <LoginGate />;
    return (
      <OidcIdentityProvider initialOwnerId={initialOwnerId} owners={owners} subject={subject} email={email}>
        {children}
      </OidcIdentityProvider>
    );
  }
  if (mode === "dev") {
    return <DevIdentityProvider initialOwnerId={initialOwnerId}>{children}</DevIdentityProvider>;
  }
  return <ProductionBlocked />;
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
    () => ({
      ownerId,
      api,
      switchOwner: async () => undefined,
      switching: false,
      mode: "dev" as const,
      owners: [],
      subject: null,
      email: null,
    }),
    [ownerId, api],
  );
  return <IdentityContext value={value}>{children}</IdentityContext>;
}
