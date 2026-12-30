import { randomBytes } from "node:crypto";
import { expect, test, type APIRequestContext } from "@playwright/test";
import { API, PRIMARY_OWNER, SECONDARY_OWNER, settle } from "./support";

const OTLP = "http://127.0.0.1:18081";
const run = randomBytes(3).toString("hex");
const SERVICE = `e2e-logs-${run}`;
const PEER = `e2e-logs-peer-${run}`;
const TRACE = randomBytes(16).toString("hex");
const SPAN = randomBytes(8).toString("hex");
const XSS = `checkout <script>alert(1)</script> ${run}`;

const text = (key: string, value: string) => ({ key, value: { stringValue: value } });
const nanos = (ms: number) => `${BigInt(ms) * 1_000_000n}`;

async function seed(request: APIRequestContext) {
  const created = await request.post(`${API}/telemetry/credentials`, {
    headers: { "X-Heimdall-Owner-Id": PRIMARY_OWNER },
    data: { name: `logs-e2e-${run}` },
  });
  expect(created.status()).toBe(201);
  const { token } = (await created.json()) as { token: string };
  const headers = { Authorization: `Bearer ${token}` };
  const at = Date.now() - 60_000;
  const traces = await request.post(`${OTLP}/v1/traces`, {
    headers,
    data: {
      resourceSpans: [
        {
          resource: { attributes: [text("service.name", SERVICE), text("deployment.environment.name", "e2e")] },
          scopeSpans: [
            {
              spans: [
                {
                  traceId: TRACE,
                  spanId: SPAN,
                  name: "GET /pay",
                  kind: "SPAN_KIND_SERVER",
                  startTimeUnixNano: nanos(at - 1000),
                  endTimeUnixNano: nanos(at),
                },
              ],
            },
          ],
        },
      ],
    },
  });
  expect(traces.status()).toBe(200);
  const logs = await request.post(`${OTLP}/v1/logs`, {
    headers,
    data: {
      resourceLogs: [
        {
          resource: { attributes: [text("service.name", SERVICE), text("deployment.environment.name", "e2e")] },
          scopeLogs: [
            {
              logRecords: [
                {
                  traceId: TRACE,
                  spanId: SPAN,
                  timeUnixNano: nanos(at),
                  severityText: "ERROR",
                  severityNumber: 17,
                  body: { stringValue: XSS },
                },
                {
                  timeUnixNano: nanos(at + 1000),
                  severityText: "INFO",
                  severityNumber: 9,
                  body: { stringValue: `plain ${run}` },
                },
              ],
            },
          ],
        },
        {
          resource: { attributes: [text("service.name", SERVICE), text("deployment.environment.name", "staging")] },
          scopeLogs: [
            {
              logRecords: [
                {
                  timeUnixNano: nanos(at + 2000),
                  severityText: "INFO",
                  severityNumber: 9,
                  body: { stringValue: `staging ${run}` },
                },
              ],
            },
          ],
        },
        {
          resource: { attributes: [text("service.name", PEER), text("deployment.environment.name", "e2e")] },
          scopeLogs: [
            {
              logRecords: [
                {
                  traceId: TRACE,
                  spanId: SPAN,
                  timeUnixNano: nanos(at + 3000),
                  severityText: "INFO",
                  severityNumber: 9,
                  body: { stringValue: `peer ${run}` },
                },
              ],
            },
          ],
        },
      ],
    },
  });
  expect(logs.status()).toBe(200);
}

test.describe("logs", () => {
  test.beforeAll(async ({ request }) => {
    await seed(request);
  });

  test("searches logs, shows HTML as text and opens the correlated trace", async ({ page }) => {
    await page.goto("/logs?window=1h");
    await settle(page);
    await page.getByLabel("Service").fill(SERVICE);
    await page.getByLabel("Text").fill(run);
    await page.getByRole("button", { name: "Search logs" }).click();
    const results = page.getByRole("list", { name: "Log search results" });
    await expect(results).toContainText(XSS);
    await expect(page.locator("main script")).toHaveCount(0);
    const uncorrelated = results.locator("li").filter({ hasText: `plain ${run}` });
    await expect(uncorrelated.getByText("No stored trace id")).toBeVisible();
    await results.getByRole("button", { name: new RegExp(`Open trace ${TRACE}`) }).click();
    await expect(page.getByRole("table", { name: /Spans of trace/ })).toContainText("GET /pay");
    await page.getByRole("link", { name: "Logs of this trace" }).click();
    await expect(page).toHaveURL(new RegExp(`/logs\\?.*traceId=${TRACE}`));
    const correlated = page.getByRole("list", { name: "Log search results" });
    await expect(correlated).toContainText(XSS);
    await expect(correlated).toContainText(`peer ${run}`);
    await expect(correlated).not.toContainText(`plain ${run}`);
    await expect(correlated).not.toContainText(`staging ${run}`);
  });

  test("filters logs by environment", async ({ page }) => {
    await page.goto("/logs?window=1h");
    await settle(page);
    await page.getByLabel("Service").fill(SERVICE);
    await page.getByLabel("Environment").fill("e2e");
    await page.getByRole("button", { name: "Search logs" }).click();
    const results = page.getByRole("list", { name: "Log search results" });
    await expect(results).toContainText(XSS);
    await expect(results).not.toContainText(`staging ${run}`);
    await page.getByLabel("Environment").fill("staging");
    await page.getByRole("button", { name: "Search logs" }).click();
    await expect(results).toContainText(`staging ${run}`);
    await expect(results).not.toContainText(XSS);
  });

  test("pages logs with the returned cursor", async ({ page, request }) => {
    const pageService = `e2e-logs-page-${run}`;
    const created = await request.post(`${API}/telemetry/credentials`, {
      headers: { "X-Heimdall-Owner-Id": PRIMARY_OWNER },
      data: { name: `logs-e2e-page-${run}` },
    });
    expect(created.status()).toBe(201);
    const { token } = (await created.json()) as { token: string };
    const at = Date.now() - 60_000;
    const records = Array.from({ length: 51 }, (_, index) => ({
      timeUnixNano: nanos(at + index),
      severityText: "INFO",
      severityNumber: 9,
      body: { stringValue: `page ${String(index).padStart(2, "0")} ${run}` },
    }));
    const logs = await request.post(`${OTLP}/v1/logs`, {
      headers: { Authorization: `Bearer ${token}` },
      data: {
        resourceLogs: [
          {
            resource: { attributes: [text("service.name", pageService), text("deployment.environment.name", "e2e")] },
            scopeLogs: [{ logRecords: records }],
          },
        ],
      },
    });
    expect(logs.status()).toBe(200);

    await page.goto("/logs?window=1h");
    await settle(page);
    await page.getByLabel("Service").fill(pageService);
    await page.getByRole("button", { name: "Search logs" }).click();
    const results = page.getByRole("list", { name: "Log search results" });
    await expect(results.getByRole("listitem")).toHaveCount(50);
    await expect(results).toContainText(`page 50 ${run}`);
    await expect(results).not.toContainText(`page 00 ${run}`);
    await page.getByRole("button", { name: "Next", exact: true }).click();
    await expect(results.getByRole("listitem")).toHaveCount(1);
    await expect(results).toContainText(`page 00 ${run}`);
    await expect(results).not.toContainText(`page 50 ${run}`);
    await page.getByRole("button", { name: "Previous", exact: true }).click();
    await expect(results.getByRole("listitem")).toHaveCount(50);
    await expect(results).toContainText(`page 50 ${run}`);
    await expect(results).not.toContainText(`page 00 ${run}`);
  });

  test("owner switch after paging starts on the new owner's first page", async ({ page, request, context }) => {
    const pageService = `e2e-logs-owner-${run}`;
    const created = await request.post(`${API}/telemetry/credentials`, {
      headers: { "X-Heimdall-Owner-Id": PRIMARY_OWNER },
      data: { name: `logs-e2e-owner-${run}` },
    });
    expect(created.status()).toBe(201);
    const { token } = (await created.json()) as { token: string };
    const at = Date.now() - 60_000;
    const records = Array.from({ length: 51 }, (_, index) => ({
      timeUnixNano: nanos(at + index),
      severityText: "INFO",
      severityNumber: 9,
      body: { stringValue: `owner page ${String(index).padStart(2, "0")} ${run}` },
    }));
    const logs = await request.post(`${OTLP}/v1/logs`, {
      headers: { Authorization: `Bearer ${token}` },
      data: {
        resourceLogs: [
          {
            resource: { attributes: [text("service.name", pageService), text("deployment.environment.name", "e2e")] },
            scopeLogs: [{ logRecords: records }],
          },
        ],
      },
    });
    expect(logs.status()).toBe(200);

    await page.goto("/logs?window=1h");
    await settle(page);
    await page.getByLabel("Service").fill(pageService);
    await page.getByRole("button", { name: "Search logs" }).click();
    const results = page.getByRole("list", { name: "Log search results" });
    await expect(results.getByRole("listitem")).toHaveCount(50);
    await page.getByRole("button", { name: "Next", exact: true }).click();
    await expect(results.getByRole("listitem")).toHaveCount(1);

    const settings = await context.newPage();
    await settings.goto("/settings");
    const ownerInput = settings.getByLabel("Owner ID");
    await ownerInput.click();
    await ownerInput.fill("");
    await ownerInput.pressSequentially(SECONDARY_OWNER, { delay: 15 });
    await settings.getByRole("button", { name: "Switch identity" }).click();
    await expect(settings.getByRole("link", { name: /Development identity dev-owner-b/ })).toBeVisible({ timeout: 30_000 });
    await expect(page.getByRole("link", { name: /Development identity dev-owner-b/ })).toBeVisible({ timeout: 30_000 });
    await expect(page.getByText("invalid log query")).toHaveCount(0);
    await expect(page.getByText(`No stored log matches this search for owner ${SECONDARY_OWNER}`)).toBeVisible();
    await expect(page.getByRole("list", { name: "Log search results" })).toHaveCount(0);

    await ownerInput.click();
    await ownerInput.fill("");
    await ownerInput.pressSequentially(PRIMARY_OWNER, { delay: 15 });
    await settings.getByRole("button", { name: "Switch identity" }).click();
    await expect(settings.getByRole("link", { name: /Development identity dev-owner\./ })).toBeVisible({ timeout: 30_000 });
    await settings.close();
  });

  test("reports that logs cover at most 24 hours", async ({ page }) => {
    await page.goto("/logs?window=7d");
    await expect(page.getByText("Logs cover at most 24 hours")).toBeVisible();
    await page.getByRole("button", { name: "Show last hour" }).click();
    await expect(page.getByRole("button", { name: "Search logs" })).toBeVisible();
  });
});
