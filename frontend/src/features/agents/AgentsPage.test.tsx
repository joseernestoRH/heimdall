import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import type { Agent } from "@/api/schemas";
import { renderWithProviders } from "@/test/render";
import { API, server } from "@/test/server";
import AgentsPage from "./AgentsPage";

function agentFixture(over: Partial<Agent> = {}): Agent {
  return {
    id: "agent-1",
    ownerId: "owner-a",
    name: "Edge agent",
    status: "online",
    capacity: 4,
    pending: 0,
    assignedMonitors: 1,
    lastHeartbeatAt: "2026-12-16T12:00:00Z",
    ...over,
  };
}

describe("AgentsPage", () => {
  it("lists owner-scoped agents and opens create for admins", async () => {
    const agents = [agentFixture()];
    server.use(
      http.get(`${API}/agents`, () => HttpResponse.json({ items: agents, nextCursor: "" })),
      http.post(`${API}/agents`, async ({ request }) => {
        const body = (await request.json()) as { name: string };
        const created = agentFixture({ id: "agent-2", name: body.name, status: "pending_enrollment", assignedMonitors: 0 });
        agents.push(created);
        return HttpResponse.json(created, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<AgentsPage />, { route: "/agents" });
    expect(await screen.findByRole("link", { name: "Edge agent" })).toBeInTheDocument();
    expect(screen.getByText("Online")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /New agent/ }));
    const dialog = await screen.findByRole("dialog", { name: "New agent" });
    await user.type(within(dialog).getByLabelText("Name"), "Lab agent");
    await user.click(within(dialog).getByRole("button", { name: "Create agent" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(screen.getByText(/Created Lab agent/)).toBeInTheDocument();
  });

  it("rejects cross-owner agent payloads as contract errors", async () => {
    server.use(
      http.get(`${API}/agents`, () =>
        HttpResponse.json({
          items: [agentFixture({ ownerId: "owner-b" })],
          nextCursor: "",
        }),
      ),
    );
    renderWithProviders(<AgentsPage />, { route: "/agents" });
    expect(await screen.findByText(/Unexpected response/)).toBeInTheDocument();
  });
});
