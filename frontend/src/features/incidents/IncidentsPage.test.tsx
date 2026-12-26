import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import type { IncidentDetail } from "@/api/schemas";
import { incidentFixture } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";
import { API, server } from "@/test/server";
import IncidentDetailPage from "./IncidentDetailPage";
import IncidentsPage from "./IncidentsPage";

interface ListCall {
  status: string | null;
  cursor: string | null;
}

function serveList() {
  const calls: ListCall[] = [];
  server.use(
    http.get(`${API}/incidents`, ({ request }) => {
      const p = new URL(request.url).searchParams;
      const call = { status: p.get("status"), cursor: p.get("cursor") };
      calls.push(call);
      if (call.status === "open") {
        return HttpResponse.json({ items: [incidentFixture({ id: "open-1", state: "open", resolvedAt: null, durationSeconds: null })], nextCursor: "" });
      }
      if (call.cursor === "p2") {
        return HttpResponse.json({ items: [incidentFixture({ id: "old-1", monitorName: null, monitorId: "gone" })], nextCursor: "" });
      }
      return HttpResponse.json({ items: [incidentFixture({ id: "new-1" })], nextCursor: "p2" });
    }),
  );
  return calls;
}

describe("IncidentsPage", () => {
  it("resets the cursor when the state filter changes", async () => {
    const calls = serveList();
    const user = userEvent.setup();
    const { router } = renderWithProviders(<IncidentsPage />, { route: "/incidents" });

    const table = await screen.findByRole("table");
    expect(within(table).getByRole("link", { name: "Test monitor" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /Older/ }));

    const older = await screen.findByRole("table");
    expect(await within(older).findByText("Deleted monitor")).toBeInTheDocument();
    expect(within(older).queryByRole("link", { name: "Deleted monitor" })).not.toBeInTheDocument();
    expect(calls.at(-1)).toEqual({ status: "all", cursor: "p2" });

    await user.click(screen.getByRole("radio", { name: "Open" }));
    expect(await within(await screen.findByRole("table")).findByText("Still open")).toBeInTheDocument();
    expect(calls.at(-1)).toEqual({ status: "open", cursor: null });
    expect(router.state.location.search).toContain("status=open");
    expect(screen.getByText(/Page 1/)).toBeInTheDocument();
  });

  it("labels incident history with location including a removed agent location", async () => {
    server.use(
      http.get(`${API}/incidents`, () =>
        HttpResponse.json({
          items: [incidentFixture({ id: "agent-1", locationId: "agent:agent-a" })],
          nextCursor: "",
        }),
      ),
    );
    renderWithProviders(<IncidentsPage />, { route: "/incidents" });
    expect(await screen.findByText("agent:agent-a")).toBeInTheDocument();
  });

  it("treats a legacy incident without locationId as public", async () => {
    const { locationId: _omit, ...legacy } = incidentFixture();
    server.use(http.get(`${API}/incidents`, () => HttpResponse.json({ items: [legacy], nextCursor: "" })));
    renderWithProviders(<IncidentsPage />, { route: "/incidents" });
    expect(await screen.findByText("public")).toBeInTheDocument();
  });

  it("shows a truthful empty state for open incidents", async () => {
    server.use(http.get(`${API}/incidents`, () => HttpResponse.json({ items: [], nextCursor: "" })));
    renderWithProviders(<IncidentsPage />, { route: "/incidents?status=open" });
    expect(await screen.findByText("No open incidents")).toBeInTheDocument();
  });

  it("shows an actionable error without raw server detail", async () => {
    server.use(
      http.get(`${API}/incidents`, () =>
        HttpResponse.json({ error: { code: "internal", message: "dynamodb: secret-table-arn failure" } }, { status: 500 }),
      ),
    );
    renderWithProviders(<IncidentsPage />, { route: "/incidents" });
    expect(await screen.findByRole("button", { name: /Retry/ })).toBeInTheDocument();
    expect(screen.queryByText(/secret-table-arn/)).not.toBeInTheDocument();
  });
});

describe("IncidentDetailPage", () => {
  function renderDetail(id: string) {
    return renderWithProviders(<IncidentDetailPage />, {
      route: `/incidents/${encodeURIComponent(id)}`,
      path: "/incidents/:incidentId",
    });
  }

  it("shows timestamps, the monitor link and delivery states without destinations", async () => {
    const detail: IncidentDetail = {
      ...incidentFixture(),
      deliveries: [
        { type: "opened", state: "delivered", attempts: 1, lastError: null, nextAttemptAt: null, createdAt: "2026-12-15T10:00:00Z", updatedAt: "2026-12-15T10:00:01Z" },
        { type: "resolved", state: "dead_lettered", attempts: 8, lastError: "http_5xx", nextAttemptAt: null, createdAt: "2026-12-15T10:05:00Z", updatedAt: "2026-12-15T11:00:00Z" },
      ],
    };
    server.use(http.get(`${API}/incidents/:id`, () => HttpResponse.json(detail)));
    renderDetail(detail.id);

    expect(await screen.findByRole("heading", { name: /Incident on Test monitor/ })).toBeInTheDocument();
    expect(screen.getByText("2026-12-15 10:00:00 UTC")).toBeInTheDocument();
    expect(screen.getByText("2026-12-15 10:05:00 UTC")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Test monitor" }).getAttribute("href")).toContain("/monitors/m1");
    expect(screen.getByText("Delivered")).toBeInTheDocument();
    expect(screen.getByText("Gave up (dead-lettered)")).toBeInTheDocument();
    expect(screen.getByText(/Last error class: http_5xx/)).toBeInTheDocument();
    expect(screen.getByText(detail.id)).toBeInTheDocument();
    expect(screen.getByText("public")).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/https?:\/\//);
  });

  it("labels incident detail with an agent location", async () => {
    const detail: IncidentDetail = {
      ...incidentFixture({ id: "agent-detail", locationId: "agent:agent-a" }),
      deliveries: [],
    };
    server.use(http.get(`${API}/incidents/:id`, () => HttpResponse.json(detail)));
    renderDetail(detail.id);
    expect(await screen.findByText("agent-detail")).toBeInTheDocument();
    expect(screen.getByText("agent:agent-a")).toBeInTheDocument();
  });

  it("treats a legacy incident detail without locationId as public", async () => {
    const { locationId: _omit, ...legacy } = incidentFixture({ id: "legacy-detail" });
    server.use(http.get(`${API}/incidents/:id`, () => HttpResponse.json({ ...legacy, deliveries: [] })));
    renderDetail("legacy-detail");
    expect(await screen.findByText("legacy-detail")).toBeInTheDocument();
    expect(screen.getByText("public")).toBeInTheDocument();
  });

  it("labels a deleted monitor and a still-open duration", async () => {
    server.use(
      http.get(`${API}/incidents/:id`, () =>
        HttpResponse.json({ ...incidentFixture({ monitorName: null, state: "open", resolvedAt: null, durationSeconds: null }), deliveries: [] }),
      ),
    );
    renderDetail("x");
    expect(await screen.findByText("deleted monitor")).toBeInTheDocument();
    expect(screen.getByText("Still open")).toBeInTheDocument();
    expect(screen.getByText(/so far/)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /deleted monitor/i })).not.toBeInTheDocument();
  });

  it("shows not-found for unknown or foreign incidents", async () => {
    server.use(
      http.get(`${API}/incidents/:id`, () => HttpResponse.json({ error: { code: "not_found", message: "incident not found" } }, { status: 404 })),
    );
    renderDetail("nope");
    expect(await screen.findByText("Incident not found")).toBeInTheDocument();
  });
});
