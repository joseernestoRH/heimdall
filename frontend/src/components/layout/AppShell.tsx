import { useQueryClient } from "@tanstack/react-query";
import { Activity, LayoutDashboard, Menu, Moon, RefreshCw, Settings, Siren, Sun, UserRound } from "lucide-react";
import { useState } from "react";
import { Link, NavLink, Outlet, useLocation } from "react-router";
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
  { to: "/", label: "Overview", icon: LayoutDashboard, end: true },
  { to: "/monitors", label: "Monitors", icon: Activity, end: false },
  { to: "/incidents", label: "Incidents", icon: Siren, end: false },
  { to: "/settings", label: "Settings", icon: Settings, end: false },
] as const;

function NavItems({ onNavigate }: { onNavigate?: () => void }) {
  const [window] = useTimeWindow();
  return (
    <ul className="space-y-1">
      {NAV.map((item) => (
        <li key={item.to}>
          <NavLink
            to={withWindow(item.to, window)}
            end={item.end}
            onClick={onNavigate}
            className={({ isActive }) =>
              cn(
                "flex items-center gap-3 rounded-md px-3 py-2 text-sm font-medium transition-colors",
                isActive
                  ? "bg-primary/12 text-foreground ring-1 ring-inset ring-primary/30"
                  : "text-muted-foreground hover:bg-accent hover:text-accent-foreground",
              )
            }
          >
            <item.icon aria-hidden className="size-4" />
            {item.label}
          </NavLink>
        </li>
      ))}
    </ul>
  );
}

function Brand() {
  return (
    <Link to="/" className="flex items-center gap-2.5 rounded-md px-1 py-1">
      <HeimdallMark className="size-7" />
      <span className="text-[15px] font-semibold tracking-tight">Heimdall</span>
    </Link>
  );
}

function IdentityChip() {
  const { ownerId } = useIdentity();
  return (
    <Link
      to="/settings"
      className="flex items-center gap-2 rounded-md border border-dashed border-unknown/50 px-2.5 py-2 text-xs hover:bg-accent"
      aria-label={`Development identity ${ownerId}. Open settings to switch.`}
    >
      <UserRound aria-hidden className="size-3.5 text-unknown-fg" />
      <span className="font-medium text-unknown-fg">DEV</span>
      <span className="truncate font-mono text-muted-foreground">{ownerId}</span>
    </Link>
  );
}

export function AppShell() {
  const [drawerOpen, setDrawerOpen] = useState(false);
  const { theme, toggle } = useTheme();
  const { ownerId } = useIdentity();
  const queryClient = useQueryClient();
  const location = useLocation();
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

      <div className="lg:flex">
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

        <main id="main" tabIndex={-1} key={location.pathname} className="mx-auto w-full max-w-[1600px] p-3 outline-none sm:p-5">
          <Outlet />
        </main>
        <NoticeRegion />
      </div>
      </div>
    </div>
  );
}
