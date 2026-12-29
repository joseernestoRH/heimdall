import { QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { delay, http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { createApiClient } from "@/api/client";
import { TooltipProvider } from "@/components/ui/tooltip";
import { TestIdentityProvider } from "@/identity/identity";
import { apmRangeFixture, apmSummaryFixture, apmValue } from "@/test/fixtures";
import { setTestUrl } from "@/test/navigation-mock";
import { renderWithProviders, testQueryClient } from "@/test/render";
import { API, server, testFetch } from "@/test/server";
import ApmPage from "./ApmPage";

function service(name: string, over: Record<string, unknown> = {}) {
  return { namespace: "shop", name, environment: "dev", summary: apmSummaryFixture(), ...over };
}

function serveServices(items: (owner: string | null) => unknown[] = () => [service("checkout")]) {
  const calls: URLSearchParams[] = [];
  server.use(
    http.get(`${API}/apm/services`, ({ request }) => {
      calls.push(new URL(request.url).searchParams);
      return HttpResponse.json({ ...apmRangeFixture, unidentifiedRecords: 0, items: items(request.headers.get("X-Heimdall-Owner-Id")) });
    }),
  );
  return calls;
}

const spanMs = (call: URLSearchParams) => Date.parse(call.get("to") ?? "") - Date.parse(call.get("from") ?? "");

describe("ApmPage", () => {
  it("opens on 1 h and shows RED values or an explicit unknown state", async () => {
    const unknown = apmSummaryFixture({
      rate: apmValue(null),
      errorRatio: apmValue(null, { reason: "no_requests" }),
      p95: apmValue(2, { atLeast: true }),
      p99: apmValue(3, { status: "partial", reason: "missing_baseline" }),
    });
    const calls = serveServices(() => [service("checkout"), service("billing", { namespace: "", summary: unknown })]);
    const { router } = renderWithProviders(<ApmPage />, { route: "/apm" });

    const table = await screen.findByRole("table");
    const checkout = within(table).getByRole("row", { name: /shop\/checkout/ });
    expect(checkout).toHaveTextContent("5.00 req/s");
    expect(checkout).toHaveTextContent("5.00%");
    expect(checkout).toHaveTextContent("450 ms");
    expect(within(checkout).getByRole("link")).toHaveAttribute(
      "href",
      "/apm/service?service=checkout&namespace=shop&environment=dev&window=1h",
    );

    const billing = within(table).getByRole("row", { name: /billing/ });
    expect(billing).toHaveTextContent("Unknown · no data");
    expect(billing).toHaveTextContent("Unknown · no requests");
    expect(billing).toHaveTextContent("≥ 2,000 ms");
    expect(billing).toHaveTextContent("partial: missing baseline");
    expect(billing).not.toHaveTextContent("0.00 req/s");

    expect(spanMs(calls[0]!)).toBe(3600_000);
    await waitFor(() => expect(router.state.location.search).toContain("window=1h"));
  });

  it("states that 7 days are unsupported without querying, then queries 24 h", async () => {
    const calls = serveServices();
    const user = userEvent.setup();
    renderWithProviders(<ApmPage />, { route: "/apm?window=7d" });

    expect(screen.getByText("APM covers at most 24 hours")).toBeInTheDocument();
    expect(calls).toHaveLength(0);
    await user.click(screen.getByRole("button", { name: "Show last 24 hours" }));
    await screen.findByRole("table");
    expect(spanMs(calls[0]!)).toBe(24 * 3600_000);
  });

  it.each([
    [503, "internal", "Heimdall API error"],
    [422, "query_too_broad", "Query too broad"],
    [429, "rate_limited", "Too many requests"],
  ])("shows a failure and not zeros on HTTP %i", async (status, code, title) => {
    server.use(http.get(`${API}/apm/services`, () => HttpResponse.json({ error: { code, message: "failed" } }, { status })));
    renderWithProviders(<ApmPage />, { route: "/apm?window=1h" });

    expect(await screen.findByRole("alert")).toHaveTextContent(title);
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(screen.queryByText(/req\/s/)).not.toBeInTheDocument();
  });

  it("explains an empty inventory", async () => {
    serveServices(() => []);
    renderWithProviders(<ApmPage />, { route: "/apm?window=1h" });
    expect(await screen.findByText("No services")).toBeInTheDocument();
  });

  it("shows unidentified records and does not claim that no telemetry arrived", async () => {
    server.use(http.get(`${API}/apm/services`, () => HttpResponse.json({ ...apmRangeFixture, unidentifiedRecords: 3, items: [] })));
    renderWithProviders(<ApmPage />, { route: "/apm?window=1h" });
    expect(await screen.findByText("3 unidentified records")).toBeInTheDocument();
    expect(screen.queryByText("No service sent telemetry in this window. Send OpenTelemetry data with an ingest credential of this owner.")).not.toBeInTheDocument();
  });

  it("pages through the inventory and can leave a page that fails", async () => {
    server.use(
      http.get(`${API}/apm/services`, ({ request }) => {
        const cursor = new URL(request.url).searchParams.get("cursor") ?? "";
        if (cursor === "page-3") {
          return HttpResponse.json({ error: { code: "query_too_broad", message: "failed" } }, { status: 422 });
        }
        return HttpResponse.json({
          ...apmRangeFixture,
          unidentifiedRecords: 0,
          items: [service(cursor === "" ? "first" : "second")],
          nextCursor: cursor === "" ? "page-2" : "page-3",
        });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<ApmPage />, { route: "/apm?window=1h" });

    await screen.findByRole("link", { name: "shop/first" });
    await user.click(screen.getByRole("button", { name: "Next" }));
    await screen.findByRole("link", { name: "shop/second" });
    await user.click(screen.getByRole("button", { name: "Next" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Query too broad");
    expect(screen.getByRole("button", { name: "Next" })).toBeDisabled();

    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(await screen.findByRole("link", { name: "shop/second" })).toBeInTheDocument();
  });

  it("does not draw a slow answer for the previous window", async () => {
    const requested: number[] = [];
    let release = () => {};
    const held = new Promise<void>((resolve) => (release = resolve));
    server.use(
      http.get(`${API}/apm/services`, async ({ request }) => {
        const span = spanMs(new URL(request.url).searchParams);
        requested.push(span);
        if (span === 3600_000) await held;
        return HttpResponse.json({ ...apmRangeFixture, unidentifiedRecords: 0, items: [service(span === 3600_000 ? "old-window" : "new-window")] });
      }),
    );
    renderWithProviders(<ApmPage />, { route: "/apm?window=1h" });
    await waitFor(() => expect(requested).toEqual([3600_000]));
    setTestUrl("/apm?window=24h");
    expect(await screen.findByRole("link", { name: "shop/new-window" })).toBeInTheDocument();

    release();
    await delay(50);
    expect(screen.queryByText("shop/old-window")).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "shop/new-window" })).toBeInTheDocument();
  });

  it("never shows the previous owner's services after an identity switch", async () => {
    serveServices((owner) => [service(owner === "owner-a" ? "service-of-a" : "service-of-b")]);
    setTestUrl("/apm?window=1h");
    const queryClient = testQueryClient();
    const tree = (owner: string) => (
      <QueryClientProvider client={queryClient}>
        <TestIdentityProvider ownerId={owner} api={createApiClient(owner, testFetch)}>
          <TooltipProvider>
            <ApmPage />
          </TooltipProvider>
        </TestIdentityProvider>
      </QueryClientProvider>
    );
    const view = render(tree("owner-a"));
    expect(await screen.findByRole("link", { name: "shop/service-of-a" })).toBeInTheDocument();

    view.rerender(tree("owner-b"));
    expect(screen.queryByText("shop/service-of-a")).not.toBeInTheDocument();
    expect(await screen.findByRole("link", { name: "shop/service-of-b" })).toBeInTheDocument();
  });
});
