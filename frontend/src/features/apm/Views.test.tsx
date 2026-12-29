import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { apmRangeFixture, apmSummaryFixture, apmValue, T0 } from "@/test/fixtures";
import { renderWithProviders } from "@/test/render";
import { API, server } from "@/test/server";
import { formatRuntimeValue } from "./RuntimeView";
import ServiceDetail from "./ServiceDetail";

const SERVICE = { namespace: "shop", name: "checkout", environment: "dev" };
const ROUTE = "/apm/service?service=checkout&namespace=shop&environment=dev&window=1h";
const base = { ...apmRangeFixture, service: SERVICE, truncated: false };

interface Data {
  runtime?: object[];
  exceptions?: object[];
  database?: object[];
}

function serve(data: Data = {}) {
  const calls: string[] = [];
  const reply = (path: string, body: object) =>
    http.get(`${API}/apm/${path}`, () => {
      calls.push(path);
      return HttpResponse.json({ ...base, ...body });
    });
  server.use(
    reply("red", { summary: apmSummaryFixture(), series: [] }),
    reply("endpoints", { items: [] }),
    reply("traces", { items: [] }),
    reply("runtime", { series: data.runtime ?? [] }),
    reply("exceptions", { items: data.exceptions ?? [] }),
    reply("database", { items: data.database ?? [] }),
    http.get(`${API}/apm/traces/trace-1`, () =>
      HttpResponse.json({
        traceId: "trace-1",
        spans: [
          { spanId: "s1", parentSpanId: "", service: "checkout", name: "GET /pay", kind: "server", status: "error", startedAt: T0, duration: apmValue(3) },
        ],
        truncated: false,
      }),
    ),
  );
  return calls;
}

describe("service views", () => {
  it("queries only the open view", async () => {
    const calls = serve();
    const user = userEvent.setup();
    const { router } = renderWithProviders(<ServiceDetail />, { route: ROUTE });
    await screen.findByText("No sample available");
    expect(calls).not.toContain("runtime");

    await user.click(screen.getByRole("radio", { name: "Runtime" }));
    expect(await screen.findByText("Runtime unknown")).toBeInTheDocument();
    expect(router.state.location.search).toContain("view=runtime");
    expect(calls).not.toContain("exceptions");
    expect(screen.queryByText("No sample available")).not.toBeInTheDocument();
  });

  it("lists runtime series with their unit and meaning", async () => {
    serve({
      runtime: [
        {
          name: "jvm.memory.used", unit: "By", type: "sum", temporality: "cumulative", monotonic: false, instance: "i-1",
          labels: { "jvm.memory.type": "heap" }, points: [],
          id: "a", latest: { at: T0, value: 2097152 }, min: 1048576, max: 4194304,
        },
        {
          name: "jvm.gc.count", unit: "{collection}", type: "sum", temporality: "cumulative", monotonic: true, instance: "",
          labels: {}, points: [], id: "b", latest: { at: T0, value: 7 }, min: 7, max: 7,
        },
      ],
    });
    renderWithProviders(<ServiceDetail />, { route: `${ROUTE}&view=runtime` });

    const heap = await screen.findByRole("row", { name: /jvm\.memory\.used/ });
    expect(heap).toHaveTextContent("jvm.memory.type=heap");
    expect(heap).toHaveTextContent("2.0 MiB");
    expect(heap).toHaveTextContent("1.0 MiB");
    expect(heap).toHaveTextContent("4.0 MiB");
    const gc = screen.getByRole("row", { name: /jvm\.gc\.count/ });
    expect(gc).toHaveTextContent("7 collection");
    expect(gc).toHaveTextContent("total since start");
    expect(gc).toHaveTextContent("not set");
  });

  it("shows sanitized exceptions and opens their trace", async () => {
    serve({
      exceptions: [
        { type: "java.lang.IllegalStateException", message: "order ? failed", stackTrace: "java.lang.IllegalStateException\n\tat a.B.c(B.java:1)\n", count: 3, lastSeenAt: T0, traceId: "trace-1", spanId: "s1" },
        { type: "E", message: "", stackTrace: "", count: 1, lastSeenAt: T0, traceId: "trace-2", spanId: "s2" },
      ],
    });
    const user = userEvent.setup();
    renderWithProviders(<ServiceDetail />, { route: `${ROUTE}&view=exceptions` });

    const list = await screen.findByRole("list", { name: "Exceptions" });
    const items = within(list).getAllByRole("listitem");
    expect(items[0]).toHaveTextContent("order ? failed");
    expect(items[0]).toHaveTextContent("3 spans");
    expect(items[0]).toHaveTextContent("at a.B.c(B.java:1)");
    expect(items[1]).toHaveTextContent("Message not stored");

    await user.click(within(items[0]!).getByRole("button", { name: "View latest trace" }));
    expect(await screen.findByRole("table", { name: /Spans of trace trace-1/ })).toHaveTextContent("GET /pay");
  });

  it("shows statements with their durations and links the slowest call", async () => {
    serve({
      database: [
        { system: "postgresql", operation: "SELECT orders", statement: "SELECT * FROM orders WHERE id = ?", count: 4, errors: 1, averageDuration: apmValue(0.8), maxDuration: apmValue(3), traceId: "trace-1", spanId: "s2" },
        { system: "redis", operation: "redis", statement: "", count: 1, errors: 0, averageDuration: apmValue(null), maxDuration: apmValue(null), traceId: "trace-2", spanId: "s3" },
      ],
    });
    const user = userEvent.setup();
    renderWithProviders(<ServiceDetail />, { route: `${ROUTE}&view=database` });

    const slow = await screen.findByRole("row", { name: /SELECT \* FROM orders/ });
    expect(slow).toHaveTextContent("3,000 ms");
    expect(slow).toHaveTextContent("800 ms");
    expect(screen.getByRole("row", { name: /Statement not stored/ })).toHaveTextContent("Unknown");

    await user.click(within(slow).getByRole("button", { name: "View slowest" }));
    expect(await screen.findByRole("table", { name: /Spans of trace trace-1/ })).toBeInTheDocument();
  });

  it("shows the not found state for a missing or foreign service", async () => {
    serve();
    server.use(
      http.get(`${API}/apm/exceptions`, () =>
        HttpResponse.json({ error: { code: "not_found", message: "service not found" } }, { status: 404 }),
      ),
    );
    renderWithProviders(<ServiceDetail />, { route: `${ROUTE}&view=exceptions` });
    expect(await screen.findByRole("alert")).toHaveTextContent("It does not exist or belongs to another owner.");
  });

  it("rejects a view about another service", async () => {
    serve();
    server.use(
      http.get(`${API}/apm/database`, () => HttpResponse.json({ ...base, service: { ...SERVICE, name: "other" }, items: [] })),
    );
    renderWithProviders(<ServiceDetail />, { route: `${ROUTE}&view=database` });
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("Unexpected response"));
  });

  it("scales only bytes", () => {
    expect(formatRuntimeValue(512, "By")).toBe("512 B");
    expect(formatRuntimeValue(1536, "By")).toBe("1.5 KiB");
    expect(formatRuntimeValue(0.25, "1")).toBe("0.25");
    expect(formatRuntimeValue(12, "{goroutine}")).toBe("12 goroutine");
  });
});
