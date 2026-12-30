import { expect, test, type Page } from "@playwright/test";

/**
 * Browser journey through the unified local Demo Lab (issue #43).
 * Requires `infrastructure/local/demo/lab.sh start`; run with `npm run e2e:unified`.
 */

const ORIGIN = "http://localhost:3000";
const OWNER_A = "owner-a";
const OWNER_B = "owner-b";

async function get<T>(page: Page, ownerId: string, path: string): Promise<T> {
  const res = await page.request.get(path, { headers: { Accept: "application/json", "X-Heimdall-Expected-Owner": ownerId } });
  const text = await res.text();
  expect(res.ok(), `${path}: ${res.status()} ${text}`).toBeTruthy();
  return JSON.parse(text) as T;
}

async function list<T>(page: Page, ownerId: string, path: string): Promise<T[]> {
  return (await get<{ items: T[] | null }>(page, ownerId, path)).items ?? [];
}

function lastHour(): string {
  const now = Date.now();
  return new URLSearchParams({ from: new Date(now - 3_600_000).toISOString(), to: new Date(now).toISOString() }).toString();
}

async function signIn(page: Page, user: string, ownerId: string) {
  await page.goto(`${ORIGIN}/`, { waitUntil: "domcontentloaded" });
  await page.getByRole("link", { name: "Continue with Keycloak" }).click({ timeout: 60_000 });
  await page.waitForURL(/\/protocol\/openid-connect\/auth/, { timeout: 60_000 });
  expect(new URL(page.url()).searchParams.get("code_challenge_method")).toBe("S256");
  await page.locator("#username").fill(user);
  await page.locator("#password").fill(`${user}-demo-pass`);
  await page.locator("#kc-login").click();
  await page.waitForURL((url) => url.origin === ORIGIN && !url.pathname.startsWith("/api/auth"), { timeout: 60_000 });
  const session = await get<{ authenticated: boolean; ownerId: string | null }>(page, ownerId, "/api/auth/session");
  expect(session).toMatchObject({ authenticated: true, ownerId });
}

async function open(page: Page, section: string, path: string) {
  await page.getByRole("navigation").getByRole("link", { name: section, exact: true }).first().click();
  await expect(page).toHaveURL(new RegExp(`${ORIGIN}${path}(\\?|$)`));
}

function healthy(page: Page, monitor: string) {
  return row(page, monitor).getByText("Healthy", { exact: true });
}

function row(page: Page, text: string) {
  return page.getByRole("row").filter({ hasText: text });
}

test("one sign-in shows data in every module", async ({ page }) => {
  await signIn(page, "alice", OWNER_A);
  const signIns: string[] = [];
  page.on("request", (req) => {
    if (req.isNavigationRequest() && /\/login|openid-connect\/auth/.test(req.url())) signIns.push(req.url());
  });

  await open(page, "Monitors", "/monitors");
  await expect(healthy(page, "Demo: Payment")).toBeVisible();
  await expect(healthy(page, "Lab: Synthetic inventory")).toBeVisible();
  await expect(healthy(page, "Lab: Private service")).toBeVisible();
  await expect(row(page, "Lab: Failing service").getByText("Unhealthy", { exact: true })).toBeVisible();
  await expect(healthy(page, "Lab: Failing service")).toHaveCount(0);
  await expect(row(page, "Demo: Owner-B Only")).toHaveCount(0);
  await row(page, "Lab: Synthetic inventory").getByRole("link", { name: "Lab: Synthetic inventory" }).click();
  await expect(page.getByRole("heading", { name: "Lab: Synthetic inventory", level: 1 })).toBeVisible();
  await expect(page.getByText("200", { exact: true }).first()).toBeVisible();

  await open(page, "Incidents", "/incidents");
  await expect(row(page, "Lab: Failing service")).toContainText("Still open");

  await open(page, "Agents", "/agents");
  await expect(row(page, "lab-agent").filter({ hasText: /online/i })).toHaveCount(1);

  await open(page, "APM", "/apm");
  for (const service of ["apm-go", "apm-java"]) await expect(row(page, service)).toContainText("%");
  await page.getByRole("button", { name: "Search traces" }).click();
  const results = page.getByRole("list", { name: "Trace search results" });
  await expect(results.getByRole("button").filter({ hasText: /[2-9] services/ }).first()).toBeVisible();
  await results.getByRole("button").filter({ hasText: /[2-9] services/ }).first().click();
  const waterfall = page.getByRole("table", { name: /Spans of trace/ });
  await expect(waterfall).toContainText("apm-java");
  await expect(waterfall).toContainText("apm-go");
  await row(page, "apm-java").getByRole("link", { name: "apm-java" }).click();
  await expect(page.getByRole("heading", { name: "apm-java", level: 1 })).toBeVisible();
  await page.getByRole("link", { name: "Service map" }).click();
  await expect(page.getByRole("heading", { name: "Service map", level: 1 })).toBeVisible();
  await expect(page.getByRole("list", { name: "Service map edges" })).toContainText("apm-java");
  await expect(page.getByRole("list", { name: "Service map edges" })).toContainText("apm-go");
  await open(page, "Logs", "/logs");
  await page.getByRole("button", { name: "Search logs" }).click();
  const logs = page.getByRole("list", { name: "Log search results" });
  await expect(logs).toContainText("java pay completed");
  await expect(logs).toContainText("go ok served");
  await logs.getByRole("button", { name: /Open trace / }).first().click();
  await expect(page.getByRole("table", { name: /Spans of trace/ })).toBeVisible();
  await page.goto(`${ORIGIN}/apm?window=1h`);
  await row(page, "apm-go").getByRole("link", { name: "apm-go" }).click();
  await expect(page.getByRole("heading", { name: "apm-go", level: 1 })).toBeVisible();
  await expect(page.getByRole("list", { name: "Sample traces" }).getByRole("button").first()).toBeVisible();

  await open(page, "Infrastructure", "/infrastructure");
  await expect(row(page, "demo-host")).toContainText(/cores/);
  await page.getByRole("link", { name: "web", exact: true }).click();
  await expect(page.getByRole("heading", { name: "web", level: 1 })).toBeVisible();
  await expect(page.getByRole("region", { name: "CPU" })).toContainText(/cores/);

  expect(signIns).toEqual([]);
});

test("another owner sees none of the lab data", async ({ browser, page }) => {
  const aliceContext = await browser.newContext({ baseURL: ORIGIN });
  const alice = await aliceContext.newPage();
  await signIn(alice, "alice", OWNER_A);
  const monitor = (await list<{ id: string; name: string }>(alice, OWNER_A, "/api/v1/monitors?limit=100")).find((m) => m.name === "Demo: Payment");
  const agent = (await list<{ id: string; status: string }>(alice, OWNER_A, "/api/v1/agents?limit=100")).find((a) => a.status === "online");
  const host = (await list<{ id: string; kind: string }>(alice, OWNER_A, `/api/v1/infra/resources?${lastHour()}`)).find((r) => r.kind === "host");
  await aliceContext.close();
  expect(monitor && agent && host).toBeTruthy();

  await signIn(page, "bob", OWNER_B);
  await open(page, "Monitors", "/monitors");
  await expect(row(page, "Demo: Owner-B Only")).toBeVisible();
  await expect(row(page, "Demo: Payment")).toHaveCount(0);
  await expect(row(page, "Lab:")).toHaveCount(0);

  await open(page, "Incidents", "/incidents");
  await expect(page.getByText(/^No (open )?incidents$/)).toBeVisible();
  await open(page, "Agents", "/agents");
  await expect(page.getByText("No agents yet")).toBeVisible();
  await open(page, "APM", "/apm");
  await expect(page.getByText("No services", { exact: true })).toBeVisible();
  await open(page, "Logs", "/logs");
  await page.getByRole("button", { name: "Search logs" }).click();
  await expect(page.getByText("No logs")).toBeVisible();
  await expect(page.getByText("java pay completed")).toHaveCount(0);
  await open(page, "APM", "/apm");
  await page.getByRole("button", { name: "Search traces" }).click();
  await expect(page.getByText("No traces")).toBeVisible();
  await page.goto(`${ORIGIN}/apm/map?window=1h`);
  await expect(page.getByRole("heading", { name: "Service map", level: 1 })).toBeVisible();
  await expect(page.getByText("No services")).toBeVisible();
  await open(page, "Infrastructure", "/infrastructure");
  await expect(page.getByText("No infrastructure resources")).toBeVisible();

  await page.goto(`/monitors/${monitor!.id}`);
  await expect(page.getByText("Monitor not found")).toBeVisible();
  await page.goto(`/agents/${agent!.id}`);
  await expect(page.getByText("Agent not found")).toBeVisible();
  await page.goto(`/infrastructure/${host!.id}`);
  await expect(page.getByText("Resource not found")).toBeVisible();

  const forged = await page.request.get(`/api/v1/apm/services?${lastHour()}`, { headers: { "X-Heimdall-Expected-Owner": OWNER_A } });
  expect(forged.status()).toBe(409);
});
