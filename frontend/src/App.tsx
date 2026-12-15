import { QueryClientProvider } from "@tanstack/react-query";
import { lazy, Suspense, useState } from "react";
import { createBrowserRouter, RouterProvider } from "react-router";
import { AppShell } from "@/components/layout/AppShell";
import { NoticeProvider } from "@/components/states/Notice";
import { PanelSkeleton } from "@/components/states/States";
import { TooltipProvider } from "@/components/ui/tooltip";
import { IdentityProvider } from "@/identity/identity";
import { createQueryClient } from "@/lib/query";
import { ThemeProvider } from "@/theme/theme";
import { NotFoundPage, RouteErrorPage } from "@/features/errors/ErrorPages";

const OverviewPage = lazy(() => import("@/features/overview/OverviewPage"));
const MonitorsPage = lazy(() => import("@/features/monitors/MonitorsPage"));
const MonitorDetailPage = lazy(() => import("@/features/monitor-detail/MonitorDetailPage"));
const IncidentsPage = lazy(() => import("@/features/incidents/IncidentsPage"));
const IncidentDetailPage = lazy(() => import("@/features/incidents/IncidentDetailPage"));
const SettingsPage = lazy(() => import("@/features/settings/SettingsPage"));

function page(Component: React.ComponentType) {
  return (
    <Suspense fallback={<PanelSkeleton rows={6} label="Loading page" />}>
      <Component />
    </Suspense>
  );
}

export const routes = [
  {
    element: <AppShell />,
    errorElement: <RouteErrorPage />,
    children: [
      { index: true, element: page(OverviewPage) },
      { path: "monitors", element: page(MonitorsPage) },
      { path: "monitors/:monitorId", element: page(MonitorDetailPage) },
      { path: "incidents", element: page(IncidentsPage) },
      { path: "incidents/:incidentId", element: page(IncidentDetailPage) },
      { path: "settings", element: page(SettingsPage) },
      { path: "*", element: <NotFoundPage /> },
    ],
  },
];

export function App() {
  const [queryClient] = useState(createQueryClient);
  const [router] = useState(() => createBrowserRouter(routes));
  return (
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <IdentityProvider>
          <TooltipProvider delayDuration={200}>
            <NoticeProvider>
              <RouterProvider router={router} />
            </NoticeProvider>
          </TooltipProvider>
        </IdentityProvider>
      </QueryClientProvider>
    </ThemeProvider>
  );
}
