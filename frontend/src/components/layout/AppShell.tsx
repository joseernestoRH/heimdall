"use client";

import { useQueryClient } from "@tanstack/react-query";
import { Activity, Bot, Gauge, LayoutDashboard, Menu, Moon, RefreshCw, ScrollText, Server, Settings, Siren, Sun, UserRound } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useState, type ReactNode } from "react";
import { queryKeys } from "@/api/queryKeys";
import { NoticeRegion } from "@/components/states/Notice";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle, SheetTrigger } from "@/components/ui/sheet";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { useIdentity } from "@/identity/identity";
import { useTimeWindow, withWindow } from "@/lib/timeWindow";
import { cn } from "@/lib/utils";
import { useTheme } from "@/theme/theme";
import { HeimdallMark } from "./HeimdallMark";
import { WindowSelector } from "./WindowSelector";

const NAV = [
  { href: "/", label: "Overview", icon: LayoutDashboard, end: true },
  { href: "/monitors", label: "Monitors", icon: Activity, end: false },
  { href: "/apm", label: "APM", icon: Gauge, end: false },
  { href: "/logs", label: "Logs", icon: ScrollText, end: false },
  { href: "/infrastructure", label: "Infrastructure", icon: Server, end: false },
  { href: "/agents", label: "Agents", icon: Bot, end: false },
  { href: "/incidents", label: "Incidents", icon: Siren, end: false },
  { href: "/settings", label: "Settings", icon: Settings, end: false },
] as const;

function NavItems({ onNavigate }: { onNavigate?: () => void }) {
  const [window] = useTimeWindow();
  const pathname = usePathname();
  return (
    <ul className="space-y-1">
      {NAV.map((item) => {
        const active = item.end ? pathname === item.href : pathname === item.href || pathname.startsWith(`${item.href}/`);
        return (
          <li key={item.href}>
            <Link
              // APM and infrastructure open on 1 h; an explicit 7 d selection travels and is reported there as unsupported.
              href={withWindow(
                item.href,
                (item.href === "/apm" || item.href === "/logs" || item.href === "/infrastructure") && window !== "7d" && !pathname.startsWith(item.href) ? "1h" : window,
              )}
              onClick={onNavigate}
              className={cn(
                "flex items-center gap-3 rounded-md px-3 py-2 text-sm font-medium transition-colors",
                active
                  ? "bg-primary/12 text-foreground ring-1 ring-inset ring-primary/30"
                  : "text-muted-foreground hover:bg-accent hover:text-accent-foreground",
              )}
              aria-current={active ? "page" : undefined}
            >
              <item.icon aria-hidden className="size-4" />
              {item.label}
            </Link>
          </li>
        );
      })}
    </ul>
  );
}

function Brand() {
  return (
    <Link href="/" className="flex items-center gap-2.5 rounded-md px-1 py-1">
      <HeimdallMark className="size-7" />
      <span className="text-[15px] font-semibold tracking-tight">Heimdall</span>
    </Link>
  );
}

function IdentityChip() {
  const { ownerId, mode, email, subject } = useIdentity();
  if (mode === "oidc") {
    const who = email ?? subject ?? "signed in";
    return (
      <div className="space-y-2">
        <Link
          href="/settings"
          className="flex items-center gap-2 rounded-md border border-dashed border-unknown/50 px-2.5 py-2 text-xs hover:bg-accent"
          aria-label={`Signed in as ${who}, owner ${ownerId}. Open settings to switch owner.`}
        >
          <UserRound aria-hidden className="size-3.5 text-unknown-fg" />
          <span className="font-medium text-unknown-fg">OIDC</span>
          <span className="truncate font-mono text-muted-foreground">{ownerId}</span>
        </Link>
        <a
          href="/api/auth/logout"
          className="block px-2.5 text-xs font-medium text-muted-foreground underline-offset-4 hover:underline"
        >
          Sign out
        </a>
      </div>
    );
  }
  return (
    <Link
      href="/settings"
      className="flex items-center gap-2 rounded-md border border-dashed border-unknown/50 px-2.5 py-2 text-xs hover:bg-accent"
      aria-label={`Development identity ${ownerId}. Open settings to switch.`}
    >
      <UserRound aria-hidden className="size-3.5 text-unknown-fg" />
      <span className="font-medium text-unknown-fg">DEV</span>
      <span className="truncate font-mono text-muted-foreground">{ownerId}</span>
    </Link>
  );
}

export function AppShell({ children }: { children: ReactNode }) {
  const [drawerOpen, setDrawerOpen] = useState(false);
  const { theme, toggle } = useTheme();
  const { ownerId, switching, mode } = useIdentity();
  const queryClient = useQueryClient();
  const pathname = usePathname();
  const [refreshing, setRefreshing] = useState(false);

  async function refreshAll() {
    setRefreshing(true);
    try {
      await queryClient.invalidateQueries({ queryKey: queryKeys.owner(ownerId) });
    } finally {
      setRefreshing(false);
    }
  }

  return (
    <div className="min-h-dvh bg-background">
      <a
        href="#main"
        className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded-md focus:bg-primary focus:px-3 focus:py-2 focus:text-primary-foreground"
      >
        Skip to content
      </a>

      <div className={cn("lg:flex", switching && "pointer-events-none")} aria-busy={switching || undefined}>
        <aside className="hidden w-60 shrink-0 border-r bg-sidebar text-sidebar-foreground lg:block">
          <div className="sticky top-0 flex h-dvh flex-col">
            <div className="flex h-14 items-center border-b px-4">
              <Brand />
            </div>
            <nav aria-label="Primary" className="flex-1 overflow-y-auto p-3">
              <NavItems />
            </nav>
            <div className="border-t p-3">
              <IdentityChip />
            </div>
          </div>
        </aside>

        <div className="min-w-0 flex-1">
          <header className="sticky top-0 z-20 flex h-14 items-center gap-2 border-b bg-background/85 px-3 backdrop-blur supports-[backdrop-filter]:bg-background/70 sm:px-5">
            <Sheet open={drawerOpen} onOpenChange={setDrawerOpen}>
              <SheetTrigger asChild>
                <Button variant="ghost" size="icon" className="lg:hidden" aria-label="Open navigation">
                  <Menu aria-hidden />
                </Button>
              </SheetTrigger>
              <SheetContent side="left" className="w-72 bg-sidebar p-0">
                <SheetHeader className="border-b px-4 py-3">
                  <SheetTitle asChild>
                    <div>
                      <Brand />
                    </div>
                  </SheetTitle>
                  <SheetDescription className="sr-only">Primary navigation</SheetDescription>
                </SheetHeader>
                <nav aria-label="Primary" className="p-3">
                  <NavItems onNavigate={() => setDrawerOpen(false)} />
                </nav>
                <div className="mt-auto border-t p-3">
                  <IdentityChip />
                </div>
              </SheetContent>
            </Sheet>

            <div className="lg:hidden">
              <Brand />
            </div>

            <div className="ml-auto flex items-center gap-1.5 sm:gap-2">
              <WindowSelector />
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button variant="ghost" size="icon" onClick={refreshAll} aria-label="Refresh data" disabled={refreshing}>
                    <RefreshCw aria-hidden className={cn(refreshing && "animate-spin")} />
                  </Button>
                </TooltipTrigger>
                <TooltipContent>Refresh now (auto-refresh every 30s while visible)</TooltipContent>
              </Tooltip>
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon"
                    onClick={toggle}
                    aria-label={theme === "dark" ? "Switch to light theme" : "Switch to dark theme"}
                  >
                    {theme === "dark" ? <Sun aria-hidden /> : <Moon aria-hidden />}
                  </Button>
                </TooltipTrigger>
                <TooltipContent>{theme === "dark" ? "Light theme" : "Dark theme"}</TooltipContent>
              </Tooltip>
            </div>
          </header>

          <main
            id="main"
            tabIndex={-1}
            key={pathname}
            className="relative mx-auto w-full max-w-[1600px] p-3 outline-none sm:p-5"
            aria-busy={switching || undefined}
          >
            {switching && (
              <div
                role="status"
                aria-live="polite"
                className="absolute inset-0 z-30 flex items-start justify-center bg-background/70 pt-24 text-sm font-medium backdrop-blur-[1px]"
              >
                {mode === "oidc" ? "Switching owner…" : "Switching development identity…"}
              </div>
            )}
            {children}
          </main>
          <NoticeRegion />
        </div>
      </div>
    </div>
  );
}
