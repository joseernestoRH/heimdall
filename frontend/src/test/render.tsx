import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import type { ReactElement } from "react";
import { createMemoryRouter, RouterProvider, type RouteObject } from "react-router";
import { createApiClient } from "@/api/client";
import { NoticeProvider, NoticeRegion } from "@/components/states/Notice";
import { TooltipProvider } from "@/components/ui/tooltip";
import { TestIdentityProvider } from "@/identity/identity";
import { ThemeProvider } from "@/theme/theme";
import { testFetch } from "./server";

export function testQueryClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: Infinity, staleTime: 0 }, mutations: { retry: false } },
  });
}

interface Options {
  route?: string;
  path?: string;
  ownerId?: string;
  queryClient?: QueryClient;
  extraRoutes?: RouteObject[];
}

export function renderWithProviders(ui: ReactElement, options: Options = {}) {
  const queryClient = options.queryClient ?? testQueryClient();
  const ownerId = options.ownerId ?? "owner-a";
  const api = createApiClient(ownerId, testFetch);
  const router = createMemoryRouter(
    [{ path: options.path ?? "*", element: ui }, ...(options.extraRoutes ?? [])],
    { initialEntries: [options.route ?? "/"] },
  );
  const result = render(
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <TestIdentityProvider ownerId={ownerId} api={api}>
          <TooltipProvider>
            <NoticeProvider>
              <RouterProvider router={router} />
              <NoticeRegion />
            </NoticeProvider>
          </TooltipProvider>
        </TestIdentityProvider>
      </QueryClientProvider>
    </ThemeProvider>,
  );
  return { ...result, router, queryClient, api };
}
