import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import type { Monitor } from "@/api/schemas";
import { monitorFixture, overviewFixture, rowFixture } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";
import { API, server } from "@/test/server";
import MonitorsPage from "./MonitorsPage";

function serveOverview(monitors: () => Monitor[]) {
  server.use(
    http.get(`${API}/overview`, () =>
      HttpResponse.json(
        overviewFixture(
          monitors().map((m) =>
            rowFixture({ monitor: m, status: m.enabled ? "healthy" : "paused", recentChecks: [], latestCheck: null }),
          ),
        ),
      ),
    ),
  );
}

async function openEdit(name: string) {
  const user = userEvent.setup();
  const table = await screen.findByRole("table");
  await user.click(within(table).getByRole("button", { name: `Actions for ${name}` }));
  await user.click(await screen.findByRole("menuitem", { name: /Edit/ }));
  return user;
}

describe("MonitorsPage", () => {
  it("creates a monitor and shows it in the list", async () => {
    const monitors: Monitor[] = [monitorFixture({ id: "a", name: "Alpha" })];
    let body: unknown = null;
    serveOverview(() => monitors);
    server.use(
      http.post(`${API}/monitors`, async ({ request }) => {
        body = await request.json();
        const created = monitorFixture({ id: "b", name: "Beta API", url: "https://beta.test.invalid/health" });
        monitors.push(created);
        return HttpResponse.json(created, { status: 201 });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<MonitorsPage />, { route: "/monitors" });
    await screen.findByRole("table");

    await user.click(screen.getByRole("button", { name: /New monitor/ }));
    const dialog = await screen.findByRole("dialog", { name: "New monitor" });
    await user.type(within(dialog).getByLabelText("Name"), "Beta API");
    await user.type(within(dialog).getByLabelText("URL"), "https://beta.test.invalid/health");
    await user.click(within(dialog).getByRole("button", { name: "Create monitor" }));

    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(body).toEqual({ name: "Beta API", url: "https://beta.test.invalid/health", intervalSeconds: 60, timeoutSeconds: 10 });
    expect(await within(screen.getByRole("table")).findByRole("link", { name: "Beta API" })).toBeInTheDocument();
    expect(screen.getByText(/Created Beta API/)).toBeInTheDocument();
  });

  it("validates locally and maps server field errors", async () => {
    serveOverview(() => [monitorFixture()]);
    server.use(
      http.post(`${API}/monitors`, () =>
        HttpResponse.json(
          {
            error: {
              code: "validation_failed",
              message: "invalid monitor input",
              details: [{ field: "url", message: "destination address is not allowed" }],
            },
          },
          { status: 400 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<MonitorsPage />, { route: "/monitors?create=1" });
    const dialog = await screen.findByRole("dialog", { name: "New monitor" });
    await user.type(within(dialog).getByLabelText("Name"), "Internal");
    await user.type(within(dialog).getByLabelText("URL"), "ftp://nope");
    await user.clear(within(dialog).getByLabelText("Timeout (seconds)"));
    await user.type(within(dialog).getByLabelText("Timeout (seconds)"), "61");
    await user.click(within(dialog).getByRole("button", { name: "Create monitor" }));
    expect(await within(dialog).findByText("Use an absolute http:// or https:// URL.")).toBeInTheDocument();
    expect(within(dialog).getByText("Timeout must be at most 60 seconds.")).toBeInTheDocument();

    await user.clear(within(dialog).getByLabelText("URL"));
    await user.type(within(dialog).getByLabelText("URL"), "http://169.254.169.254/latest");
    await user.clear(within(dialog).getByLabelText("Timeout (seconds)"));
    await user.type(within(dialog).getByLabelText("Timeout (seconds)"), "5");
    await user.click(within(dialog).getByRole("button", { name: "Create monitor" }));
    expect(await within(dialog).findByText("destination address is not allowed")).toBeInTheDocument();
    expect(within(dialog).getByLabelText("URL")).toHaveAttribute("aria-invalid", "true");
  });

  it("never overwrites silently on a 409 and keeps the user's input", async () => {
    const current = monitorFixture({ id: "a", name: "Alpha", url: "https://alpha.test.invalid/", version: 1 });
    const serverCopy = { ...current, url: "https://alpha-v2.test.invalid/", version: 3, updatedAt: "2026-12-15T11:00:00Z" };
    const patches: { ifMatch: string | null; body: unknown }[] = [];
    serveOverview(() => [current]);
    server.use(
      http.patch(`${API}/monitors/a`, async ({ request }) => {
        const ifMatch = request.headers.get("If-Match");
        patches.push({ ifMatch, body: await request.json() });
        if (ifMatch !== "3") {
          return HttpResponse.json({ error: { code: "conflict", message: "version mismatch" } }, { status: 409 });
        }
        return HttpResponse.json({ ...serverCopy, name: "Alpha renamed", version: 4 });
      }),
      http.get(`${API}/monitors/a`, () => HttpResponse.json(serverCopy)),
    );
    renderWithProviders(<MonitorsPage />, { route: "/monitors" });
    const user = await openEdit("Alpha");
    const dialog = await screen.findByRole("dialog", { name: "Edit Alpha" });
    const name = within(dialog).getByLabelText("Name");
    await user.clear(name);
    await user.type(name, "Alpha renamed");
    await user.click(within(dialog).getByRole("button", { name: "Save changes" }));

    const alert = await within(dialog).findByRole("alert");
    expect(alert).toHaveTextContent("This monitor was changed elsewhere");
    expect(alert).toHaveTextContent("version 3");
    expect(within(alert).getByRole("row", { name: /URL/ })).toHaveTextContent("https://alpha-v2.test.invalid/");
    expect(within(dialog).getByLabelText("Name")).toHaveValue("Alpha renamed");
    expect(patches).toHaveLength(1);

    await user.click(within(dialog).getByRole("button", { name: "Apply my edits to v3" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(patches).toHaveLength(2);
    expect(patches[1]).toMatchObject({ ifMatch: "3", body: { name: "Alpha renamed" } });
  });

  it("can discard edits and load the server version after a conflict", async () => {
    const current = monitorFixture({ id: "a", name: "Alpha", version: 1 });
    const serverCopy = { ...current, name: "Alpha (server)", version: 2 };
    serveOverview(() => [current]);
    server.use(
      http.patch(`${API}/monitors/a`, () =>
        HttpResponse.json({ error: { code: "conflict", message: "version mismatch" } }, { status: 409 }),
      ),
      http.get(`${API}/monitors/a`, () => HttpResponse.json(serverCopy)),
    );
    renderWithProviders(<MonitorsPage />, { route: "/monitors" });
    const user = await openEdit("Alpha");
    const dialog = await screen.findByRole("dialog");
    await user.type(within(dialog).getByLabelText("Name"), " mine");
    await user.click(within(dialog).getByRole("button", { name: "Save changes" }));
    await user.click(await within(dialog).findByRole("button", { name: /Discard my edits, load v2/ }));
    expect(within(dialog).getByLabelText("Name")).toHaveValue("Alpha (server)");
    expect(within(dialog).getByText(/Editing version 2/)).toBeInTheDocument();
  });

  it("confirms before pausing and sends the current version", async () => {
    let patch: { ifMatch: string | null; body: unknown } | null = null;
    serveOverview(() => [monitorFixture({ id: "a", name: "Alpha", version: 7 })]);
    server.use(
      http.patch(`${API}/monitors/a`, async ({ request }) => {
        patch = { ifMatch: request.headers.get("If-Match"), body: await request.json() };
        return HttpResponse.json(monitorFixture({ id: "a", name: "Alpha", version: 8, enabled: false }));
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<MonitorsPage />, { route: "/monitors" });
    await user.click(within(await screen.findByRole("table")).getByRole("button", { name: "Actions for Alpha" }));
    await user.click(await screen.findByRole("menuitem", { name: /Pause/ }));
    const confirm = await screen.findByRole("alertdialog", { name: "Pause Alpha?" });
    expect(patch).toBeNull();
    await user.click(within(confirm).getByRole("button", { name: "Pause monitor" }));
    await waitFor(() => expect(patch).toEqual({ ifMatch: "7", body: { enabled: false } }));
    expect(await screen.findByText("Paused Alpha.")).toBeInTheDocument();
  });

  it("filters by status from the URL and labels the scope", async () => {
    serveOverview(() => [
      monitorFixture({ id: "a", name: "Alpha" }),
      monitorFixture({ id: "b", name: "Bravo", enabled: false }),
    ]);
    renderWithProviders(<MonitorsPage />, { route: "/monitors?status=paused" });
    expect(await screen.findByText(/Showing 1 of 2 loaded monitors/)).toBeInTheDocument();
    const table = screen.getByRole("table");
    expect(within(table).getByRole("link", { name: "Bravo" })).toBeInTheDocument();
    expect(within(table).queryByRole("link", { name: "Alpha" })).not.toBeInTheDocument();
  });
});
