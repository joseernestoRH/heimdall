import { Suspense } from "react";
import { AppShell } from "@/components/layout/AppShell";
import { AppProviders } from "@/components/providers/AppProviders";
import { PanelSkeleton } from "@/components/states/States";
import { readDevOwner } from "@/identity/actions";

export const dynamic = "force-dynamic";

export default async function ConsoleLayout({ children }: { children: React.ReactNode }) {
  const ownerId = await readDevOwner();
  return (
    <AppProviders ownerId={ownerId}>
      <AppShell>
        <Suspense fallback={<PanelSkeleton rows={6} label="Loading page" />}>{children}</Suspense>
      </AppShell>
    </AppProviders>
  );
}
