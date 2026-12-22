import { execFile } from "node:child_process";
import path from "node:path";
import { promisify } from "node:util";
import { expect, test, type APIResponse, type BrowserContext, type Page } from "@playwright/test";

/**
 * Demo Lab E2E (AC-20–23). Requires:
 *   docker compose --profile demo up -d --build
 * and HEIMDALL_E2E_DEMO=1.
 *
 * Sign-in is the console Authorization Code + PKCE redirect (Keycloak login
 * form). API calls use the resulting browser session via the Next.js proxy.
 * Scheduler outcomes are polled with a deadline — not mocked responses.
 */

const execFileAsync = promisify(execFile);

const demoEnabled = process.env.HEIMDALL_E2E_DEMO === "1";
const control = process.env.DEMO_FIXTURE_CONTROL ?? "http://127.0.0.1:19090";
const webhookControl = process.env.DEMO_WEBHOOK_CONTROL ?? "http://127.0.0.1:19091";
const apiLive = process.env.HEIMDALL_API_LIVE ?? "http://127.0.0.1:8080/health/live";

const OWNER_A = "owner-a";
const OWNER_B = "owner-b";

type CheckItem = {
  id: string;
  monitorId: string;
  outcome: string;
  statusCode: number | null;
  durationMs: number;
  failureReason: string | null;
};

type Summary = {
  status: string;
  statusResolution: string;
  latestCheck: CheckItem | null;
  latencyMs: { min: number; avg: number; p50: number; p95: number; p99: number; max: number } | null;
  samples: { eligible: number; healthy: number; unhealthy: number };
};

type IncidentItem = { id: string; monitorId: string; state: string };

type Delivery = {
  id: number;
  responseStatus: number;
  bodyPreview?: string;
};

type WebhookEvent = {
  eventId: string;
  monitorId: string;
  incidentId: string;
  type: string;
};

let aliceContext: BrowserContext | undefined;
let alicePage: Page | undefined;
let paymentId = "";
let persistedCheckId = "";

async function setMode(service: string, mode: string, extra: Record<string, unknown> = {}) {
  const res = await fetch(`${control}/v1/services/${service}`, {
    method: "PUT",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ mode, ...extra }),
  });
  expect(res.ok).toBeTruthy();
}

async function waitFor(
  label: string,
  fn: () => Promise<boolean>,
  { timeoutMs = 180_000, intervalMs = 5_000 } = {},
) {
  const deadline = Date.now() + timeoutMs;
  let lastErr: unknown;
  while (Date.now() < deadline) {
    try {
      if (await fn()) return;
    } catch (err) {
      lastErr = err;
    }
    await new Promise((r) => setTimeout(r, intervalMs));
  }
  throw new Error(`timed out waiting for ${label}${lastErr ? `: ${String(lastErr)}` : ""}`);
}

async function readJson<T>(res: APIResponse): Promise<T> {
  const text = await res.text();
  expect(res.ok(), `${res.status()} ${text}`).toBeTruthy();
  return JSON.parse(text) as T;
}

function ownerHeaders(ownerId: string): Record<string, string> {
  return { Accept: "application/json", "X-Heimdall-Expected-Owner": ownerId };
}

async function loginViaPkce(page: Page, username: string, password: string, ownerId: string) {
  // Always use the published host — never follow a poisoned 0.0.0.0 origin.
  await page.goto("http://localhost:3000/", { waitUntil: "domcontentloaded" });
  await expect(page.getByRole("link", { name: "Continue with Keycloak" })).toBeVisible({ timeout: 60_000 });

  let reachedAuth = false;
  for (let attempt = 1; attempt <= 3 && !reachedAuth; attempt++) {
    await page.goto("http://localhost:3000/", { waitUntil: "domcontentloaded" });
    await page.getByRole("link", { name: "Continue with Keycloak" }).click();
    try {
      await page.waitForURL(/\/protocol\/openid-connect\/auth/, { timeout: 45_000 });
      reachedAuth = true;
    } catch {
      const here = page.url();
      if (here.includes("error=config") || here.includes("0.0.0.0")) {
        // Discovery/Keycloak may still be warming; retry from a clean localhost origin.
        continue;
      }
      throw new Error(`Keycloak auth URL not reached (attempt ${attempt}): ${here}`);
    }
  }
  expect(reachedAuth, "Keycloak authorization endpoint never opened").toBe(true);

  const auth = new URL(page.url());
  expect(auth.searchParams.get("response_type")).toBe("code");
  expect(auth.searchParams.get("code_challenge_method")).toBe("S256");
  expect(auth.searchParams.get("code_challenge") ?? "").toMatch(/^[A-Za-z0-9_-]{43}$/);
  expect(auth.searchParams.get("client_id")).toBe("heimdall-console");

  await page.locator("#username").fill(username);
  await page.locator("#password").fill(password);
  await page.locator("#kc-login").click();
  await page.waitForURL(
    (url) => {
      if (url.origin === "http://localhost:3000" && url.pathname === "/login") {
        throw new Error(`Keycloak redirect failed: ${url.pathname}${url.search}`);
      }
      return url.origin === "http://localhost:3000" && !url.pathname.startsWith("/api/auth");
    },
    { timeout: 60_000 },
  );
  await expect(page.getByRole("link", { name: "Monitors" })).toBeVisible();

  const session = await readJson<{ authenticated: boolean; ownerId: string | null }>(
    await page.request.get("http://localhost:3000/api/auth/session"),
  );
  expect(session.authenticated).toBe(true);
  expect(session.ownerId).toBe(ownerId);
}

function alice(): Page {
  if (!alicePage) throw new Error("alice browser session was not created");
  return alicePage;
}

async function listMonitors(page: Page, ownerId: string) {
  return readJson<{ items: { id: string; name: string }[] }>(
    await page.request.get("/api/v1/monitors?limit=50", { headers: ownerHeaders(ownerId) }),
  );
}

async function findMonitor(page: Page, ownerId: string, name: string): Promise<string> {
  let id = "";
  await waitFor(`monitor ${name}`, async () => {
    const pageBody = await listMonitors(page, ownerId);
    id = pageBody.items.find((m) => m.name === name)?.id ?? "";
    return id !== "";
  });
  return id;
}

async function listChecks(page: Page, ownerId: string, monitorId: string) {
  return readJson<{ items: CheckItem[] }>(
    await page.request.get(`/api/v1/monitors/${monitorId}/checks?limit=20`, { headers: ownerHeaders(ownerId) }),
  );
}

async function summary(page: Page, ownerId: string, monitorId: string) {
  return readJson<Summary>(
    await page.request.get(`/api/v1/monitors/${monitorId}/summary?window=1h`, {
      headers: ownerHeaders(ownerId),
    }),
  );
}

async function listDeliveries(): Promise<Delivery[]> {
  const res = await fetch(`${webhookControl}/v1/deliveries`);
  expect(res.ok).toBeTruthy();
  const body = (await res.json()) as unknown;
  return Array.isArray(body) ? (body as Delivery[]) : [];
}

function eventFromPreview(preview: string): WebhookEvent | undefined {
  // The receiver keeps a short body preview. eventId, monitorId, incidentId, and
  // type are the leading JSON fields and fit; occurredAt may be cut off.
  let parsed: Partial<WebhookEvent> | undefined;
  try {
    parsed = JSON.parse(preview) as Partial<WebhookEvent>;
  } catch {
    parsed = {
      eventId: preview.match(/"eventId":"([^"]+)"/)?.[1],
      monitorId: preview.match(/"monitorId":"([^"]+)"/)?.[1],
      incidentId: preview.match(/"incidentId":"([^"]+)"/)?.[1],
      type: preview.match(/"type":"(opened|resolved)"/)?.[1],
    };
  }
  if (!parsed?.eventId || !parsed.monitorId || !parsed.incidentId) return undefined;
  if (parsed.type !== "opened" && parsed.type !== "resolved") return undefined;
  return {
    eventId: parsed.eventId,
    monitorId: parsed.monitorId,
    incidentId: parsed.incidentId,
    type: parsed.type,
  };
}

function eventsIn(deliveries: Delivery[]): Array<{ delivery: Delivery; event: WebhookEvent }> {
  const out: Array<{ delivery: Delivery; event: WebhookEvent }> = [];
  for (const delivery of deliveries) {
    if (!delivery.bodyPreview) continue;
    const event = eventFromPreview(delivery.bodyPreview);
    if (event) out.push({ delivery, event });
  }
  return out;
}

function assertLatency(latency: NonNullable<Summary["latencyMs"]>) {
  for (const key of ["min", "avg", "p50", "p95", "p99", "max"] as const) {
    expect(Number.isFinite(latency[key]), key).toBe(true);
    expect(latency[key]).toBeGreaterThanOrEqual(0);
  }
  expect(latency.max).toBeGreaterThanOrEqual(latency.min);
  expect(latency.avg).toBeGreaterThanOrEqual(latency.min);
  expect(latency.avg).toBeLessThanOrEqual(latency.max);
}

async function restartApiContainer() {
  await execFileAsync("docker", ["restart", "heimdall-api"], { timeout: 120_000 });
  await waitFor(
    "API live after restart",
    async () => {
      const res = await fetch(apiLive);
      return res.ok;
    },
    { timeoutMs: 90_000, intervalMs: 2_000 },
  );
}

async function restartDynamoDBContainer() {
  await execFileAsync("docker", ["restart", "heimdall-dynamodb-local"], { timeout: 120_000 });
  // DynamoDB Local has no healthcheck; wait until the API is live again after it reconnects.
  await waitFor(
    "API live after DynamoDB restart",
    async () => {
      const res = await fetch(apiLive);
      return res.ok;
    },
    { timeoutMs: 120_000, intervalMs: 3_000 },
  );
}

async function rerunDemoSeed() {
  const agents = process.env.HEIMDALL_E2E_AGENTS === "1";
  const args = agents
    ? [
        "compose",
        "-f",
        "docker-compose.yml",
        "-f",
        "docker-compose.agents.yml",
        "--profile",
        "demo",
        "--profile",
        "agents",
        "run",
        "--rm",
        "--no-deps",
        "demo-seed",
      ]
    : ["compose", "--profile", "demo", "run", "--rm", "demo-seed"];
  await execFileAsync("docker", args, { timeout: 180_000, cwd: path.join(process.cwd(), "../infrastructure/local") });
}

test.describe("demo lab", () => {
  test.skip(!demoEnabled, "Set HEIMDALL_E2E_DEMO=1 with demo compose running");
  test.describe.configure({ mode: "serial" });
  test.setTimeout(600_000);

  test.beforeAll(async ({ browser }) => {
    if (!demoEnabled) return;
    aliceContext = await browser.newContext();
    alicePage = await aliceContext.newPage();
    await loginViaPkce(alicePage, "alice", "alice-demo-pass", OWNER_A);
  });

  test.afterAll(async () => {
    await aliceContext?.close();
  });

  test("PKCE session sees persisted checks with status and latency", async () => {
    await setMode("payment", "healthy");
    paymentId = await findMonitor(alice(), OWNER_A, "Demo: Payment");

    let healthy: CheckItem | undefined;
    await waitFor("healthy payment check", async () => {
      const body = await listChecks(alice(), OWNER_A, paymentId);
      healthy = body.items.find((item) => item.outcome === "healthy" && item.statusCode === 200);
      return Boolean(healthy);
    });
    expect(healthy?.id).toBeTruthy();
    expect(healthy?.monitorId).toBe(paymentId);
    expect(healthy?.failureReason).toBeNull();
    expect(healthy?.durationMs).toBeGreaterThanOrEqual(0);
    persistedCheckId = healthy?.id ?? "";

    const snap = await summary(alice(), OWNER_A, paymentId);
    expect(snap.status).toBe("healthy");
    expect(snap.statusResolution).toBeTruthy();
    expect(snap.latestCheck?.outcome).toBe("healthy");
    expect(snap.latestCheck?.statusCode).toBe(200);
    expect(snap.latestCheck?.durationMs).toBeGreaterThanOrEqual(0);
    expect(snap.samples.eligible).toBeGreaterThan(0);
    expect(snap.samples.healthy).toBeGreaterThan(0);
    expect(snap.latencyMs).not.toBeNull();
    assertLatency(snap.latencyMs!);
  });

  test("API restart keeps the same checks listed", async () => {
    expect(paymentId).not.toBe("");
    expect(persistedCheckId).not.toBe("");
    await alice().screenshot({ path: "test-results/demo-lab-before-api-restart.png", fullPage: true });
    await restartApiContainer();

    await waitFor("checks still listed after API restart", async () => {
      const monitors = await listMonitors(alice(), OWNER_A);
      if (!monitors.items.some((item) => item.id === paymentId && item.name === "Demo: Payment")) return false;
      const checks = await listChecks(alice(), OWNER_A, paymentId);
      return checks.items.some((item) => item.id === persistedCheckId && item.monitorId === paymentId);
    });
    await alice().screenshot({ path: "test-results/demo-lab-after-api-restart.png", fullPage: true });
  });

  test("DynamoDB restart keeps durable check history", async () => {
    expect(paymentId).not.toBe("");
    expect(persistedCheckId).not.toBe("");
    await restartDynamoDBContainer();
    await restartApiContainer();

    await waitFor("checks still listed after DynamoDB restart", async () => {
      const checks = await listChecks(alice(), OWNER_A, paymentId);
      return checks.items.some((item) => item.id === persistedCheckId && item.monitorId === paymentId);
    });
    await alice().screenshot({ path: "test-results/demo-lab-after-dynamodb-restart.png", fullPage: true });
  });

  test("re-running seed does not duplicate monitors", async () => {
    expect(paymentId).not.toBe("");
    const before = await listMonitors(alice(), OWNER_A);
    const paymentBefore = before.items.filter((item) => item.name === "Demo: Payment");
    expect(paymentBefore.length).toBe(1);

    await rerunDemoSeed();

    const after = await listMonitors(alice(), OWNER_A);
    const paymentAfter = after.items.filter((item) => item.name === "Demo: Payment");
    expect(paymentAfter.length).toBe(1);
    expect(paymentAfter[0]?.id).toBe(paymentId);
    await alice().screenshot({ path: "test-results/demo-lab-after-seed-rerun.png", fullPage: true });
  });

  test("unavailable then recovery records check status and webhook event ids", async () => {
    const reset = await fetch(`${webhookControl}/v1/reset`, { method: "POST" });
    expect(reset.ok).toBeTruthy();
    await setMode("payment", "healthy");
    if (!paymentId) paymentId = await findMonitor(alice(), OWNER_A, "Demo: Payment");

    await waitFor("no open payment incident", async () => {
      const res = await alice().request.get("/api/v1/incidents?status=open&limit=20", {
        headers: ownerHeaders(OWNER_A),
      });
      if (!res.ok()) return false;
      const body = (await res.json()) as { items: IncidentItem[] };
      return !body.items.some((item) => item.monitorId === paymentId && item.state === "open");
    });

    const beforeIds = new Set((await listDeliveries()).map((delivery) => delivery.id));
    await setMode("payment", "unavailable");

    let incidentId = "";
    await waitFor("open incident and failed check", async () => {
      const incidents = await readJson<{ items: IncidentItem[] }>(
        await alice().request.get("/api/v1/incidents?status=open&limit=20", { headers: ownerHeaders(OWNER_A) }),
      );
      const open = incidents.items.find((item) => item.monitorId === paymentId && item.state === "open");
      if (!open) return false;
      const checks = await listChecks(alice(), OWNER_A, paymentId);
      const failed = checks.items.find(
        (item) => item.outcome === "unhealthy" && item.failureReason === "http_5xx" && item.statusCode === 503,
      );
      if (!failed || failed.durationMs < 0) return false;
      const snap = await summary(alice(), OWNER_A, paymentId);
      if (snap.status !== "unhealthy" || snap.latestCheck?.failureReason !== "http_5xx") return false;
      incidentId = open.id;
      return true;
    });

    let opened: WebhookEvent | undefined;
    let openedDeliveryId = 0;
    await waitFor("opened webhook event id", async () => {
      const fresh = (await listDeliveries()).filter((delivery) => !beforeIds.has(delivery.id) && delivery.responseStatus === 200);
      const match = eventsIn(fresh).find(
        ({ event }) =>
          event.type === "opened" &&
          event.monitorId === paymentId &&
          event.incidentId === incidentId &&
          event.eventId === `${incidentId}#opened`,
      );
      if (!match || match.delivery.id <= 0) return false;
      const detail = await alice().request.get(`/api/v1/incidents/${encodeURIComponent(incidentId)}`, {
        headers: ownerHeaders(OWNER_A),
      });
      if (!detail.ok()) return false;
      const body = (await detail.json()) as { deliveries: { type: string; state: string }[] };
      if (!body.deliveries.some((row) => row.type === "opened" && row.state === "delivered")) return false;
      opened = match.event;
      openedDeliveryId = match.delivery.id;
      return true;
    });
    expect(opened?.eventId).toBe(`${incidentId}#opened`);
    expect(openedDeliveryId).toBeGreaterThan(0);

    await setMode("payment", "healthy");

    await waitFor("resolved incident and healthy check", async () => {
      const incidents = await readJson<{ items: IncidentItem[] }>(
        await alice().request.get("/api/v1/incidents?status=open&limit=20", { headers: ownerHeaders(OWNER_A) }),
      );
      if (incidents.items.some((item) => item.id === incidentId)) return false;
      const checks = await listChecks(alice(), OWNER_A, paymentId);
      const recovered = checks.items.find((item) => item.outcome === "healthy" && item.statusCode === 200);
      if (!recovered) return false;
      const snap = await summary(alice(), OWNER_A, paymentId);
      return snap.status === "healthy" && snap.latestCheck?.statusCode === 200;
    });

    let resolved: WebhookEvent | undefined;
    let resolvedDeliveryId = 0;
    await waitFor("resolved webhook event id", async () => {
      const fresh = (await listDeliveries()).filter((delivery) => !beforeIds.has(delivery.id) && delivery.responseStatus === 200);
      const match = eventsIn(fresh).find(
        ({ event }) =>
          event.type === "resolved" &&
          event.incidentId === incidentId &&
          event.eventId === `${incidentId}#resolved`,
      );
      if (!match || match.delivery.id <= 0 || match.delivery.id === openedDeliveryId) return false;
      const detail = await alice().request.get(`/api/v1/incidents/${encodeURIComponent(incidentId)}`, {
        headers: ownerHeaders(OWNER_A),
      });
      if (!detail.ok()) return false;
      const body = (await detail.json()) as { state: string; deliveries: { type: string; state: string }[] };
      if (body.state !== "resolved") return false;
      if (!body.deliveries.some((row) => row.type === "resolved" && row.state === "delivered")) return false;
      resolved = match.event;
      resolvedDeliveryId = match.delivery.id;
      return true;
    });
    expect(resolved?.eventId).toBe(`${incidentId}#resolved`);
    expect(resolved?.eventId).not.toBe(opened?.eventId);
    expect(resolvedDeliveryId).toBeGreaterThan(openedDeliveryId);
  });

  test("slow checks raise latency and timeout checks record timeout", async () => {
    const reportingId = await findMonitor(alice(), OWNER_A, "Demo: Reporting");
    try {
      await setMode("reporting", "slow", { slowMs: 2500 });
      await waitFor("slow healthy check latency", async () => {
        const checks = await listChecks(alice(), OWNER_A, reportingId);
        const slow = checks.items.find(
          (item) => item.outcome === "healthy" && item.statusCode === 200 && item.durationMs >= 2000,
        );
        if (!slow) return false;
        const snap = await summary(alice(), OWNER_A, reportingId);
        return (
          snap.status === "healthy" &&
          snap.latestCheck?.durationMs != null &&
          snap.latestCheck.durationMs >= 2000 &&
          snap.latestCheck.statusCode === 200 &&
          (snap.latencyMs?.max ?? 0) >= 2000
        );
      });
      const slowSnap = await summary(alice(), OWNER_A, reportingId);
      expect(slowSnap.latencyMs).not.toBeNull();
      assertLatency(slowSnap.latencyMs!);
      expect(slowSnap.latencyMs!.max).toBeGreaterThanOrEqual(2000);

      await setMode("reporting", "timeout");
      await waitFor("timeout check", async () => {
        const snap = await summary(alice(), OWNER_A, reportingId);
        const latest = snap.latestCheck;
        return (
          snap.status === "unhealthy" &&
          latest?.outcome === "unhealthy" &&
          latest.failureReason === "timeout" &&
          latest.statusCode === null &&
          latest.durationMs >= 4000
        );
      });
    } finally {
      await setMode("reporting", "healthy");
    }
  });

  test("viewer cannot create monitors; other owner is isolated", async ({ browser }) => {
    const carolContext = await browser.newContext();
    const bobContext = await browser.newContext();
    try {
      const carol = await carolContext.newPage();
      await loginViaPkce(carol, "carol", "carol-demo-pass", OWNER_A);
      const create = await carol.request.post("/api/v1/monitors", {
        headers: { ...ownerHeaders(OWNER_A), "content-type": "application/json" },
        data: {
          name: "should-fail",
          url: "http://demo-fixtures/payment/health",
          intervalSeconds: 60,
          timeoutSeconds: 5,
        },
      });
      expect(create.status()).toBe(403);

      const bob = await bobContext.newPage();
      await loginViaPkce(bob, "bob", "bob-demo-pass", OWNER_B);
      const own = await listMonitors(bob, OWNER_B);
      expect(own.items.some((item) => item.name === "Demo: Owner-B Only")).toBe(true);
      expect(own.items.some((item) => item.name === "Demo: Payment")).toBe(false);

      const mismatch = await bob.request.get("/api/v1/monitors?limit=10", { headers: ownerHeaders(OWNER_A) });
      expect(mismatch.status()).toBe(409);
    } finally {
      await carolContext.close();
      await bobContext.close();
    }
  });
});
