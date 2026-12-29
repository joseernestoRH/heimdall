import { QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { delay, http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { createApiClient } from "@/api/client";
import type { InfraItem } from "@/api/schemas";
import { TooltipProvider } from "@/components/ui/tooltip";
import { TestIdentityProvider } from "@/identity/identity";
import { infraId, infraItemFixture, infraMeasure, infraRangeFixture, infraStale } from "@/test/fixtures";
import { setTestUrl } from "@/test/navigation-mock";
import { renderWithProviders, testQueryClient } from "@/test/render";
import { API, serveInfraList, server, testFetch } from "@/test/server";
import InfraPage from "./InfraPage";

const page = (items: InfraItem[], nextCursor?: string) => ({ ...infraRangeFixture, items, nextCursor });
const spanMs = (q: URLSearchParams) => Date.parse(q.get("to") ?? "") - Date.parse(q.get("from") ?? "");
const ROUTE = "/infrastructure?window=1h";
const usage = {
  "cpu.usage": infraMeasure(1.5, "cores"),
  "cpu.utilization": infraMeasure(0.25, "ratio"),
  "memory.usage": infraMeasure(2 * 2 ** 30, "bytes"),
  "memory.utilization": infraMeasure(0.5, "ratio"),
};
const host = (name: string) => infraItemFixture({ id: infraId("b"), kind: "host", workloadKind: "", namespace: "", scope: "prod", name, summary: usage });

function gate() {
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  return { held, release };
}

function ownerTree(queryClient: ReturnType<typeof testQueryClient>) {
  return (owner: string) => (
    <QueryClientProvider client={queryClient}>
      <TestIdentityProvider ownerId={owner} api={createApiClient(owner, testFetch)}>
        <TooltipProvider>
          <InfraPage />
        </TooltipProvider>
      </TestIdentityProvider>
    </QueryClientProvider>
  );
}

describe("InfraPage", () => {
  it("opens on 1 h and lists every kind with state and units", async () => {
    const calls = serveInfraList(() =>
      page([
        host("box-1"),
        infraItemFixture({ id: infraId("c"), kind: "node", workloadKind: "", namespace: "", name: "node-1", summary: usage }),
        infraItemFixture(),
        infraItemFixture({
          id: infraId("d"),
          kind: "pod",
          workloadKind: "",
          name: "web-1",
          summary: { ...usage, phase: infraMeasure(2, "state", { label: "running" }) },
        }),
      ]),
    );
    const { router } = renderWithProviders(<InfraPage />, { route: "/infrastructure" });
    expect(screen.getByText("Loading resources…")).toBeInTheDocument();
    const table = await screen.findByRole("table");
    const row = (name: string) => within(table).getByRole("row", { name: new RegExp(name) });
    for (const text of ["Host", "prod", "Reporting", "1.5 cores", "25%", "2 GiB", "50%"]) expect(row("box-1")).toHaveTextContent(text);
    expect(row("node-1")).toHaveTextContent("Node");
    expect(row("web-1")).toHaveTextContent("Pod");
    expect(row("web-1")).toHaveTextContent("running");
    const web = within(table).getByRole("link", { name: "web" });
    expect(web).toHaveAttribute("href", `/infrastructure/${infraId("a")}?window=1h`);
    expect(web.closest("tr")).toHaveTextContent("Deployment");
    expect(web.closest("tr")).toHaveTextContent("2 of 3 replicas");
    expect(web.closest("tr")).toHaveTextContent("256 MiB");
    expect(spanMs(calls[0]!)).toBe(3600_000);
    await waitFor(() => expect(router.state.location.search).toContain("window=1h"));
  });

  it("labels stale, unknown and partial values", async () => {
    serveInfraList(() =>
      page([
        {
          ...host("old"),
          freshness: "stale",
          lastSampleAt: "2026-12-15T11:54:00Z",
          summary: { ...usage, "cpu.usage": infraStale(0.5, "cores"), "cpu.utilization": infraStale(null, "ratio") },
        },
        {
          ...host("odd"),
          id: infraId("e"),
          summary: {
            ...usage,
            "cpu.usage": infraMeasure(2, "cores", { status: "partial", reason: "low_coverage" }),
            "cpu.utilization": infraMeasure(null, "ratio", { reason: "limit_not_set" }),
          },
        },
      ]),
    );
    renderWithProviders(<InfraPage />, { route: ROUTE });
    const old = await screen.findByRole("row", { name: /old/ });
    expect(old).toHaveTextContent("Not reporting · seen 6m ago");
    expect(old).toHaveTextContent("Stale");
    expect(old).toHaveTextContent("no recent sample · last 0.5 cores 6m ago");
    const odd = screen.getByRole("row", { name: /odd/ });
    expect(odd).toHaveTextContent("partial: low coverage");
    expect(odd).toHaveTextContent("Unknown · limit not set");
  });

  it("states that 7 days are unsupported without querying", async () => {
    const calls = serveInfraList(() => page([infraItemFixture()]));
    renderWithProviders(<InfraPage />, { route: "/infrastructure?window=7d" });
    expect(screen.getByText("Infrastructure covers at most 24 hours")).toBeInTheDocument();
    expect(calls).toHaveLength(0);
    await userEvent.click(screen.getByRole("button", { name: "Show last 24 hours" }));
    await screen.findByRole("table");
    expect(spanMs(calls[0]!)).toBe(24 * 3600_000);
  });

  it.each([
    [503, "internal", "Heimdall API error"],
    [422, "query_too_broad", "narrow the filters"],
    [429, "rate_limited", "Too many requests"],
  ])("shows a failure on HTTP %i", async (status, code, text) => {
    server.use(http.get(`${API}/infra/resources`, () => HttpResponse.json({ error: { code, message: "failed" } }, { status })));
    renderWithProviders(<InfraPage />, { route: ROUTE });
    expect(await screen.findByRole("alert")).toHaveTextContent(text);
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
  });

  it("explains an empty inventory", async () => {
    serveInfraList(() => page([]));
    renderWithProviders(<InfraPage />, { route: ROUTE });
    expect(await screen.findByText("No infrastructure resources")).toBeInTheDocument();
  });

  it("filters by kind, scope and namespace", async () => {
    const calls = serveInfraList((q) => page(q.get("kind") ? [infraItemFixture()] : [host("box-1")]));
    const user = userEvent.setup();
    renderWithProviders(<InfraPage />, { route: ROUTE });
    await screen.findByRole("link", { name: "box-1" });
    await user.selectOptions(screen.getByLabelText("Kind"), "workload");
    await user.type(screen.getByLabelText("Cluster or environment"), "demo");
    await user.type(screen.getByLabelText("Namespace"), "shop");
    await user.click(screen.getByRole("button", { name: "Apply" }));
    await waitFor(() => expect(calls.at(-1)?.get("namespace")).toBe("shop"));
    expect(calls.at(-1)?.get("kind")).toBe("workload");
    expect(calls.at(-1)?.get("scope")).toBe("demo");
    expect(await screen.findByRole("link", { name: "web" })).toHaveAttribute(
      "href",
      `/infrastructure/${infraId("a")}?kind=workload&scope=demo&namespace=shop&window=1h`,
    );
    await user.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(await screen.findByRole("link", { name: "box-1" })).toBeInTheDocument();
  });

  it("refuses an answer that ignores the filter", async () => {
    serveInfraList(() => page([host("box-1")]));
    renderWithProviders(<InfraPage />, { route: `${ROUTE}&kind=pod` });
    expect(await screen.findByRole("alert")).toHaveTextContent("Unexpected response");
  });

  it("pages and can leave a page that fails", async () => {
    server.use(
      http.get(`${API}/infra/resources`, ({ request }) => {
        const cursor = new URL(request.url).searchParams.get("cursor") ?? "";
        if (cursor === "p3") return HttpResponse.json({ error: { code: "internal", message: "x" } }, { status: 503 });
        return HttpResponse.json(cursor ? page([host("second")], "p3") : page([host("first")], "p2"));
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<InfraPage />, { route: ROUTE });
    await screen.findByRole("link", { name: "first" });
    await user.click(screen.getByRole("button", { name: "Next" }));
    await screen.findByRole("link", { name: "second" });
    await user.click(screen.getByRole("button", { name: "Next" }));
    await screen.findByRole("alert");
    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(await screen.findByRole("link", { name: "second" })).toBeInTheDocument();
  });

  it.each([
    ["window", `${ROUTE.replace("1h", "24h")}`, (q: URLSearchParams) => spanMs(q) === 3600_000],
    ["filter", `${ROUTE}&kind=host`, (q: URLSearchParams) => !q.get("kind")],
  ])("does not draw a slow answer for the previous %s", async (_n, next, isOld) => {
    const { held, release } = gate();
    const calls = serveInfraList(async (q) => {
      if (isOld(q)) await held;
      return page([host(isOld(q) ? "old-answer" : "new-answer")]);
    });
    renderWithProviders(<InfraPage />, { route: ROUTE });
    await waitFor(() => expect(calls).toHaveLength(1));
    setTestUrl(next);
    await screen.findByRole("link", { name: "new-answer" });
    release();
    await delay(50);
    expect(screen.queryByText("old-answer")).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "new-answer" })).toBeInTheDocument();
  });

  it.each([false, true])("never shows another owner's data (slow: %s)", async (slow) => {
    const { held, release } = gate();
    const calls = serveInfraList(async (_q, owner) => {
      if (owner === "owner-a" && slow) await held;
      return page([host(`host-of-${owner}`)]);
    });
    setTestUrl(ROUTE);
    const tree = ownerTree(testQueryClient());
    const view = render(tree("owner-a"));
    if (slow) await waitFor(() => expect(calls).toHaveLength(1));
    else await screen.findByRole("link", { name: "host-of-owner-a" });
    view.rerender(tree("owner-b"));
    expect(screen.queryByText("host-of-owner-a")).not.toBeInTheDocument();
    await screen.findByRole("link", { name: "host-of-owner-b" });
    release();
    await delay(50);
    expect(screen.queryByText("host-of-owner-a")).not.toBeInTheDocument();
  });
});
