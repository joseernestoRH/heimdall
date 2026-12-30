import { screen } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { apmRangeFixture } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";
import { API, server } from "@/test/server";
import ServiceMap from "./ServiceMap";

vi.mock("@xyflow/react", () => ({
  ReactFlow: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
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
    expect(await screen.findByRole("link", { name: "demo/apm-java" })).toHaveAttribute(
      "href",
      "/apm/service?service=apm-java&namespace=demo&environment=local&window=1h",
    );
    expect(screen.getByRole("list", { name: "Service map edges" })).toHaveTextContent("demo/apm-java → demo/apm-go · 1 observation");
    expect(screen.getByRole("link", { name: "Open incidents" })).toHaveAttribute("href", "/incidents");
    expect(screen.getByText(/navigation only/)).toBeInTheDocument();
  });
});
