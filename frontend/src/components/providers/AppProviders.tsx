"use client";

import { QueryClientProvider } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { NoticeProvider } from "@/components/states/Notice";
import { TooltipProvider } from "@/components/ui/tooltip";
import { IdentityProvider, type IdentityMode } from "@/identity/identity";
import { createQueryClient } from "@/lib/query";
import { ThemeProvider } from "@/theme/theme";

export function AppProviders({
  mode = "dev",
  ownerId,
  authenticated = true,
  owners = [],
  subject = null,
  email = null,
  children,
}: {
  mode?: IdentityMode;
  ownerId: string;
  authenticated?: boolean;
  owners?: readonly string[];
  subject?: string | null;
  email?: string | null;
  children: ReactNode;
}) {
  const [queryClient] = useState(createQueryClient);
  return (
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <IdentityProvider
          mode={mode}
          initialOwnerId={ownerId}
          authenticated={authenticated}
          owners={owners}
          subject={subject}
          email={email}
        >
          <TooltipProvider delayDuration={200}>
            <NoticeProvider>{children}</NoticeProvider>
          </TooltipProvider>
        </IdentityProvider>
      </QueryClientProvider>
    </ThemeProvider>
  );
}
