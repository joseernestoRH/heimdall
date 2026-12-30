import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { apmRangeFixture, apmValue, T0 } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";
import { API, server } from "@/test/server";
import { TraceSearch } from "./TraceSearch";

describe("TraceSearch", () => {
  it("lists a stored trace and opens its waterfall", async () => {
    server.use(
      http.get(`${API}/apm/trace-search`, () =>
        HttpResponse.json({
          from: apmRangeFixture.from,
          to: apmRangeFixture.to,
          coverage: "unknown",
          items: [{ traceId: "trace-1", startedAt: T0, duration: apmValue(0.04), status: "ok", spanCount: 2, serviceCount: 2, incomplete: false }],
        }),
      ),
      http.get(`${API}/apm/traces/trace-1`, () =>
        HttpResponse.json({
          traceId: "trace-1",
          spans: [
            { spanId: "s1", parentSpanId: "", service: "apm-java", namespace: "demo", environment: "local", name: "GET /pay", kind: "server", status: "ok", startedAt: T0, duration: apmValue(0.04), parentStatus: "root", depth: 0, clockSkew: false },
            { spanId: "s2", parentSpanId: "s1", service: "apm-go", namespace: "demo", environment: "local", name: "<script>", kind: "server", status: "ok", startedAt: T0, duration: apmValue(0.01), parentStatus: "resolved", depth: 1, clockSkew: false },
          ],
          truncated: false,
          roots: ["s1"],
          incomplete: false,
          reasons: [],
          coverage: "unknown",
        }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<TraceSearch window="1h" />, { route: "/apm?window=1h" });
    await user.click(screen.getByRole("button", { name: "Search traces" }));
    await user.click(await screen.findByRole("button", { name: /trace-1/ }));
    expect(await screen.findByRole("table", { name: /Spans of trace trace-1/ })).toHaveTextContent("apm-go");
    expect(screen.getByText("<script>")).toBeInTheDocument();
    expect(document.querySelector("script")).toBeNull();
  });
});
