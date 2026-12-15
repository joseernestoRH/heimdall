"use client";

import { QueryClientProvider } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { NoticeProvider } from "@/components/states/Notice";
import { TooltipProvider } from "@/components/ui/tooltip";
import { IdentityProvider } from "@/identity/identity";
import { createQueryClient } from "@/lib/query";
import { ThemeProvider } from "@/theme/theme";

export function AppProviders({ ownerId, children }: { ownerId: string; children: ReactNode }) {
  const [queryClient] = useState(createQueryClient);
  return (
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <IdentityProvider initialOwnerId={ownerId}>
          <TooltipProvider delayDuration={200}>
            <NoticeProvider>{children}</NoticeProvider>
          </TooltipProvider>
        </IdentityProvider>
      </QueryClientProvider>
    </ThemeProvider>
  );
}
