import { screen } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { apmRangeFixture } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";
import { API, server } from "@/test/server";
import ServiceMap from "./ServiceMap";

vi.mock("@xyflow/react", () => ({
  ReactFlow: ({
    nodes,
    edges,
    children,
  }: {
    nodes?: { id: string; data?: { label?: string } }[];
    edges?: { id: string }[];
    children?: ReactNode;
  }) => (
    <div>
      <ul aria-label="Graph node ids">
        {nodes?.map((node) => (
          <li key={node.id}>{node.id}</li>
        ))}
      </ul>
      <ul aria-label="Graph node labels">
        {nodes?.map((node) => (
          <li key={`${node.id}-label`}>{node.data?.label}</li>
        ))}
      </ul>
      <ul aria-label="Graph edge ids">
        {edges?.map((edge) => (
          <li key={edge.id}>{edge.id}</li>
        ))}
      </ul>
      {children}
    </div>
  ),
  Background: () => null,
  Controls: () => null,
}));

describe("ServiceMap", () => {
  it("lists an observed edge and labels incident navigation", async () => {
    server.use(
      http.get(`${API}/apm/service-map`, () =>
        HttpResponse.json({
          from: apmRangeFixture.from,
          to: apmRangeFixture.to,
          coverage: "unknown",
          nodes: [
            { namespace: "demo", name: "apm-java", environment: "local" },
            { namespace: "demo", name: "apm-go", environment: "local" },
          ],
          edges: [
            {
              from: { namespace: "demo", name: "apm-java", environment: "local" },
              to: { namespace: "demo", name: "apm-go", environment: "local" },
              observations: 1,
            },
          ],
          truncated: false,
          incomplete: false,
        }),
      ),
    );
    renderWithProviders(<ServiceMap />, { route: "/apm/map?window=1h" });
    expect(await screen.findByRole("link", { name: "demo/apm-java · local" })).toHaveAttribute(
      "href",
      "/apm/service?service=apm-java&namespace=demo&environment=local&window=1h",
    );
    expect(screen.getByRole("list", { name: "Service map edges" })).toHaveTextContent(
      "demo/apm-java · local → demo/apm-go · local · 1 observation",
    );
    expect(screen.getByRole("link", { name: "Open incidents" })).toHaveAttribute("href", "/incidents");
    expect(screen.getByText(/navigation only/)).toBeInTheDocument();
  });

  it("keeps the same service names distinct across environments", async () => {
    server.use(
      http.get(`${API}/apm/service-map`, () =>
        HttpResponse.json({
          from: apmRangeFixture.from,
          to: apmRangeFixture.to,
          coverage: "unknown",
          nodes: [
            { namespace: "demo", name: "pay", environment: "dev" },
            { namespace: "demo", name: "ledger", environment: "dev" },
            { namespace: "demo", name: "pay", environment: "prod" },
            { namespace: "demo", name: "ledger", environment: "prod" },
          ],
          edges: [
            {
              from: { namespace: "demo", name: "pay", environment: "dev" },
              to: { namespace: "demo", name: "ledger", environment: "dev" },
              observations: 1,
            },
            {
              from: { namespace: "demo", name: "pay", environment: "prod" },
              to: { namespace: "demo", name: "ledger", environment: "prod" },
              observations: 2,
            },
          ],
          truncated: false,
          incomplete: false,
        }),
      ),
    );
    renderWithProviders(<ServiceMap />, { route: "/apm/map?window=1h" });
    expect(await screen.findByRole("link", { name: "demo/pay · dev" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "demo/pay · prod" })).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "Service map edges" })).toHaveTextContent("demo/pay · dev → demo/ledger · dev · 1 observation");
    expect(screen.getByRole("list", { name: "Service map edges" })).toHaveTextContent("demo/pay · prod → demo/ledger · prod · 2 observations");
    const nodeIds = screen.getByRole("list", { name: "Graph node ids" }).textContent ?? "";
    const edgeIds = screen.getByRole("list", { name: "Graph edge ids" }).textContent ?? "";
    expect(nodeIds).toContain(JSON.stringify(["demo", "pay", "dev"]));
    expect(nodeIds).toContain(JSON.stringify(["demo", "pay", "prod"]));
    expect(edgeIds).toContain(JSON.stringify([["demo", "pay", "dev"], ["demo", "ledger", "dev"]]));
    expect(edgeIds).toContain(JSON.stringify([["demo", "pay", "prod"], ["demo", "ledger", "prod"]]));
    expect(screen.getByRole("list", { name: "Graph node labels" })).toHaveTextContent("demo/pay · dev");
    expect(screen.getByRole("list", { name: "Graph node labels" })).toHaveTextContent("demo/pay · prod");
  });

  it("keeps slash-bearing names and namespaces as distinct graph identities", async () => {
    server.use(
      http.get(`${API}/apm/service-map`, () =>
        HttpResponse.json({
          from: apmRangeFixture.from,
          to: apmRangeFixture.to,
          coverage: "unknown",
          nodes: [
            { namespace: "a/b", name: "c", environment: "prod" },
            { namespace: "a", name: "b/c", environment: "prod" },
            { namespace: "a/b", name: "d", environment: "prod" },
            { namespace: "a", name: "b/d", environment: "prod" },
          ],
          edges: [
            {
              from: { namespace: "a/b", name: "c", environment: "prod" },
              to: { namespace: "a/b", name: "d", environment: "prod" },
              observations: 1,
            },
            {
              from: { namespace: "a", name: "b/c", environment: "prod" },
              to: { namespace: "a", name: "b/d", environment: "prod" },
              observations: 2,
            },
          ],
          truncated: false,
          incomplete: false,
        }),
      ),
    );
    renderWithProviders(<ServiceMap />, { route: "/apm/map?window=1h" });
    expect(await screen.findByRole("list", { name: "Service map nodes" })).toBeInTheDocument();
    const nodeIds = [...screen.getByRole("list", { name: "Graph node ids" }).querySelectorAll("li")].map(
      (item) => item.textContent,
    );
    const edgeIds = [...screen.getByRole("list", { name: "Graph edge ids" }).querySelectorAll("li")].map(
      (item) => item.textContent,
    );
    expect(new Set(nodeIds).size).toBe(4);
    expect(new Set(edgeIds).size).toBe(2);
    expect(nodeIds).toContain(JSON.stringify(["a/b", "c", "prod"]));
    expect(nodeIds).toContain(JSON.stringify(["a", "b/c", "prod"]));
    expect(edgeIds).toContain(JSON.stringify([["a/b", "c", "prod"], ["a/b", "d", "prod"]]));
    expect(edgeIds).toContain(JSON.stringify([["a", "b/c", "prod"], ["a", "b/d", "prod"]]));
  });
});
