import { Suspense } from "react";
import { AppShell } from "@/components/layout/AppShell";
import { AppProviders } from "@/components/providers/AppProviders";
import { PanelSkeleton } from "@/components/states/States";
import { readDevOwner } from "@/identity/actions";
import { authMode, oidcReady } from "@/identity/oidc/config";
import { readSession } from "@/identity/oidc/session";

export const dynamic = "force-dynamic";

export default async function ConsoleLayout({ children }: { children: React.ReactNode }) {
  const mode = authMode();
  if (mode === "oidc") {
    // Missing session secret / issuer must not fall through to dev identity
    // with an empty ownerId (that throws and fails readiness probes on GET /).
    if (!oidcReady()) {
      return (
        <AppProviders mode="oidc" ownerId="owner-a" authenticated={false}>
          {children}
        </AppProviders>
      );
    }
    const session = await readSession();
    return (
      <AppProviders mode="oidc" ownerId={session?.ownerId ?? "owner-a"} authenticated={Boolean(session)}>
        {session ? (
          <AppShell>
            <Suspense fallback={<PanelSkeleton rows={6} label="Loading page" />}>{children}</Suspense>
          </AppShell>
        ) : (
          children
        )}
      </AppProviders>
    );
  }

  if (mode === "none") {
    return (
      <AppProviders mode="none" ownerId="owner-a" authenticated={false}>
        {children}
      </AppProviders>
    );
  }

  const ownerId = await readDevOwner();
  return (
    <AppProviders mode="dev" ownerId={ownerId || "dev-owner"}>
      <AppShell>
        <Suspense fallback={<PanelSkeleton rows={6} label="Loading page" />}>{children}</Suspense>
      </AppShell>
    </AppProviders>
  );
}
