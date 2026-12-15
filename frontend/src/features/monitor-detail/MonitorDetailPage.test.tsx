import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import type { Check, MonitorSummary } from "@/api/schemas";
import { checkFixture, coverageFixture, incidentFixture, latencyFixture, monitorFixture, T0 } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";
import { API, server } from "@/test/server";
import MonitorDetailPage from "./MonitorDetailPage";

function summaryFixture(over: Partial<MonitorSummary> = {}): MonitorSummary {
  return {
    monitorId: "m1",
    status: "healthy",
    statusResolution: "resolved",
    latestCheck: checkFixture(),
    window: { duration: "24h", from: "2026-12-14T12:00:00Z", to: T0 },
    coverage: coverageFixture(),
    samples: { eligible: 100, healthy: 99, unhealthy: 1, excluded: 0 },
    uptimeRatio: 0.99,
    latencyMs: latencyFixture,
    truncated: false,
    calculatedAt: T0,
    retentionDays: 7,
    ...over,
  };
}

interface ChecksCall {
  from: string | null;
  to: string | null;
  cursor: string | null;
}

/** Serves every detail endpoint; the checks table gets two pages. */
function serveDetail(summary: MonitorSummary, opts: { checks?: Check[] } = {}) {
  const calls: ChecksCall[] = [];
  server.use(
    http.get(`${API}/monitors/m1`, () => HttpResponse.json(monitorFixture({ enabled: summary.status !== "paused" }))),
    http.get(`${API}/monitors/m1/summary`, () => HttpResponse.json(summary)),
    http.get(`${API}/monitors/m1/incidents`, ({ request }) => {
      const window = new URL(request.url).searchParams.get("window") ?? "24h";
      return HttpResponse.json({
        monitorId: "m1",
        window: { duration: window, from: "2026-12-14T12:00:00Z", to: T0 },
        items: [incidentFixture()],
        complete: true,
        nextCursor: "",
      });
    }),
    http.get(`${API}/monitors/m1/checks`, ({ request }) => {
      const p = new URL(request.url).searchParams;
      // The latency series uses limit=100; the history table uses 25.
      if (p.get("limit") === "100") return HttpResponse.json({ items: opts.checks ?? [checkFixture()], nextCursor: "" });
      const call = { from: p.get("from"), to: p.get("to"), cursor: p.get("cursor") };
      calls.push(call);
      const page2 = call.cursor === "page-2";
      return HttpResponse.json({
        items: [checkFixture({ id: page2 ? "old" : "new", statusCode: page2 ? 503 : 200, outcome: page2 ? "unhealthy" : "healthy" })],
        nextCursor: page2 ? "" : "page-2",
      });
    }),
  );
  return calls;
}

function render(route = "/monitors/m1?window=24h") {
  return renderWithProviders(<MonitorDetailPage />, { route, path: "/monitors/:monitorId" });
}

describe("MonitorDetailPage", () => {
  it("pages history inside a fixed range and resets the cursor when the window changes", async () => {
    const calls = serveDetail(summaryFixture());
    const user = userEvent.setup();
    const { router } = render();

    const history = (await screen.findByText("Check history")).closest("section")!;
    await within(history).findByText("200");
    const first = calls.at(-1)!;
    expect(first.cursor).toBeNull();
    const rangeText = within(history).getByTestId("checks-range").textContent;
    expect(rangeText).toContain("page 1");

    await user.click(within(history).getByRole("button", { name: /Older/ }));
    await within(history).findByText("503");
    const second = calls.at(-1)!;
    expect(second).toEqual({ from: first.from, to: first.to, cursor: "page-2" });
    expect(within(history).getByTestId("checks-range").textContent).toBe(rangeText!.replace("page 1", "page 2"));

    await user.click(within(history).getByRole("button", { name: /Newer/ }));
    await within(history).findByText("200");
    expect(within(history).getByTestId("checks-range").textContent).toBe(rangeText);

    await user.click(within(history).getByRole("button", { name: /Older/ }));
    await within(history).findByText("503");
    await act(() => router.navigate("/monitors/m1?window=7d"));
    const reset = await waitFor(() => {
      const c = calls.at(-1)!;
      expect(c.cursor).toBeNull();
      return c;
    });
    const span = Date.parse(reset.to!) - Date.parse(reset.from!);
    expect(span).toBe(7 * 24 * 3600 * 1000);
    expect(within(screen.getByText("Check history").closest("section")!).getByTestId("checks-range").textContent).toContain("page 1");
  });

  it("shows a not-found state without leaking whether another owner has it", async () => {
    server.use(
      http.get(`${API}/monitors/m1`, () =>
        HttpResponse.json({ error: { code: "not_found", message: "monitor not found" } }, { status: 404 }),
      ),
      http.get(`${API}/monitors/m1/summary`, () =>
        HttpResponse.json({ error: { code: "not_found", message: "monitor not found" } }, { status: 404 }),
      ),
    );
    render();
    expect(await screen.findByText("Monitor not found")).toBeInTheDocument();
    expect(screen.getByText(/belongs to another owner/)).toBeInTheDocument();
  });

  it("explains paused status without inventing uptime", async () => {
    serveDetail(summaryFixture({ status: "paused", uptimeRatio: null, latencyMs: null, latestCheck: null, samples: { eligible: 0, healthy: 0, unhealthy: 0, excluded: 0 } }));
    render();
    expect(await screen.findByText(/Paused: no checks are scheduled/)).toBeInTheDocument();
    expect(screen.getAllByText("Paused").length).toBeGreaterThan(0);
    expect(screen.queryByText(/100%|0%/)).not.toBeInTheDocument();
    expect(screen.getByText("No eligible check found.")).toBeInTheDocument();
  });

  it("explains pending and unknown resolutions", async () => {
    serveDetail(summaryFixture({ status: "pending", statusResolution: "no_eligible_checks", latestCheck: null, uptimeRatio: null }));
    const { unmount } = render();
    expect(await screen.findByText(/Pending: no eligible check exists/)).toBeInTheDocument();
    unmount();

    serveDetail(
      summaryFixture({ status: "unknown", statusResolution: "incomplete", latestCheck: null }),
      { checks: [checkFixture({ outcome: "unhealthy", failureReason: "canceled", statusCode: null, durationMs: 0 })] },
    );
    render();
    expect(await screen.findByText(/Status unknown: the newest eligible check was not found/)).toBeInTheDocument();
    expect(await screen.findByText(/every loaded check was canceled/)).toBeInTheDocument();
  });

  it("discloses partial statistics when the summary is truncated", async () => {
    serveDetail(
      summaryFixture({
        truncated: true,
        coverage: coverageFixture({ complete: false, truncatedReason: "sample_limit", from: "2026-12-15T06:00:00Z" }),
      }),
    );
    render();
    expect(await screen.findByText(/Statistics are partial/)).toBeInTheDocument();
  });

  it("links window incidents to their detail page", async () => {
    serveDetail(summaryFixture());
    render();
    const panel = (await screen.findByText("Incidents in window")).closest("section")!;
    const link = await within(panel).findByRole("link", { name: /Test monitor/ });
    expect(link.getAttribute("href")).toContain(`/incidents/${encodeURIComponent(incidentFixture().id)}`);
  });
});
