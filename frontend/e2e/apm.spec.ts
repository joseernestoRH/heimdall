import { randomBytes } from "node:crypto";
import { expect, test, type APIRequestContext } from "@playwright/test";
import { API, expectNoHorizontalOverflow, PRIMARY_OWNER, SECONDARY_OWNER, settle } from "./support";

// Synthetic telemetry sent to the local fixture stack over authenticated
// OTLP/JSON. Stores are in memory, so nothing survives the run.
const OTLP = "http://127.0.0.1:18081";
const run = randomBytes(3).toString("hex");
const SERVICE = `e2e-checkout-${run}`;
const UNTRACED = `e2e-untraced-${run}`;

const text = (key: string, value: string) => ({ key, value: { stringValue: value } });
const nanos = (ms: number) => `${BigInt(ms) * 1_000_000n}`;

function metrics(service: string, at: number) {
  const point = (status: number, bucketCounts: string[], count: number) => ({
    startTimeUnixNano: nanos(at - 30_000),
    timeUnixNano: nanos(at),
    count: String(count),
    sum: 1,
    explicitBounds: [0.1, 0.5, 1],
    bucketCounts,
    attributes: [
      text("http.request.method", "GET"),
      text("http.route", "/pay"),
      { key: "http.response.status_code", value: { intValue: String(status) } },
    ],
  });
  return {
    resourceMetrics: [
      {
        resource: { attributes: [text("service.name", service), text("deployment.environment.name", "e2e")] },
        scopeMetrics: [
          {
            metrics: [
              {
                name: "http.server.request.duration",
                unit: "s",
                histogram: { aggregationTemporality: 1, dataPoints: [point(200, ["0", "0", "90", "0"], 90), point(500, ["0", "0", "10", "0"], 10)] },
              },
            ],
          },
        ],
      },
    ],
  };
}

function runtime(service: string, at: number) {
  return {
    resourceMetrics: [
      {
        resource: { attributes: [text("service.name", service), text("deployment.environment.name", "e2e")] },
        scopeMetrics: [
          {
            metrics: [
              {
                name: "jvm.memory.used",
                unit: "By",
                gauge: { dataPoints: [{ timeUnixNano: nanos(at), asInt: "2097152", attributes: [text("jvm.memory.type", "heap")] }] },
              },
            ],
          },
        ],
      },
    ],
  };
}

function trace(service: string, at: number) {
  const traceId = randomBytes(16).toString("hex");
  const span = (spanId: string, parentSpanId: string, name: string, kind: string, length: number, attributes: object[]) => ({
    traceId,
    spanId,
    parentSpanId,
    name,
    kind,
    startTimeUnixNano: nanos(at - 1_000),
    endTimeUnixNano: nanos(at - 1_000 + length),
    status: { code: "STATUS_CODE_ERROR" },
    attributes,
    events:
      kind === "SPAN_KIND_SERVER"
        ? [
            {
              name: "exception",
              attributes: [
                text("exception.type", "java.lang.IllegalStateException"),
                text("exception.message", "no row 'e2e-literal'"),
                text("exception.stacktrace", "java.lang.IllegalStateException: e2e-literal\n\tat demo.Pay.run(Pay.java:7)\n"),
              ],
            },
          ]
        : [],
  });
  const root = randomBytes(8).toString("hex");
  return {
    resourceSpans: [
      {
        resource: { attributes: [text("service.name", service), text("deployment.environment.name", "e2e")] },
        scopeSpans: [
          {
            spans: [
              span(root, "", "GET /pay", "SPAN_KIND_SERVER", 900, [text("http.request.method", "GET"), text("http.route", "/pay")]),
              span(randomBytes(8).toString("hex"), root, "SELECT 'e2e-literal'", "SPAN_KIND_CLIENT", 850, [
                text("db.system.name", "postgresql"),
                text("db.query.text", "SELECT 'e2e-literal'"),
              ]),
            ],
          },
        ],
      },
    ],
  };
}

async function seed(request: APIRequestContext) {
  const created = await request.post(`${API}/telemetry/credentials`, {
    headers: { "X-Heimdall-Owner-Id": PRIMARY_OWNER },
    data: { name: `apm-e2e-${run}` },
  });
  expect(created.status()).toBe(201);
  const { token } = (await created.json()) as { token: string };
  const headers = { Authorization: `Bearer ${token}` };
  const at = Date.now() - 60_000;
  for (const [path, data] of [
    ["metrics", metrics(SERVICE, at)],
    ["metrics", metrics(UNTRACED, at)],
    ["metrics", metrics("", at)],
    ["metrics", runtime(SERVICE, at)],
    ["traces", trace(SERVICE, at)],
  ] as const) {
    const res = await request.post(`${OTLP}/v1/${path}`, { headers, data });
    expect(res.status()).toBe(200);
  }
}

test.describe("apm", () => {
  test.beforeAll(async ({ request }) => {
    await seed(request);
  });

  test("goes from the inventory to a correlated trace in three selections", async ({ page, request }) => {
    await page.goto("/?window=24h");
    await settle(page);
    await page.getByRole("link", { name: "APM", exact: true }).click();
    await expect(page).toHaveURL(/\/apm\?window=1h/);
    const row = page.getByRole("row", { name: new RegExp(SERVICE) });
    await expect(row).toContainText("10.00%");
    await expect(page.getByText("2 unidentified records")).toBeVisible();

    await row.getByRole("link", { name: SERVICE }).click();
    await expect(page.getByRole("heading", { name: SERVICE, level: 1 })).toBeVisible();
    await page.getByRole("link", { name: "Service map" }).click();
    await expect(page.getByRole("heading", { name: "Service map", level: 1 })).toBeVisible();
    await expect(page.getByRole("list", { name: "Service map nodes" })).toContainText(SERVICE);
    await expect(page.getByRole("link", { name: "Open incidents" })).toBeVisible();
    await page.getByRole("link", { name: SERVICE }).click();
    await expect(page.getByRole("heading", { name: SERVICE, level: 1 })).toBeVisible();
    await page.getByRole("button", { name: "GET /pay", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Requests to GET /pay" })).toBeVisible();
    await page.getByRole("list", { name: "Sample traces" }).getByRole("button").first().click();

    const spans = page.getByRole("table", { name: /Spans of trace/ });
    await expect(spans.getByRole("row", { name: /postgresql/ })).toContainText("850 ms");
    await page.goto("/apm?window=1h");
    await page.getByRole("button", { name: "Search traces" }).click();
    const results = page.getByRole("list", { name: "Trace search results" });
    await expect(results).toBeVisible();
    await results.getByRole("button").first().click();
    await expect(page.getByRole("table", { name: /Spans of trace/ }).getByRole("row", { name: /^GET \/pay/ })).toContainText("Error");
    await expect(page.locator("main")).not.toContainText("e2e-literal");

    const foreign = await request.get(
      `${API}/apm/red?service=${SERVICE}&environment=e2e&from=${new Date(Date.now() - 3600_000).toISOString()}&to=${new Date().toISOString()}`,
      { headers: { "X-Heimdall-Owner-Id": SECONDARY_OWNER } },
    );
    expect(foreign.status()).toBe(404);
  });

  test("shows runtime, exceptions and database views", async ({ page }) => {
    await page.goto(`/apm/service?service=${SERVICE}&environment=e2e&window=1h`);
    await page.getByRole("radio", { name: "Runtime" }).click();
    await expect(page.getByRole("row", { name: /jvm\.memory\.used/ })).toContainText("2.0 MiB");

    await page.getByRole("radio", { name: "Exceptions" }).click();
    const item = page.getByRole("list", { name: "Exceptions" }).getByRole("listitem");
    await expect(item).toContainText("no row ?");
    await item.getByRole("button", { name: "View latest trace" }).click();
    await expect(page.getByRole("table", { name: /Spans of trace/ })).toBeVisible();

    await page.getByRole("radio", { name: "Database" }).click();
    const statement = page.getByRole("row", { name: /SELECT \?/ });
    await expect(statement).toContainText("850 ms");
    await expect(page.locator("main")).not.toContainText("e2e-literal");

    await page.setViewportSize({ width: 390, height: 844 });
    await settle(page);
    await expectNoHorizontalOverflow(page);

    await page.goto(`/apm/service?service=${UNTRACED}&environment=e2e&window=1h&view=runtime`);
    await expect(page.getByText("Runtime unknown")).toBeVisible();
  });

  test("keeps metrics without a trace, rejects 7 days and fits a small screen", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`/apm/service?service=${UNTRACED}&environment=e2e&window=1h`);
    await expect(page.getByText("No sample available")).toBeVisible();
    await expect(page.getByText("10.00%").first()).toBeVisible();
    await settle(page);
    await expectNoHorizontalOverflow(page);

    await page.goto("/apm?window=7d");
    await expect(page.getByText("APM covers at most 24 hours")).toBeVisible();
    await page.getByRole("button", { name: "Show last hour" }).click();
    await expect(page.getByRole("link", { name: SERVICE })).toBeVisible();
    await settle(page);
    await expectNoHorizontalOverflow(page);
  });
});
