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
function serveDetail(summary: MonitorSummary, opts: { checks?: Check[]; monitor?: ReturnType<typeof monitorFixture>; incidents?: ReturnType<typeof incidentFixture>[] } = {}) {
  const calls: ChecksCall[] = [];
  const seriesCalls: Array<string | null> = [];
  server.use(
    http.get(`${API}/monitors/m1`, () =>
      HttpResponse.json(opts.monitor ?? monitorFixture({ enabled: summary.status !== "paused" })),
    ),
    http.get(`${API}/monitors/m1/summary`, () => HttpResponse.json(summary)),
    http.get(`${API}/monitors/m1/incidents`, ({ request }) => {
      const window = new URL(request.url).searchParams.get("window") ?? "24h";
      return HttpResponse.json({
        monitorId: "m1",
        window: { duration: window, from: "2026-12-14T12:00:00Z", to: T0 },
        items: opts.incidents ?? [incidentFixture()],
        complete: true,
        nextCursor: "",
      });
    }),
    http.get(`${API}/monitors/m1/checks`, ({ request }) => {
      const p = new URL(request.url).searchParams;
      // The latency series uses limit=100; the history table uses 25.
      if (p.get("limit") === "100") {
        seriesCalls.push(p.get("locationId"));
        const locationId = p.get("locationId");
        const items = (opts.checks ?? [checkFixture()]).filter((c) => !locationId || (c.locationId || "public") === locationId);
        return HttpResponse.json({ items, nextCursor: "" });
      }
      const call = { from: p.get("from"), to: p.get("to"), cursor: p.get("cursor") };
      calls.push(call);
      const page2 = call.cursor === "page-2";
      const items = opts.checks ?? [
        checkFixture({ id: page2 ? "old" : "new", statusCode: page2 ? 503 : 200, outcome: page2 ? "unhealthy" : "healthy" }),
      ];
      return HttpResponse.json({
        items,
        nextCursor: opts.checks ? "" : page2 ? "" : "page-2",
      });
    }),
  );
  return { calls, seriesCalls };
}

function render(route = "/monitors/m1?window=24h") {
  return renderWithProviders(<MonitorDetailPage />, { route, path: "/monitors/:monitorId" });
}

describe("MonitorDetailPage", () => {
  it("pages history inside a fixed range and resets the cursor when the window changes", async () => {
    const { calls } = serveDetail(summaryFixture());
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

  it("shows the remaining location summary after reducing to one location", async () => {
    serveDetail(
      summaryFixture({
        status: "unhealthy",
        uptimeRatio: 0.5,
        samples: { eligible: 2, healthy: 1, unhealthy: 1, excluded: 0 },
        locations: [
          {
            locationId: "public",
            status: "healthy",
            statusResolution: "resolved",
            latestCheck: checkFixture({ locationId: "public" }),
            coverage: coverageFixture(),
            samples: { eligible: 1, healthy: 1, unhealthy: 0, excluded: 0 },
            uptimeRatio: 1,
            latencyMs: latencyFixture,
          },
        ],
      }),
      { monitor: monitorFixture({ locations: [{ type: "public" }] }) },
    );
    render();
    expect(await screen.findByText("100%")).toBeInTheDocument();
    expect(screen.queryByText("50%")).not.toBeInTheDocument();
    expect(screen.getAllByText("Healthy").length).toBeGreaterThan(0);
  });

  it("loads current location series and keeps labeled history from a removed location", async () => {
    const { seriesCalls } = serveDetail(summaryFixture({ locations: [{
      locationId: "public",
      status: "healthy",
      statusResolution: "resolved",
      latestCheck: checkFixture({ locationId: "public" }),
      coverage: coverageFixture(),
      samples: { eligible: 1, healthy: 1, unhealthy: 0, excluded: 0 },
      uptimeRatio: 1,
      latencyMs: latencyFixture,
    }] }), {
      monitor: monitorFixture({ locations: [{ type: "public" }] }),
      checks: [
        checkFixture({ id: "pub", locationId: "public", durationMs: 40 }),
        checkFixture({ id: "old-agent", locationId: "agent:agent-a", durationMs: 900, outcome: "unhealthy", failureReason: "timeout", statusCode: null }),
      ],
    });
    render();
    const history = (await screen.findByText("Check history")).closest("section")!;
    expect(await within(history).findByText("agent:agent-a")).toBeInTheDocument();
    await waitFor(() => expect(seriesCalls).toContain("public"));
    expect(seriesCalls.every((id) => id === "public")).toBe(true);
    expect(await screen.findByText(/retained checks in the window for public/)).toBeInTheDocument();
  });

  it("overlays only the chart location's incidents and labels retained incident history", async () => {
    serveDetail(
      summaryFixture({
        locations: [
          {
            locationId: "public",
            status: "healthy",
            statusResolution: "resolved",
            latestCheck: checkFixture({ locationId: "public" }),
            coverage: coverageFixture(),
            samples: { eligible: 1, healthy: 1, unhealthy: 0, excluded: 0 },
            uptimeRatio: 1,
            latencyMs: latencyFixture,
          },
          {
            locationId: "agent:agent-a",
            status: "unhealthy",
            statusResolution: "resolved",
            latestCheck: checkFixture({ locationId: "agent:agent-a", outcome: "unhealthy", failureReason: "timeout", statusCode: null }),
            coverage: coverageFixture(),
            samples: { eligible: 1, healthy: 0, unhealthy: 1, excluded: 0 },
            uptimeRatio: 0,
            latencyMs: null,
          },
        ],
      }),
      {
        monitor: monitorFixture({
          locations: [
            { type: "public" },
            { type: "agent", agentId: "agent-a", alias: "private-health" },
          ],
        }),
        checks: [
          checkFixture({ id: "pub", locationId: "public" }),
          checkFixture({ id: "agent", locationId: "agent:agent-a", outcome: "unhealthy", failureReason: "timeout", statusCode: null }),
        ],
        incidents: [
          incidentFixture({ id: "pub-inc", locationId: "public", openedAt: "2026-12-15T10:00:00Z" }),
          incidentFixture({ id: "agent-inc", locationId: "agent:agent-a", openedAt: "2026-12-15T11:00:00Z", state: "open", resolvedAt: null, durationSeconds: null }),
        ],
      },
    );
    render();
    expect(await screen.findByText(/retained checks in the window for public/)).toBeInTheDocument();
    expect(screen.getByText("Dec 15, 10:00 UTC")).toBeInTheDocument();
    expect(screen.getByText("Dec 15, 11:00 UTC")).toBeInTheDocument();
    const latency = (await screen.findByText("Latency")).closest("section")!;
    const publicChart = within(latency).getByText("public").closest("div")!;
    expect(within(publicChart).getByText("Dec 15, 10:00 UTC")).toBeInTheDocument();
    expect(within(publicChart).queryByText("Dec 15, 11:00 UTC")).not.toBeInTheDocument();
    const incidents = (await screen.findByText("Incidents in window")).closest("section")!;
    expect(within(incidents).getAllByText(/agent:agent-a/).length).toBeGreaterThan(0);
    expect(within(incidents).getByText("pub-inc · public")).toBeInTheDocument();
    expect(within(incidents).getByText("agent-inc · agent:agent-a")).toBeInTheDocument();
  });

  it("labels a legacy window incident without location as public", async () => {
    const { locationId: _omit, ...legacy } = incidentFixture({ id: "legacy-inc" });
    serveDetail(summaryFixture(), { incidents: [legacy as ReturnType<typeof incidentFixture>] });
    render();
    expect(await screen.findByText("legacy-inc · public")).toBeInTheDocument();
  });
});
