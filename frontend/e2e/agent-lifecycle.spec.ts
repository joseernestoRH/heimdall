import { execFile } from "node:child_process";
import path from "node:path";
import { promisify } from "node:util";
import { expect, test, type Browser, type Page } from "@playwright/test";

/**
 * Measured enrolled-agent lifecycle for T012 carryover.
 * Requires Demo Lab + agents overlay and HEIMDALL_E2E_DEMO=1 / HEIMDALL_E2E_AGENTS=1.
 * Enrollment tokens must never appear in screenshots, traces, or logs.
 */

const execFileAsync = promisify(execFile);
const demoEnabled = process.env.HEIMDALL_E2E_DEMO === "1";
const agentsEnabled = process.env.HEIMDALL_E2E_AGENTS === "1";
const OWNER_A = "owner-a";
const composeDir = path.resolve(import.meta.dirname, "../../infrastructure/local");

type AgentItem = {
  id: string;
  name: string;
  ownerId: string;
  status: string;
  lastHeartbeatAt?: string;
  certificateExpiresAt?: string;
};

type CheckItem = {
  id: string;
  outcome: string;
  locationId?: string;
};

async function readJson<T>(res: Awaited<ReturnType<Page["request"]["get"]>>): Promise<T> {
  const text = await res.text();
  expect(res.ok(), `${res.status()} ${text}`).toBeTruthy();
  return JSON.parse(text) as T;
}

function ownerHeaders(ownerId: string): Record<string, string> {
  return { Accept: "application/json", "X-Heimdall-Expected-Owner": ownerId };
}

async function waitFor(label: string, fn: () => Promise<boolean>, timeoutMs = 180_000) {
  const deadline = Date.now() + timeoutMs;
  let lastErr: unknown;
  let lastNote = "";
  while (Date.now() < deadline) {
    try {
      if (await fn()) return;
    } catch (err) {
      lastErr = err;
      lastNote = String(err);
    }
    await new Promise((r) => setTimeout(r, 3_000));
  }
  throw new Error(`timed out waiting for ${label}${lastErr ? `: ${String(lastErr)}` : lastNote ? `: ${lastNote}` : ""}`);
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
    (url) => url.origin === "http://localhost:3000" && !url.pathname.startsWith("/api/auth"),
    { timeout: 60_000 },
  );
  const session = await readJson<{ authenticated: boolean; ownerId: string | null }>(
    await page.request.get("http://localhost:3000/api/auth/session"),
  );
  expect(session.authenticated).toBe(true);
  expect(session.ownerId).toBe(ownerId);
}

async function recreateAgent(token?: string) {
  const env: NodeJS.ProcessEnv = {
    ...process.env,
    HEIMDALL_AGENT_RENEW_THRESHOLD: process.env.HEIMDALL_AGENT_RENEW_THRESHOLD ?? "0.001",
  };
  if (token) env.HEIMDALL_AGENT_ENROLLMENT_TOKEN = token;
  else delete env.HEIMDALL_AGENT_ENROLLMENT_TOKEN;
  // A leftover identity volume makes the agent ignore a new enrollment token.
  await execFileAsync("docker", ["rm", "-f", "heimdall-agent-a", "heimdall-agent-a-identity-init"], { timeout: 60_000 }).catch(() => undefined);
  await execFileAsync("docker", ["volume", "rm", "-f", "heimdall_agent-a-identity"], { timeout: 60_000 });
  await execFileAsync(
    "docker",
    [
      "compose",
      "-f",
      "docker-compose.yml",
      "-f",
      "docker-compose.agents.yml",
      "--profile",
      "demo",
      "--profile",
      "agents",
      "up",
      "-d",
      "--no-deps",
      "--force-recreate",
      "agent-a-identity-init",
      "heimdall-agent-a",
    ],
    { cwd: composeDir, env, timeout: 120_000 },
  );
}

test.describe("enrolled agent lifecycle", () => {
  test.skip(!demoEnabled || !agentsEnabled, "Set HEIMDALL_E2E_DEMO=1 and HEIMDALL_E2E_AGENTS=1 with the agents overlay");
  test.describe.configure({ mode: "serial" });
  test.setTimeout(540_000);

  test("enroll, private check, reconnect, renew, revoke, restart", async ({ browser }: { browser: Browser }) => {
    const context = await browser.newContext();
    const page = await context.newPage();
    try {
      await loginViaPkce(page, "alice", "alice-demo-pass", OWNER_A);

      const created = await readJson<AgentItem>(
        await page.request.post("/api/v1/agents", {
          headers: { ...ownerHeaders(OWNER_A), "content-type": "application/json" },
          data: { name: `lifecycle-${Date.now()}` },
        }),
      );
      expect(created.status).toBe("pending_enrollment");

      const enrollment = await readJson<{ token: string; expiresAt: string }>(
        await page.request.post(`/api/v1/agents/${encodeURIComponent(created.id)}/enrollments`, {
          headers: { ...ownerHeaders(OWNER_A), "content-type": "application/json" },
          data: {},
        }),
      );
      expect(enrollment.token.length).toBeGreaterThan(8);
      await recreateAgent(enrollment.token);

      let expiryBeforeRenew = "";
      await waitFor("agent online after enroll", async () => {
        const got = await readJson<AgentItem>(
          await page.request.get(`/api/v1/agents/${encodeURIComponent(created.id)}`, { headers: ownerHeaders(OWNER_A) }),
        );
        if (got.status === "online" && got.lastHeartbeatAt && got.certificateExpiresAt) {
          expiryBeforeRenew = got.certificateExpiresAt;
          return true;
        }
        throw new Error(`status=${got.status} heartbeat=${Boolean(got.lastHeartbeatAt)} cert=${Boolean(got.certificateExpiresAt)}`);
      });

      const monitor = await readJson<{ id: string }>(
        await page.request.post("/api/v1/monitors", {
          headers: { ...ownerHeaders(OWNER_A), "content-type": "application/json" },
          data: {
            name: `private-lifecycle-${Date.now()}`,
            execution: "private_agent",
            agentId: created.id,
            alias: "private-health",
            intervalSeconds: 30,
            timeoutSeconds: 5,
          },
        }),
      );

      await waitFor("private check persisted", async () => {
        const checks = await readJson<{ items: CheckItem[] }>(
          await page.request.get(`/api/v1/monitors/${encodeURIComponent(monitor.id)}/checks?limit=10`, {
            headers: ownerHeaders(OWNER_A),
          }),
        );
        return checks.items.some((c) => c.outcome === "healthy" || c.outcome === "unhealthy" || c.outcome === "unknown");
      });

      await execFileAsync("docker", ["restart", "heimdall-agent-a"], { timeout: 60_000 });
      await waitFor("agent reconnect after restart", async () => {
        const got = await readJson<AgentItem>(
          await page.request.get(`/api/v1/agents/${encodeURIComponent(created.id)}`, { headers: ownerHeaders(OWNER_A) }),
        );
        return got.status === "online" && Boolean(got.lastHeartbeatAt);
      });

      await waitFor(
        "certificate renew",
        async () => {
          const got = await readJson<AgentItem>(
            await page.request.get(`/api/v1/agents/${encodeURIComponent(created.id)}`, { headers: ownerHeaders(OWNER_A) }),
          );
          return Boolean(got.certificateExpiresAt && expiryBeforeRenew && got.certificateExpiresAt !== expiryBeforeRenew);
        },
        180_000,
      );

      const revoked = await page.request.post(`/api/v1/agents/${encodeURIComponent(created.id)}/revoke`, {
        headers: ownerHeaders(OWNER_A),
      });
      expect(revoked.ok()).toBeTruthy();
      await waitFor("agent revoked", async () => {
        const got = await readJson<AgentItem>(
          await page.request.get(`/api/v1/agents/${encodeURIComponent(created.id)}`, { headers: ownerHeaders(OWNER_A) }),
        );
        return got.status === "revoked";
      }, 60_000);

      await execFileAsync("docker", ["restart", "heimdall-agent-a"], { timeout: 60_000 });
      await new Promise((r) => setTimeout(r, 15_000));
      const after = await readJson<AgentItem>(
        await page.request.get(`/api/v1/agents/${encodeURIComponent(created.id)}`, { headers: ownerHeaders(OWNER_A) }),
      );
      expect(after.status).toBe("revoked");
    } finally {
      await context.close();
    }
  });
});
