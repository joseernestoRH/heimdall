import { Suspense } from "react";
import { AppShell } from "@/components/layout/AppShell";
import { AppProviders } from "@/components/providers/AppProviders";
import { PanelSkeleton } from "@/components/states/States";
import { readDevOwner } from "@/identity/actions";
import { LoginGate } from "@/identity/LoginGate";
import { authMode, oidcReady } from "@/identity/oidc/config";
import { readSession, sessionIsActive } from "@/identity/oidc/session";

export const dynamic = "force-dynamic";

export default async function ConsoleLayout({ children }: { children: React.ReactNode }) {
  const mode = authMode();
  if (mode === "oidc") {
    // Missing session secret / issuer must not fall through to dev identity
    // with an empty ownerId (that throws and fails readiness probes on GET /).
    if (!oidcReady()) {
      return <LoginGate message="Sign-in is not configured on this server." />;
    }
    const session = await readSession();
    const active = session && sessionIsActive(session) ? session : null;
    return (
      <AppProviders
        mode="oidc"
        ownerId={active?.ownerId ?? "owner-a"}
        authenticated={Boolean(active)}
        owners={active?.owners ?? []}
        subject={active?.subject ?? null}
        email={active?.email ?? null}
      >
        {active ? (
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
