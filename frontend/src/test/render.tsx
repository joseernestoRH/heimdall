import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, type RenderResult } from "@testing-library/react";
import type { ReactElement } from "react";
import { createApiClient } from "@/api/client";
import { NoticeProvider, NoticeRegion } from "@/components/states/Notice";
import { TooltipProvider } from "@/components/ui/tooltip";
import { TestIdentityProvider } from "@/identity/identity";
import { ThemeProvider } from "@/theme/theme";
import { navState, routerMock, setTestUrl } from "./navigation-mock";
import { testFetch } from "./server";

export function testQueryClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: Infinity, staleTime: 0 }, mutations: { retry: false } },
  });
}

interface Options {
  route?: string;
  /** Path pattern used only to extract param names, e.g. `/monitors/:monitorId`. */
  path?: string;
  ownerId?: string;
  queryClient?: QueryClient;
}

function paramsFrom(path: string | undefined, route: string): Record<string, string> {
  if (!path || !path.includes(":")) return {};
  const pattern = path.split("/").filter(Boolean);
  const actual = new URL(route, "http://localhost").pathname.split("/").filter(Boolean);
  const out: Record<string, string> = {};
  for (let i = 0; i < pattern.length; i++) {
    const p = pattern[i]!;
    if (p.startsWith(":")) out[p.slice(1)] = decodeURIComponent(actual[i] ?? "");
  }
  return out;
}

export function renderWithProviders(ui: ReactElement, options: Options = {}): RenderResult & {
  router: { navigate: (url: string) => void; state: { location: { search: string; pathname: string } } };
  queryClient: QueryClient;
  api: ReturnType<typeof createApiClient>;
} {
  const queryClient = options.queryClient ?? testQueryClient();
  const ownerId = options.ownerId ?? "owner-a";
  const api = createApiClient(ownerId, testFetch);
  const route = options.route ?? "/";
  setTestUrl(route, paramsFrom(options.path, route));
  routerMock.push.mockClear();
  routerMock.replace.mockClear();

  const result = render(
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <TestIdentityProvider ownerId={ownerId} api={api}>
          <TooltipProvider>
            <NoticeProvider>
              {ui}
              <NoticeRegion />
            </NoticeProvider>
          </TooltipProvider>
        </TestIdentityProvider>
      </QueryClientProvider>
    </ThemeProvider>,
  );

  return {
    ...result,
    queryClient,
    api,
    router: {
      navigate: (url: string) => {
        setTestUrl(url, paramsFrom(options.path, url));
        // Remount is the caller's responsibility when params drive the tree;
        // Overview/list tests that only change search can re-render via replace mock.
        routerMock.push(url);
        result.rerender(
          <ThemeProvider>
            <QueryClientProvider client={queryClient}>
              <TestIdentityProvider ownerId={ownerId} api={api}>
                <TooltipProvider>
                  <NoticeProvider>
                    {ui}
                    <NoticeRegion />
                  </NoticeProvider>
                </TooltipProvider>
              </TestIdentityProvider>
            </QueryClientProvider>
          </ThemeProvider>,
        );
      },
      get state() {
        return { location: { search: navState.search ? `?${navState.search}` : "", pathname: navState.pathname } };
      },
    },
  };
}
