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
  children,
}: {
  mode?: IdentityMode;
  ownerId: string;
  authenticated?: boolean;
  children: ReactNode;
}) {
  const [queryClient] = useState(createQueryClient);
  return (
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <IdentityProvider mode={mode} initialOwnerId={ownerId} authenticated={authenticated}>
          <TooltipProvider delayDuration={200}>
            <NoticeProvider>{children}</NoticeProvider>
          </TooltipProvider>
        </IdentityProvider>
      </QueryClientProvider>
    </ThemeProvider>
  );
}
