"use client";

import { useCallback, useMemo } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";

/**
 * Read/write URL search params with Next App Router. Updates use replace so
 * filter/window changes do not pollute browser history.
 */
export function useUrlSearchParams(): [
  URLSearchParams,
  (update: (prev: URLSearchParams) => URLSearchParams, opts?: { replace?: boolean }) => void,
] {
  const searchParams = useSearchParams();
  const pathname = usePathname();
  const router = useRouter();

  const current = useMemo(() => new URLSearchParams(searchParams.toString()), [searchParams]);

  const setParams = useCallback(
    (update: (prev: URLSearchParams) => URLSearchParams, opts?: { replace?: boolean }) => {
      const next = update(new URLSearchParams(searchParams.toString()));
      const qs = next.toString();
      const href = qs ? `${pathname}?${qs}` : pathname;
      if (opts?.replace === false) router.push(href);
      else router.replace(href);
    },
    [pathname, router, searchParams],
  );

  return [current, setParams];
}
