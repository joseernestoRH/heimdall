import { QueryClient } from "@tanstack/react-query";
import { ApiRequestError } from "@/api/errors";

export const POLL_INTERVAL_MS = 30_000;

// Polling is bounded: one refetch per POLL_INTERVAL_MS per active query, and
// none while the tab is hidden (refetchIntervalInBackground=false).
export const pollingOptions = {
  refetchInterval: POLL_INTERVAL_MS,
  refetchIntervalInBackground: false,
} as const;

export function createQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 10_000,
        gcTime: 5 * 60_000,
        refetchOnWindowFocus: true,
        retry: (failureCount, error) => {
          if (error instanceof ApiRequestError) {
            const kind = error.error.kind;
            if (
              kind === "validation" ||
              kind === "not_found" ||
              kind === "unauthorized" ||
              kind === "forbidden" ||
              kind === "contract"
            ) {
              return false;
            }
          }
          return failureCount < 2;
        },
      },
      mutations: { retry: false },
    },
  });
}
