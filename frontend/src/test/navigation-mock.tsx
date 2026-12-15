import { useSyncExternalStore, type ReactNode } from "react";
import { vi } from "vitest";

/** Mutable App Router state shared by next/navigation mocks in Vitest. */
export const navState = {
  pathname: "/",
  search: "",
  params: {} as Record<string, string>,
};

const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

function emit() {
  for (const listener of listeners) listener();
}

function parseUrl(url: string) {
  const u = new URL(url, "http://localhost");
  navState.pathname = u.pathname;
  navState.search = u.search.startsWith("?") ? u.search.slice(1) : u.search;
  emit();
}

export function setTestUrl(url: string, params: Record<string, string> = {}) {
  parseUrl(url);
  navState.params = params;
  emit();
}

export const routerMock = {
  push: vi.fn((url: string) => {
    parseUrl(url);
  }),
  replace: vi.fn((url: string) => {
    parseUrl(url);
  }),
  prefetch: vi.fn(),
  back: vi.fn(),
  forward: vi.fn(),
  refresh: vi.fn(),
};

vi.mock("next/navigation", () => ({
  useRouter: () => routerMock,
  usePathname: () => useSyncExternalStore(subscribe, () => navState.pathname, () => navState.pathname),
  useSearchParams: () => {
    const search = useSyncExternalStore(subscribe, () => navState.search, () => navState.search);
    return new URLSearchParams(search);
  },
  useParams: () => useSyncExternalStore(subscribe, () => navState.params, () => navState.params),
}));

vi.mock("next/link", () => ({
  default: ({
    href,
    children,
    ...rest
  }: {
    href: string | { pathname?: string; query?: Record<string, string> };
    children: ReactNode;
    [key: string]: unknown;
  }) => {
    const to = typeof href === "string" ? href : (href.pathname ?? "/");
    return (
      <a href={to} {...rest}>
        {children}
      </a>
    );
  },
}));
