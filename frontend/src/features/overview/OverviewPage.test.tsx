import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { checkFixture, monitorFixture, overviewFixture, rowFixture } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";
import { API, server } from "@/test/server";
import OverviewPage from "./OverviewPage";

const rows = [
  rowFixture({ monitor: monitorFixture({ id: "ok", name: "Payments" }) }),
  rowFixture({
    monitor: monitorFixture({ id: "bad", name: "Reporting" }),
    status: "unhealthy",
    latestCheck: checkFixture({ outcome: "unhealthy", statusCode: 503, failureReason: "http_5xx" }),
    openIncident: { id: "bad:2026-12-15T11:00:00.000000000Z", openedAt: "2026-12-15T11:00:00Z" },
  }),
  rowFixture({
    monitor: monitorFixture({ id: "unk", name: "Notifications" }),
    status: "unknown",
    statusResolution: "incomplete",
    latestCheck: null,
    samples: { eligible: 0, healthy: 0, unhealthy: 0, excluded: 40 },
    uptimeRatio: null,
    latencyMs: null,
    truncated: true,
  }),
];

function stubBackground() {
  server.use(
    http.get(`${API}/monitors/:id/checks`, () => HttpResponse.json({ items: [], nextCursor: "" })),
    http.get(`${API}/monitors/:id/incidents`, ({ params }) =>
      HttpResponse.json({
        monitorId: params.id,
        window: { duration: "24h", from: "2026-12-14T12:00:00Z", to: "2026-12-15T12:00:00Z" },
        items: [],
        complete: true,
        nextCursor: "",
      }),
    ),
  );
}

describe("OverviewPage", () => {
  it("shows owner-scoped counts, scope and unhealthy services first", async () => {
    stubBackground();
    server.use(http.get(`${API}/overview`, () => HttpResponse.json(overviewFixture(rows))));
    renderWithProviders(<OverviewPage />);

    expect(await screen.findByText("3 monitors · all monitors for this owner", { selector: "span" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Unhealthy: 1\. Show unhealthy monitors/ })).toHaveAttribute(
      "href",
      "/monitors?window=24h&status=unhealthy",
    );
    expect(screen.getByRole("link", { name: /Open incidents: 1/ })).toHaveAttribute("href", "/incidents?window=24h&status=open");

    const attention = screen.getByRole("region", { name: "Needs attention" });
    const items = within(attention).getAllByRole("listitem");
    expect(items[0]).toHaveTextContent("Reporting");
    expect(items[0]).toHaveTextContent("HTTP 503");
    expect(items[1]).toHaveTextContent("Notifications");
    expect(within(attention).queryByText("Payments")).not.toBeInTheDocument();
  });

  it("navigates to the filtered list from the health distribution", async () => {
    stubBackground();
    server.use(http.get(`${API}/overview`, () => HttpResponse.json(overviewFixture(rows))));
    const { router } = renderWithProviders(<OverviewPage />);
    await userEvent.click(await screen.findByRole("button", { name: /Unknown: 1 of 3\. Show unknown monitors/ }));
    expect(router.state.location.pathname).toBe("/monitors");
    expect(router.state.location.search).toBe("?window=24h&status=unknown");
  });

  it("refetches with the new window when the window changes", async () => {
    stubBackground();
    const windows: string[] = [];
    server.use(
      http.get(`${API}/overview`, ({ request }) => {
        windows.push(new URL(request.url).searchParams.get("window") ?? "");
        return HttpResponse.json(overviewFixture(rows));
      }),
    );
    const { router } = renderWithProviders(<OverviewPage />, { route: "/?window=24h" });
    await screen.findByText("Health distribution");
    await router.navigate("/?window=7d");
    await waitFor(() => expect(windows).toContain("7d"));
    expect(windows[0]).toBe("24h");
  });

  it("labels page-local counts when more monitors exist", async () => {
    stubBackground();
    server.use(
      http.get(`${API}/overview`, () =>
        HttpResponse.json(
          overviewFixture(rows, {
            scope: {
              monitors: 3,
              complete: false,
              hasMore: true,
              wholeFleet: false,
              nextCursor: "next",
              pageLimit: 3,
              perMonitorSampleLimit: 2000,
              recentLimit: 30,
              deadlineMs: 5000,
            },
          }),
        ),
      ),
    );
    renderWithProviders(<OverviewPage />);
    expect(await screen.findByText(/describe only these 3 monitors, not the whole fleet/)).toBeInTheDocument();
    expect(screen.getAllByText("3 monitors in this page · more exist").length).toBeGreaterThan(0);
  });

  it("shows an unknown incident state on the health matrix when the lookup is incomplete", async () => {
    stubBackground();
    server.use(
      http.get(`${API}/overview`, () =>
        HttpResponse.json(
          overviewFixture([
            rowFixture({
              monitor: monitorFixture({ id: "unk-inc", name: "Checkout" }),
              openIncident: null,
              openIncidentKnown: false,
            }),
          ]),
        ),
      ),
    );
    renderWithProviders(<OverviewPage />);
    const table = await screen.findByRole("table", { name: /Service health/ });
    const row = within(table).getByRole("link", { name: "Checkout" }).closest("tr");
    expect(row).not.toBeNull();
    expect(within(row as HTMLElement).getByText("Incident status unknown")).toBeInTheDocument();
    expect(within(row as HTMLElement).queryByRole("link", { name: /Open incident on Checkout/ })).not.toBeInTheDocument();
  });

  it("shows unknown and unmeasured rows truthfully", async () => {
    stubBackground();
    server.use(http.get(`${API}/overview`, () => HttpResponse.json(overviewFixture(rows))));
    renderWithProviders(<OverviewPage />);
    const table = await screen.findByRole("table", { name: /Service health/ });
    const row = within(table).getByRole("link", { name: "Notifications" }).closest("tr");
    expect(row).not.toBeNull();
    expect(within(row as HTMLElement).getByText("Not measured")).toBeInTheDocument();
    expect(within(row as HTMLElement).getByText("Not found in budget")).toBeInTheDocument();
    expect(within(row as HTMLElement).queryByText("100%")).not.toBeInTheDocument();
  });

  it("shows an empty state with a create action", async () => {
    server.use(http.get(`${API}/overview`, () => HttpResponse.json(overviewFixture([]))));
    renderWithProviders(<OverviewPage />);
    expect(await screen.findByText("No monitors yet")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Create a monitor/ })).toHaveAttribute("href", "/monitors?window=24h&create=1");
  });

  it("shows an actionable error and recovers on retry", async () => {
    let fail = true;
    stubBackground();
    server.use(
      http.get(`${API}/overview`, () =>
        fail
          ? HttpResponse.json({ error: { code: "internal", message: "boom" } }, { status: 500 })
          : HttpResponse.json(overviewFixture(rows)),
      ),
    );
    renderWithProviders(<OverviewPage />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Heimdall API error");
    fail = false;
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("Health distribution")).toBeInTheDocument();
  });
});
