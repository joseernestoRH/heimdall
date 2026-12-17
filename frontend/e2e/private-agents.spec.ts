import { expect, test, type Browser, type BrowserContext, type Page } from "@playwright/test";

/**
 * Demo Lab coverage for private agents (T011 / AC-05 UI). Requires:
 *   docker compose --profile demo up -d --build
 * and HEIMDALL_E2E_DEMO=1.
 *
 * Reuses the same Keycloak PKCE login path as demo-lab.spec.ts for
 * admin (alice), viewer (carol) and operator (dave). Enrollment tokens
 * must never appear in screenshots.
 */

const demoEnabled = process.env.HEIMDALL_E2E_DEMO === "1";

const OWNER_A = "owner-a";

type AgentItem = {
  id: string;
  name: string;
  ownerId: string;
  status: string;
  capacity: number;
  pending: number;
  assignedMonitors: number;
};

async function readJson<T>(res: Awaited<ReturnType<Page["request"]["get"]>>): Promise<T> {
  const text = await res.text();
  expect(res.ok(), `${res.status()} ${text}`).toBeTruthy();
  return JSON.parse(text) as T;
}

function ownerHeaders(ownerId: string): Record<string, string> {
  return { Accept: "application/json", "X-Heimdall-Expected-Owner": ownerId };
}

async function loginViaPkce(page: Page, username: string, password: string, ownerId: string) {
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
      if (here.includes("error=config") || here.includes("0.0.0.0")) continue;
      throw new Error(`Keycloak auth URL not reached (attempt ${attempt}): ${here}`);
    }
  }
  expect(reachedAuth, "Keycloak authorization endpoint never opened").toBe(true);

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
  await expect(page.getByRole("link", { name: "Agents" })).toBeVisible();

  const session = await readJson<{ authenticated: boolean; ownerId: string | null }>(
    await page.request.get("http://localhost:3000/api/auth/session"),
  );
  expect(session.authenticated).toBe(true);
  expect(session.ownerId).toBe(ownerId);
}

async function withRole(
  browser: Browser,
  username: string,
  password: string,
  ownerId: string,
  fn: (page: Page) => Promise<void>,
) {
  const context: BrowserContext = await browser.newContext();
  try {
    const page = await context.newPage();
    await loginViaPkce(page, username, password, ownerId);
    await fn(page);
  } finally {
    await context.close();
  }
}

test.describe("private agents UI", () => {
  test.skip(!demoEnabled, "Set HEIMDALL_E2E_DEMO=1 with demo compose running");
  test.describe.configure({ mode: "serial" });
  test.setTimeout(300_000);

  test("admin can open agents nav and list scoped agents", async ({ browser }) => {
    await withRole(browser, "alice", "alice-demo-pass", OWNER_A, async (page) => {
      await page.getByRole("link", { name: "Agents" }).click();
      await expect(page).toHaveURL(/\/agents/);
      await expect(page.getByRole("heading", { name: "Agents" })).toBeVisible();

      const created = await readJson<AgentItem>(
        await page.request.post("/api/v1/agents", {
          headers: { ...ownerHeaders(OWNER_A), "content-type": "application/json" },
          data: { name: `e2e-agent-${Date.now()}` },
        }),
      );
      expect(created.ownerId).toBe(OWNER_A);
      expect(created.id).toBeTruthy();

      await page.reload({ waitUntil: "domcontentloaded" });
      await expect(page.getByRole("heading", { name: "Agents" })).toBeVisible();
      await page.screenshot({
        path: "../docs/screenshots/t011/ac05-agents-list.png",
        fullPage: true,
      });

      const list = await readJson<{ items: AgentItem[]; nextCursor: string }>(
        await page.request.get("/api/v1/agents?limit=50", { headers: ownerHeaders(OWNER_A) }),
      );
      expect(Array.isArray(list.items)).toBe(true);
      expect(typeof list.nextCursor).toBe("string");
      expect(list.items.some((a) => a.id === created.id)).toBe(true);
      for (const agent of list.items) {
        expect(agent.ownerId).toBe(OWNER_A);
      }

      await page.goto(`http://localhost:3000/agents/${encodeURIComponent(created.id)}`);
      await expect(page.getByRole("heading", { name: created.name })).toBeVisible();
      await expect(page.getByText(created.id, { exact: true })).toBeVisible();
      // Detail chrome without enrollment token material.
      await expect(page.getByRole("button", { name: /Create enrollment/ })).toBeVisible();
      await expect(page.locator('[data-testid="enrollment-token"]')).toHaveCount(0);
      await page.screenshot({
        path: "../docs/screenshots/t011/ac05-agent-detail.png",
        fullPage: true,
      });

      const revoked = await page.request.post(`/api/v1/agents/${encodeURIComponent(created.id)}/revoke`, {
        headers: ownerHeaders(OWNER_A),
      });
      expect(revoked.ok()).toBeTruthy();
      const after = await readJson<AgentItem>(
        await page.request.get(`/api/v1/agents/${encodeURIComponent(created.id)}`, {
          headers: ownerHeaders(OWNER_A),
        }),
      );
      expect(after.status).toBe("revoked");
      await page.reload({ waitUntil: "domcontentloaded" });
      await expect(page.getByText(/revoked/i).first()).toBeVisible();
      await page.screenshot({
        path: "../docs/screenshots/t011/ac04-agent-revoked.png",
        fullPage: true,
      });
    });
  });

  test("viewer can read agents but cannot mutate", async ({ browser }) => {
    await withRole(browser, "carol", "carol-demo-pass", OWNER_A, async (page) => {
      await page.getByRole("link", { name: "Agents" }).click();
      await expect(page.getByRole("heading", { name: "Agents" })).toBeVisible();
      await expect(page.getByRole("button", { name: /New agent/ })).toHaveCount(0);
      await page.screenshot({
        path: "../docs/screenshots/t011/ac05-viewer-agents.png",
        fullPage: true,
      });

      const create = await page.request.post("/api/v1/agents", {
        headers: { ...ownerHeaders(OWNER_A), "content-type": "application/json" },
        data: { name: "viewer-should-fail" },
      });
      expect(create.status()).toBe(403);

      await page.getByRole("link", { name: "Monitors" }).click();
      await expect(page.getByRole("button", { name: /New monitor/ })).toHaveCount(0);
    });
  });

  test("operator cannot manage agents or create private monitors", async ({ browser }) => {
    await withRole(browser, "dave", "dave-demo-pass", OWNER_A, async (page) => {
      await page.getByRole("link", { name: "Agents" }).click();
      await expect(page.getByRole("heading", { name: "Agents" })).toBeVisible();
      await expect(page.getByRole("button", { name: /New agent/ })).toHaveCount(0);

      const enrollProbe = await page.request.post("/api/v1/agents", {
        headers: { ...ownerHeaders(OWNER_A), "content-type": "application/json" },
        data: { name: "operator-should-fail" },
      });
      expect(enrollProbe.status()).toBe(403);

      await page.getByRole("link", { name: "Monitors" }).click();
      const newMonitor = page.getByRole("button", { name: /New monitor/ });
      if (await newMonitor.count()) {
        await newMonitor.click();
        const dialog = page.getByRole("dialog", { name: "New monitor" });
        await expect(dialog).toBeVisible();
        await expect(dialog.getByText("Admin only.")).toBeVisible();
        await expect(dialog.locator('input[type="radio"]:checked')).toHaveCount(1);
        await dialog.getByRole("button", { name: "Cancel" }).click();
      }
    });
  });
});
