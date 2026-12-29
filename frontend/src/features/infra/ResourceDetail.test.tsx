import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { delay, http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import type { InfraDetail, InfraResource } from "@/api/schemas";
import { infraDetailFixture, infraId, infraItemFixture, infraMeasure, infraPoints, infraStale } from "@/test/fixtures";
import { setTestUrl } from "@/test/navigation-mock";
import { renderWithProviders } from "@/test/render";
import { API, serveInfraDetail, server } from "@/test/server";
import ResourceDetail from "./ResourceDetail";

const ID = infraId("a");
const PATH = "/infrastructure/:resourceId";
const open = (window = "1h", id = ID) => renderWithProviders(<ResourceDetail />, { route: `/infrastructure/${id}?window=${window}`, path: PATH });
const serve = (over: Partial<InfraDetail> = {}) => serveInfraDetail(() => infraDetailFixture(over));
const pod: InfraResource = { id: ID, kind: "pod", workloadKind: "", scope: "demo", namespace: "shop", name: "db-0" };
const region = (name: string) => screen.findByRole("region", { name });

describe("ResourceDetail", () => {
  it("shows usage, request, limit and utilization apart from replicas", async () => {
    serve({ children: [infraItemFixture({ ...pod, id: infraId("b"), summary: {} })] });
    open();
    const cpu = await region("CPU");
    for (const text of ["Usage0.75 cores", "Request0.5 cores", "Limit1 core", "Utilization75%"]) expect(cpu).toHaveTextContent(text);
    expect(cpu).not.toHaveTextContent("Desired");
    expect(await region("Memory")).toHaveTextContent("Limit512 MiB");
    const replicas = await region("Replicas");
    expect(replicas).toHaveTextContent("Desired3");
    expect(replicas).toHaveTextContent("Available2");
    expect(replicas).not.toHaveTextContent("cores");
    expect(within(await region("Pods")).getByRole("link", { name: "db-0" })).toHaveAttribute("href", `/infrastructure/${infraId("b")}?window=1h`);
  });

  it("labels each state and leaves gaps open", async () => {
    serve({
      freshness: "stale",
      lastSampleAt: "2026-12-15T11:54:00Z",
      current: {
        "cpu.usage": infraStale(0.5, "cores"),
        "cpu.limit": infraMeasure(null, "cores", { reason: "limit_not_set" }),
        "memory.usage": infraMeasure(1024, "bytes", { status: "partial", reason: "missing_members" }),
      },
      series: [{ metric: "cpu.usage", unit: "cores", points: infraPoints([1, 2, null, 3, 4]) }],
    });
    const { container } = open();
    const cpu = await region("CPU");
    expect(screen.getByRole("note")).toHaveTextContent("last sample was 6m ago");
    expect(cpu).toHaveTextContent("Staleno recent sample · last 0.5 cores 6m ago");
    expect(cpu).toHaveTextContent("Unknownlimit not set");
    expect(await region("Memory")).toHaveTextContent("1 KiBpartial: missing members");
    expect(screen.getByRole("figure", { name: /CPU/ })).toHaveTextContent("1 of 5 steps without data");
    const runs = [...container.querySelectorAll("[data-segment] polyline")].map((l) => l.getAttribute("points")!.split(" "));
    expect(runs.map((r) => r.length)).toEqual([2, 2]);
  });

  it("zooms to the available data on request", async () => {
    serve();
    const { container } = open();
    const button = await screen.findByRole("button", { name: "Zoom to available data" });
    const before = container.querySelector("polyline")?.getAttribute("points");
    await userEvent.click(button);
    expect(button).toHaveTextContent("Show whole window");
    expect(container.querySelector("polyline")?.getAttribute("points")).not.toBe(before);
  });

  it("says so when nothing can be charted", async () => {
    serve({ series: [{ metric: "cpu.usage", unit: "cores", points: infraPoints([null, null]) }] });
    open();
    expect(await screen.findByText("No known values to chart in this window.")).toBeInTheDocument();
  });

  it("marks restarts and instance changes on one history", async () => {
    serve({
      resource: pod,
      parent: infraDetailFixture({}).resource,
      events: [
        { at: "2026-12-15T11:20:00Z", type: "restart", resourceId: infraId("c"), instance: "uid-1" },
        { at: "2026-12-15T11:40:00Z", type: "instance_changed", resourceId: ID, instance: "uid-2" },
      ],
      eventsTruncated: true,
    });
    const { container } = open();
    const events = await region("Lifecycle events");
    expect(events).toHaveTextContent("Restart");
    expect(events).toHaveTextContent("Instance changed");
    expect(events).toHaveTextContent("instance uid-2");
    expect(events).toHaveTextContent("Only the newest 2 events");
    expect(container.querySelectorAll("[data-series]")).toHaveLength(1);
    expect(container.querySelector('[data-event="restart"]')).not.toBeNull();
    expect(container.querySelector('[data-event="instance_changed"]')).not.toBeNull();
    expect(screen.getByRole("link", { name: "web" })).toBeInTheDocument();
  });

  it("does not deny restarts that have no recorded event", async () => {
    serve({ resource: pod, current: { "restarts.increase": infraMeasure(2, "count") } });
    const { container, unmount } = open();
    const events = await region("Lifecycle events");
    expect(events).toHaveTextContent("No lifecycle events observed in this window.");
    expect(events).toHaveTextContent("The restart count grew, but the time of those restarts was not recorded.");
    expect(events).not.toHaveTextContent("No restarts");
    expect(container.querySelector("[data-event]")).toBeNull();
    unmount();

    serve({ resource: pod, current: { "restarts.increase": infraMeasure(0, "count") } });
    open();
    const quiet = await region("Lifecycle events");
    expect(quiet).toHaveTextContent("No lifecycle events observed in this window.");
    expect(quiet).not.toHaveTextContent("restart count grew");
  });

  it("lists host breakdowns separately", async () => {
    serve({
      resource: { ...pod, kind: "host", namespace: "" },
      current: { "cpu.capacity": infraMeasure(4, "cores") },
      breakdowns: [{ dimension: "mountpoint", name: "/data", current: { "filesystem.usage": infraMeasure(2 ** 30, "bytes") } }],
    });
    open();
    expect(await region("Filesystems")).toHaveTextContent("/data1 GiB");
    expect(screen.queryByRole("region", { name: "Containers" })).not.toBeInTheDocument();
  });

  it.each([
    [404, "not_found", "Resource not found"],
    [503, "internal", "Heimdall API error"],
  ])("handles HTTP %i", async (status, code, text) => {
    server.use(http.get(`${API}/infra/resources/:id`, () => HttpResponse.json({ error: { code, message: "x" } }, { status })));
    open();
    expect(await screen.findByText(text)).toBeInTheDocument();
  });

  it("does not query for 7 days or a malformed id", () => {
    const calls = serve();
    open("7d").unmount();
    open("1h", "nope");
    expect(screen.getByText("Resource not found")).toBeInTheDocument();
    expect(calls).toHaveLength(0);
  });

  it("does not draw a slow answer for the previous window", async () => {
    let release = () => {};
    const held = new Promise<void>((resolve) => (release = resolve));
    const calls = serveInfraDetail(async (_id, q) => {
      const old = Date.parse(q.get("to")!) - Date.parse(q.get("from")!) === 3600_000;
      if (old) await held;
      return infraDetailFixture({ resource: { ...pod, name: old ? "old-answer" : "new-answer" } });
    });
    open();
    await waitFor(() => expect(calls).toHaveLength(1));
    setTestUrl(`/infrastructure/${ID}?window=24h`, { resourceId: ID });
    await screen.findByRole("heading", { name: "new-answer" });
    release();
    await delay(50);
    expect(screen.queryByText("old-answer")).not.toBeInTheDocument();
  });
});
