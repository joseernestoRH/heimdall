import { QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { cloneElement, type ReactElement } from "react";
import { describe, expect, it, vi } from "vitest";
import { createApiClient } from "@/api/client";
import { TooltipProvider } from "@/components/ui/tooltip";
import { TestIdentityProvider } from "@/identity/identity";
import { apmRangeFixture, apmSummaryFixture, apmValue, T0 } from "@/test/fixtures";
import { setTestUrl } from "@/test/navigation-mock";
import { renderWithProviders, testQueryClient } from "@/test/render";
import { API, server, testFetch } from "@/test/server";
import ServiceDetail from "./ServiceDetail";

// jsdom measures every element as 0 x 0, so the charts would draw nothing.
vi.mock("recharts", async (original) => ({
  ...(await original<typeof import("recharts")>()),
  ResponsiveContainer: ({ children }: { children: ReactElement<{ width: number; height: number }> }) =>
    cloneElement(children, { width: 800, height: 160 }),
}));

const SERVICE = { namespace: "shop", name: "checkout", environment: "dev" };
const ROUTE = "/apm/service?service=checkout&namespace=shop&environment=dev&window=1h";

function serve({ samples = true }: { samples?: boolean } = {}) {
  const calls: { path: string; params: URLSearchParams }[] = [];
  const track = (request: Request) => {
    const url = new URL(request.url);
    calls.push({ path: url.pathname.replace("/api/v1/apm/", ""), params: url.searchParams });
  };
  server.use(
    http.get(`${API}/apm/red`, ({ request }) => {
      track(request);
      return HttpResponse.json({
        ...apmRangeFixture,
        service: SERVICE,
        summary: apmSummaryFixture(),
        series: [{ at: T0, rate: apmValue(5), errorRatio: apmValue(0.05), p95: apmValue(null) }],
      });
    }),
    http.get(`${API}/apm/endpoints`, ({ request }) => {
      track(request);
      return HttpResponse.json({
        ...apmRangeFixture,
        service: SERVICE,
        items: [{ protocol: "http", method: "GET", route: "/pay", summary: apmSummaryFixture({ p95: apmValue(2.5) }) }],
        truncated: false,
      });
    }),
    http.get(`${API}/apm/traces`, ({ request }) => {
      track(request);
      return HttpResponse.json({
        ...apmRangeFixture,
        service: SERVICE,
        items: samples
          ? [{ traceId: "trace-1", spanId: "s1", name: "GET /pay", status: "error", startedAt: T0, duration: apmValue(2.5) }]
          : [],
      });
    }),
    http.get(`${API}/apm/traces/trace-1`, ({ request }) => {
      track(request);
      const span = (spanId: string, parentSpanId: string, name: string, kind: string, seconds: number) => ({
        spanId, parentSpanId, name, kind, service: "checkout", status: "unset", startedAt: T0, duration: apmValue(seconds),
      });
      return HttpResponse.json({
        traceId: "trace-1",
        spans: [span("s1", "", "GET /pay", "server", 2.5), span("s2", "s1", "postgresql", "client", 2.4)],
        truncated: false,
      });
    }),
  );
  return calls;
}

describe("ServiceDetail", () => {
  it("goes from a slow endpoint to its spans in two selections", async () => {
    const calls = serve();
    const user = userEvent.setup();
    const { router } = renderWithProviders(<ServiceDetail />, { route: ROUTE });

    await user.click(await screen.findByRole("button", { name: "GET /pay", pressed: false }));
    expect(await screen.findByRole("heading", { name: "Requests to GET /pay" })).toBeInTheDocument();
    expect(router.state.location.search).toContain("route=%2Fpay");

    const samples = await screen.findByRole("list", { name: "Sample traces" });
    await user.click(within(samples).getByRole("button", { name: /GET \/pay/ }));

    const spans = await screen.findByRole("table", { name: /Spans of trace trace-1/ });
    const slow = within(spans).getByRole("row", { name: /postgresql/ });
    expect(slow).toHaveTextContent("client");
    expect(slow).toHaveTextContent("2,400 ms");
    expect(slow).toHaveTextContent("Not set");

    const scoped = calls.filter((c) => c.params.get("route") === "/pay").map((c) => c.path);
    expect(scoped).toEqual(expect.arrayContaining(["red", "traces"]));
    for (const call of calls.filter((c) => c.path !== "traces/trace-1")) {
      expect(call.params.get("service")).toBe("checkout");
      expect(call.params.get("namespace")).toBe("shop");
      expect(call.params.get("environment")).toBe("dev");
    }
  });

  it("keeps the RED values when no trace is stored", async () => {
    serve({ samples: false });
    renderWithProviders(<ServiceDetail />, { route: ROUTE });

    expect(await screen.findByText("No sample available")).toBeInTheDocument();
    expect((await screen.findAllByText("5.00 req/s")).length).toBeGreaterThan(0);
  });

  it("shows the same not found state for a missing or foreign service, without zeros", async () => {
    server.use(
      ...["red", "endpoints", "traces"].map((path) =>
        http.get(`${API}/apm/${path}`, () =>
          HttpResponse.json({ error: { code: "not_found", message: "service not found" } }, { status: 404 }),
        ),
      ),
    );
    renderWithProviders(<ServiceDetail />, { route: ROUTE });

    const alerts = await screen.findAllByRole("alert");
    expect(alerts[0]).toHaveTextContent("It does not exist or belongs to another owner.");
    expect(screen.queryByText(/req\/s/)).not.toBeInTheDocument();
    expect(screen.queryByText("No sample available")).not.toBeInTheDocument();
  });

  it("rejects a response about another service", async () => {
    server.use(
      ...["red", "endpoints", "traces"].map((path) =>
        http.get(`${API}/apm/${path}`, () =>
          HttpResponse.json({
            ...apmRangeFixture,
            service: { ...SERVICE, name: "someone-else" },
            summary: apmSummaryFixture(),
            series: [],
            items: [],
            truncated: false,
          }),
        ),
      ),
    );
    renderWithProviders(<ServiceDetail />, { route: ROUTE });
    await waitFor(() => expect(screen.getAllByRole("alert")).toHaveLength(3));
    expect(screen.getAllByRole("alert")[0]).toHaveTextContent("Unexpected response");
  });

  it("asks for a service when none is selected", () => {
    renderWithProviders(<ServiceDetail />, { route: "/apm/service?window=1h" });
    expect(screen.getByText("No service selected")).toBeInTheDocument();
  });

  it("marks lower bounds and partial values in the charts", async () => {
    serve();
    server.use(
      http.get(`${API}/apm/red`, () =>
        HttpResponse.json({
          ...apmRangeFixture,
          service: SERVICE,
          summary: apmSummaryFixture(),
          series: [
            { at: T0, rate: apmValue(5, { status: "partial", reason: "missing_baseline" }), errorRatio: apmValue(0), p95: apmValue(10, { atLeast: true }) },
          ],
        }),
      ),
    );
    renderWithProviders(<ServiceDetail />, { route: ROUTE });

    expect(await screen.findByRole("figure", { name: /Latency p95/ })).toHaveTextContent("peak ≥ 10.0 s");
    expect(screen.getByRole("figure", { name: /Request rate/ })).toHaveTextContent("some values partial");
  });

  // A 60 s exporter fills every other 30 s step, so no line can join its points.
  it("draws a dot for a known point with no known neighbour", async () => {
    serve();
    server.use(
      http.get(`${API}/apm/red`, () =>
        HttpResponse.json({
          ...apmRangeFixture,
          service: SERVICE,
          summary: apmSummaryFixture(),
          series: [5, null, 5, 5, null, 5].map((value, i) => ({
            at: new Date(Date.parse(T0) + i * 30_000).toISOString(),
            rate: apmValue(value),
            errorRatio: apmValue(0),
            p95: apmValue(value),
          })),
        }),
      ),
    );
    renderWithProviders(<ServiceDetail />, { route: ROUTE });

    const chart = await screen.findByRole("figure", { name: /Request rate/ });
    await waitFor(() => expect(chart.querySelectorAll(".recharts-line-dots circle")).toHaveLength(2));
    expect(screen.getByRole("figure", { name: /Error ratio/ }).querySelectorAll(".recharts-line-dots circle")).toHaveLength(0);
  });

  it("shows the exception type", async () => {
    serve();
    server.use(
      http.get(`${API}/apm/exceptions`, () =>
        HttpResponse.json({
          ...apmRangeFixture,
          service: SERVICE,
          items: [{ type: "java.lang.IllegalStateException", message: "failed", stackTrace: "", count: 1, lastSeenAt: T0, traceId: "trace-1", spanId: "s1" }],
          truncated: true,
        }),
      ),
    );
    renderWithProviders(<ServiceDetail />, { route: `${ROUTE}&view=exceptions` });

    const list = await screen.findByRole("list", { name: "Exceptions" });
    expect(within(list).getByRole("listitem")).toHaveTextContent("java.lang.IllegalStateException");
    expect(screen.getByText("Only the 1 most frequent are listed.")).toBeInTheDocument();
  });

  it("says that the endpoint list is cut", async () => {
    serve();
    server.use(
      http.get(`${API}/apm/endpoints`, () =>
        HttpResponse.json({
          ...apmRangeFixture,
          service: SERVICE,
          items: [{ protocol: "http", method: "GET", route: "/pay", summary: apmSummaryFixture() }],
          truncated: true,
        }),
      ),
    );
    renderWithProviders(<ServiceDetail />, { route: ROUTE });

    expect(await screen.findByText("Only the 1 endpoints with most requests are listed.")).toBeInTheDocument();
  });

  it("says that a refresh failed in every panel that keeps older data", async () => {
    serve();
    const { queryClient } = renderWithProviders(<ServiceDetail />, { route: ROUTE });
    await screen.findByRole("list", { name: "Sample traces" });
    await screen.findByRole("button", { name: "GET /pay", pressed: false });
    await screen.findByRole("figure", { name: /Latency p95/ });

    server.use(
      ...["red", "endpoints", "traces"].map((path) =>
        http.get(`${API}/apm/${path}`, () => HttpResponse.json({ error: { code: "internal", message: "down" } }, { status: 503 })),
      ),
    );
    await act(() => queryClient.refetchQueries());

    await waitFor(() => expect(screen.getAllByText(/refresh failed/)).toHaveLength(3));
  });

  it("orders spans under their parent and names it", async () => {
    serve();
    const span = (spanId: string, parentSpanId: string, name: string) => ({
      spanId, parentSpanId, name, kind: "client", service: "checkout", status: "ok", startedAt: T0, duration: apmValue(1),
    });
    server.use(
      http.get(`${API}/apm/traces/trace-1`, () =>
        HttpResponse.json({
          traceId: "trace-1",
          spans: [span("r", "", "root"), span("a", "r", "first"), span("b", "r", "second"), span("c", "a", "leaf")],
          truncated: false,
        }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<ServiceDetail />, { route: ROUTE });
    await user.click(within(await screen.findByRole("list", { name: "Sample traces" })).getByRole("button"));

    const rows = within(await screen.findByRole("table", { name: /Spans of trace/ })).getAllByRole("row").slice(1);
    expect(rows.map((r) => r.querySelector("td")?.textContent)).toEqual([
      "root", "first, child of root", "leaf, child of first", "second, child of root",
    ]);
  });

  it("asks for endpoints without a method, not for every method", async () => {
    const calls = serve();
    renderWithProviders(<ServiceDetail />, { route: `${ROUTE}&method=&route=%2Fpay` });
    await screen.findByRole("list", { name: "Sample traces" });

    const scoped = calls.filter((c) => c.path === "red" || c.path === "traces");
    expect(scoped.length).toBeGreaterThan(0);
    for (const call of scoped) expect(call.params.get("method")).toBe("");
  });

  // US2.4: nothing from the previous window, endpoint or owner stays on screen.
  it.each([
    ["window", "owner-a", ROUTE.replace("window=1h", "window=24h")],
    ["endpoint", "owner-a", `${ROUTE}&method=GET&route=%2Fother`],
    ["owner", "owner-b", ROUTE],
  ])("drops old data and the open trace when the %s changes", async (_what, owner, nextRoute) => {
    serve();
    setTestUrl(ROUTE);
    const queryClient = testQueryClient();
    const tree = (ownerId: string) => (
      <QueryClientProvider client={queryClient}>
        <TestIdentityProvider ownerId={ownerId} api={createApiClient(ownerId, testFetch)}>
          <TooltipProvider>
            <ServiceDetail />
          </TooltipProvider>
        </TestIdentityProvider>
      </QueryClientProvider>
    );
    const view = render(tree("owner-a"));
    const user = userEvent.setup();
    await user.click(within(await screen.findByRole("list", { name: "Sample traces" })).getByRole("button"));
    await screen.findByRole("table", { name: /Spans of trace/ });
    await screen.findByRole("figure", { name: /Request rate/ });

    // The next answers never arrive.
    server.use(
      ...["red", "endpoints", "traces"].map((path) => http.get(`${API}/apm/${path}`, () => new Promise<never>(() => {}))),
    );
    act(() => setTestUrl(nextRoute));
    view.rerender(tree(owner));

    expect(screen.queryByRole("figure", { name: /Request rate/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("list", { name: "Sample traces" })).not.toBeInTheDocument();
    expect(screen.queryByRole("table", { name: /Spans of trace/ })).not.toBeInTheDocument();
    expect(screen.getByText("Loading request metrics…")).toBeInTheDocument();
  });
});

