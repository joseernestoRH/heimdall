import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { apmValue, T0 } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";
import { API, server } from "@/test/server";
import { TraceWaterfall } from "./TraceWaterfall";

describe("TraceWaterfall", () => {
  it("labels a missing parent and does not invent a duration", async () => {
    server.use(
      http.get(`${API}/apm/traces/trace-2`, () =>
        HttpResponse.json({
          traceId: "trace-2",
          spans: [
            {
              spanId: "s9",
              parentSpanId: "missing",
              service: "apm-go",
              namespace: "demo",
              environment: "local",
              name: "GET /ok",
              kind: "server",
              status: "ok",
              startedAt: T0,
              duration: apmValue(null),
              parentStatus: "missing",
              depth: 0,
              clockSkew: true,
            },
          ],
          truncated: true,
          roots: ["s9"],
          incomplete: true,
          reasons: ["missing_parent", "clock_skew", "truncated"],
          coverage: "unknown",
        }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<TraceWaterfall traceId="trace-2" />);
    expect(await screen.findByText(/Incomplete: missing_parent, clock_skew, truncated/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "GET /ok" }));
    expect(screen.getByText("The parent span is not stored. No parent was inferred.")).toBeInTheDocument();
    expect(screen.getByText("This span starts before its parent. Durations stay those of each span.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Logs of this trace" })).toHaveAttribute("href", "/logs?window=1h&traceId=trace-2");
    expect(screen.getByRole("link", { name: "Logs of this span" })).toHaveAttribute("href", "/logs?window=1h&traceId=trace-2&spanId=s9");
  });
});
