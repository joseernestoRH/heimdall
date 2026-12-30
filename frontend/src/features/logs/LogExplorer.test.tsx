import { QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it, vi } from "vitest";
import { createApiClient } from "@/api/client";
import { TooltipProvider } from "@/components/ui/tooltip";
import { TestIdentityProvider } from "@/identity/identity";
import { setTestUrl } from "@/test/navigation-mock";
import { renderWithProviders, testQueryClient } from "@/test/render";
import { API, server, testFetch } from "@/test/server";
import LogExplorer from "./LogExplorer";

const XSS = `failed <script>alert(1)</script>`;

function logs(items: object[]) {
  server.use(
    http.get(`${API}/logs`, () =>
      HttpResponse.json({
        items,
        coverage: "unknown",
      }),
    ),
  );
}

describe("LogExplorer", () => {
  it("renders producer HTML as text and offers a stored trace", async () => {
    logs([
      {
        id: "log-1",
        timestamp: "2026-12-30T12:00:00Z",
        severity: "ERROR",
        severityNumber: 17,
        service: "checkout",
        namespace: "shop",
        environment: "prod",
        body: XSS,
        attributes: { note: XSS },
        traceId: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
        spanId: "01",
        truncatedBody: false,
      },
      {
        id: "log-2",
        timestamp: "2026-12-30T12:00:01Z",
        severity: "INFO",
        severityNumber: 9,
        service: "checkout",
        namespace: "shop",
        environment: "prod",
        body: "plain",
        attributes: {},
        traceId: "",
        spanId: "",
        truncatedBody: false,
      },
    ]);
    server.use(
      http.get(`${API}/apm/traces/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa`, () =>
        HttpResponse.json({
          traceId: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
          spans: [],
          truncated: false,
          coverage: "unknown",
        }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<LogExplorer />, { route: "/logs?window=1h" });
    expect(await screen.findByText(XSS)).toBeInTheDocument();
    expect(document.querySelector("script")).toBeNull();
    expect(screen.getByText("No stored trace id")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open incidents" })).toBeInTheDocument();
    expect(screen.getByText(/No stored identifier ties a log to an incident/)).toBeInTheDocument();
    expect(screen.queryByText(/caused the incident/)).toBeNull();
    await user.click(screen.getByRole("button", { name: /Open trace aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/ }));
    expect(await screen.findByText("No spans")).toBeInTheDocument();
  });

  it("reports that logs cover at most 24 hours", async () => {
    renderWithProviders(<LogExplorer />, { route: "/logs?window=7d" });
    expect(await screen.findByText("Logs cover at most 24 hours")).toBeInTheDocument();
  });

  it("sends the environment filter and shows only matching logs", async () => {
    const seen: string[] = [];
    server.use(
      http.get(`${API}/logs`, ({ request }) => {
        const environment = new URL(request.url).searchParams.get("environment") ?? "";
        seen.push(environment);
        const items =
          environment === "prod"
            ? [
                {
                  id: "log-prod",
                  timestamp: "2026-12-30T12:00:00Z",
                  severity: "INFO",
                  severityNumber: 9,
                  service: "checkout",
                  namespace: "shop",
                  environment: "prod",
                  body: "prod checkout",
                  attributes: {},
                  traceId: "",
                  spanId: "",
                  truncatedBody: false,
                },
              ]
            : [
                {
                  id: "log-prod",
                  timestamp: "2026-12-30T12:00:00Z",
                  severity: "INFO",
                  severityNumber: 9,
                  service: "checkout",
                  namespace: "shop",
                  environment: "prod",
                  body: "prod checkout",
                  attributes: {},
                  traceId: "",
                  spanId: "",
                  truncatedBody: false,
                },
                {
                  id: "log-stage",
                  timestamp: "2026-12-30T12:00:01Z",
                  severity: "INFO",
                  severityNumber: 9,
                  service: "checkout",
                  namespace: "shop",
                  environment: "staging",
                  body: "staging checkout",
                  attributes: {},
                  traceId: "",
                  spanId: "",
                  truncatedBody: false,
                },
              ];
        return HttpResponse.json({ items, coverage: "unknown" });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<LogExplorer />, { route: "/logs?window=1h" });
    expect(await screen.findByText("staging checkout")).toBeInTheDocument();
    await user.type(screen.getByLabelText("Environment"), "prod");
    await user.click(screen.getByRole("button", { name: "Search logs" }));
    expect(await screen.findByText("prod checkout")).toBeInTheDocument();
    expect(screen.queryByText("staging checkout")).toBeNull();
    expect(seen).toContain("prod");
  });

  it("pages with the returned cursor and restores the previous page", async () => {
    let now = Date.parse("2026-12-30T12:00:00.000Z");
    vi.spyOn(Date, "now").mockImplementation(() => {
      now += 1_000;
      return now;
    });
    const seen: string[] = [];
    const windows: string[] = [];
    const item = (id: string, body: string, timestamp: string) => ({
      id,
      timestamp,
      severity: "INFO",
      severityNumber: 9,
      service: "checkout",
      namespace: "shop",
      environment: "prod",
      body,
      attributes: {},
      traceId: "",
      spanId: "",
      truncatedBody: false,
    });
    server.use(
      http.get(`${API}/logs`, ({ request }) => {
        const params = new URL(request.url).searchParams;
        const cursor = params.get("cursor") ?? "";
        seen.push(cursor);
        windows.push(`${params.get("from")}|${params.get("to")}`);
        if (cursor === "cursor-page-2") {
          return HttpResponse.json({
            items: [item("log-page-2", "second page log", "2026-12-30T11:59:00Z")],
            coverage: "unknown",
          });
        }
        return HttpResponse.json({
          items: [item("log-page-1", "first page log", "2026-12-30T12:00:00Z")],
          nextCursor: "cursor-page-2",
          coverage: "unknown",
        });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<LogExplorer />, { route: "/logs?window=1h" });
    expect(await screen.findByText("first page log")).toBeInTheDocument();
    expect(screen.queryByText("second page log")).toBeNull();
    await user.click(screen.getByRole("button", { name: "Next" }));
    expect(await screen.findByText("second page log")).toBeInTheDocument();
    expect(screen.queryByText("first page log")).toBeNull();
    expect(seen).toContain("cursor-page-2");
    expect(new Set(windows).size).toBe(1);
    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(await screen.findByText("first page log")).toBeInTheDocument();
    expect(screen.queryByText("second page log")).toBeNull();
  });

  it("starts on the new owner's first page after an identity switch", async () => {
    const seen: { owner: string; cursor: string }[] = [];
    const item = (id: string, body: string) => ({
      id,
      timestamp: "2026-12-30T12:00:00Z",
      severity: "INFO",
      severityNumber: 9,
      service: "checkout",
      namespace: "shop",
      environment: "prod",
      body,
      attributes: {},
      traceId: "",
      spanId: "",
      truncatedBody: false,
    });
    server.use(
      http.get(`${API}/logs`, ({ request }) => {
        const owner = request.headers.get("X-Heimdall-Owner-Id") ?? "";
        const cursor = new URL(request.url).searchParams.get("cursor") ?? "";
        seen.push({ owner, cursor });
        if (cursor !== "" && owner === "owner-b") {
          return HttpResponse.json(
            { error: { code: "validation", message: "invalid log query" } },
            { status: 400 },
          );
        }
        if (owner === "owner-b") {
          return HttpResponse.json({
            items: [item("log-b", "owner-b first page")],
            coverage: "unknown",
          });
        }
        if (cursor === "cursor-page-2") {
          return HttpResponse.json({
            items: [item("log-page-2", "second page log")],
            coverage: "unknown",
          });
        }
        return HttpResponse.json({
          items: [item("log-page-1", "first page log")],
          nextCursor: "cursor-page-2",
          coverage: "unknown",
        });
      }),
    );
    setTestUrl("/logs?window=1h");
    const queryClient = testQueryClient();
    const tree = (owner: string) => (
      <QueryClientProvider client={queryClient}>
        <TestIdentityProvider ownerId={owner} api={createApiClient(owner, testFetch)}>
          <TooltipProvider>
            <LogExplorer />
          </TooltipProvider>
        </TestIdentityProvider>
      </QueryClientProvider>
    );
    const user = userEvent.setup();
    const view = render(tree("owner-a"));
    expect(await screen.findByText("first page log")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Next" }));
    expect(await screen.findByText("second page log")).toBeInTheDocument();
    view.rerender(tree("owner-b"));
    expect(await screen.findByText("owner-b first page")).toBeInTheDocument();
    expect(screen.queryByText("invalid log query")).toBeNull();
    expect(screen.queryByText("second page log")).toBeNull();
    expect(seen.some((call) => call.owner === "owner-b" && call.cursor === "")).toBe(true);
    expect(seen.some((call) => call.owner === "owner-b" && call.cursor !== "")).toBe(false);
  });

  it("applies URL trace and span filters when the correlated logs link changes the query", async () => {
    const TRACE = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
    const SPAN = "bbbbbbbbbbbbbbbb";
    const seen: { traceId: string; spanId: string; cursor: string }[] = [];
    const item = (id: string, body: string, traceId: string, spanId: string) => ({
      id,
      timestamp: "2026-12-30T12:00:00Z",
      severity: "INFO",
      severityNumber: 9,
      service: "checkout",
      namespace: "shop",
      environment: "prod",
      body,
      attributes: {},
      traceId,
      spanId,
      truncatedBody: false,
    });
    server.use(
      http.get(`${API}/logs`, ({ request }) => {
        const params = new URL(request.url).searchParams;
        const traceId = params.get("traceId") ?? "";
        const spanId = params.get("spanId") ?? "";
        const cursor = params.get("cursor") ?? "";
        seen.push({ traceId, spanId, cursor });
        const items = [
          item("log-span", "span-matched log", TRACE, SPAN),
          item("log-trace", "trace-sibling log", TRACE, "cccccccccccccccc"),
          item("log-other", "uncorrelated log", "", ""),
        ].filter((row) => (!traceId || row.traceId === traceId) && (!spanId || row.spanId === spanId));
        if (cursor === "cursor-page-2" && !traceId) {
          return HttpResponse.json({
            items: [item("log-page-2", "second page log", "", "")],
            coverage: "unknown",
          });
        }
        if (!traceId && cursor === "") {
          return HttpResponse.json({
            items,
            nextCursor: "cursor-page-2",
            coverage: "unknown",
          });
        }
        return HttpResponse.json({ items, coverage: "unknown" });
      }),
    );
    const user = userEvent.setup();
    const view = renderWithProviders(<LogExplorer />, { route: "/logs?window=1h" });
    expect(await screen.findByText("uncorrelated log")).toBeInTheDocument();
    expect(screen.getByText("span-matched log")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Next" }));
    expect(await screen.findByText("second page log")).toBeInTheDocument();
    view.router.navigate(`/logs?window=1h&traceId=${TRACE}`);
    expect(await screen.findByText("span-matched log")).toBeInTheDocument();
    expect(screen.getByText("trace-sibling log")).toBeInTheDocument();
    expect(screen.queryByText("uncorrelated log")).toBeNull();
    expect(screen.queryByText("second page log")).toBeNull();
    expect(seen.some((call) => call.traceId === TRACE && call.spanId === "" && call.cursor === "")).toBe(true);
    view.router.navigate(`/logs?window=1h&traceId=${TRACE}&spanId=${SPAN}`);
    expect(await screen.findByText("span-matched log")).toBeInTheDocument();
    expect(screen.queryByText("trace-sibling log")).toBeNull();
    expect(screen.queryByText("uncorrelated log")).toBeNull();
    expect(seen.some((call) => call.traceId === TRACE && call.spanId === SPAN && call.cursor === "")).toBe(true);
  });

  it("clears leftover search filters when the correlated logs URL changes", async () => {
    const TRACE = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
    const seen: { service: string; q: string; traceId: string }[] = [];
    const item = (id: string, body: string, service: string, traceId: string) => ({
      id,
      timestamp: "2026-12-30T12:00:00Z",
      severity: "INFO",
      severityNumber: 9,
      service,
      namespace: "shop",
      environment: "prod",
      body,
      attributes: {},
      traceId,
      spanId: "bbbbbbbbbbbbbbbb",
      truncatedBody: false,
    });
    server.use(
      http.get(`${API}/logs`, ({ request }) => {
        const params = new URL(request.url).searchParams;
        const service = params.get("service") ?? "";
        const q = params.get("q") ?? "";
        const traceId = params.get("traceId") ?? "";
        seen.push({ service, q, traceId });
        const items = [
          item("log-checkout", "checkout pay completed", "checkout", TRACE),
          item("log-payments", "payments pay completed", "payments", TRACE),
        ].filter(
          (row) =>
            (!service || row.service === service) &&
            (!q || row.body.includes(q)) &&
            (!traceId || row.traceId === traceId),
        );
        return HttpResponse.json({ items, coverage: "unknown" });
      }),
      http.get(`${API}/apm/traces/${TRACE}`, () =>
        HttpResponse.json({
          traceId: TRACE,
          spans: [],
          truncated: false,
          coverage: "unknown",
        }),
      ),
    );
    const user = userEvent.setup();
    const view = renderWithProviders(<LogExplorer />, { route: "/logs?window=1h" });
    expect(await screen.findByText("payments pay completed")).toBeInTheDocument();
    await user.type(screen.getByLabelText("Service"), "checkout");
    await user.type(screen.getByLabelText("Text"), "checkout");
    await user.click(screen.getByRole("button", { name: "Search logs" }));
    expect(await screen.findByText("checkout pay completed")).toBeInTheDocument();
    expect(screen.queryByText("payments pay completed")).toBeNull();
    view.router.navigate(`/logs?window=1h&traceId=${TRACE}`);
    expect(await screen.findByText("checkout pay completed")).toBeInTheDocument();
    expect(screen.getByText("payments pay completed")).toBeInTheDocument();
    expect(seen.some((call) => call.traceId === TRACE && call.service === "" && call.q === "")).toBe(true);
    expect(seen.some((call) => call.traceId === TRACE && (call.service === "checkout" || call.q === "checkout"))).toBe(
      false,
    );
  });
});
