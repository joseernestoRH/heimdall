import { expect, test } from "@playwright/test";

/**
 * Demo Lab E2E (AC-20–23). Requires:
 *   docker compose --profile demo up -d --build
 * and HEIMDALL_E2E_DEMO=1.
 *
 * Asserts eventual scheduler outcomes with bounded polling — not mocked API
 * responses or fixed sleeps alone.
 */

const demoEnabled = process.env.HEIMDALL_E2E_DEMO === "1";
const control = process.env.DEMO_FIXTURE_CONTROL ?? "http://127.0.0.1:19090";
const webhookControl = process.env.DEMO_WEBHOOK_CONTROL ?? "http://127.0.0.1:19091";
const api = process.env.HEIMDALL_API ?? "http://127.0.0.1:8080";
const keycloakToken =
  process.env.KEYCLOAK_TOKEN_URL ??
  "http://127.0.0.1:8081/realms/heimdall/protocol/openid-connect/token";

async function setMode(service: string, mode: string, extra: Record<string, unknown> = {}) {
  const res = await fetch(`${control}/v1/services/${service}`, {
    method: "PUT",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ mode, ...extra }),
  });
  expect(res.ok).toBeTruthy();
}

async function token(username: string, password: string): Promise<string> {
  const body = new URLSearchParams({
    grant_type: "password",
    client_id: "heimdall-console",
    username,
    password,
  });
  const res = await fetch(keycloakToken, { method: "POST", body });
  expect(res.ok).toBeTruthy();
  const json = (await res.json()) as { access_token: string };
  return json.access_token;
}

async function waitFor(
  label: string,
  fn: () => Promise<boolean>,
  { timeoutMs = 240_000, intervalMs = 5_000 } = {},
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

test.describe("demo lab", () => {
  test.skip(!demoEnabled, "Set HEIMDALL_E2E_DEMO=1 with demo compose running");
  test.setTimeout(420_000);

  test("seeded monitors produce persisted checks", async () => {
    const access = await token("alice", "alice-demo-pass");
    await waitFor("persisted checks on Demo: Payment", async () => {
      const monitors = await fetch(`${api}/api/v1/monitors?limit=50`, {
        headers: { Authorization: `Bearer ${access}`, "X-Heimdall-Owner-Id": "owner-a" },
      });
      if (!monitors.ok) return false;
      const page = (await monitors.json()) as { items: { id: string; name: string }[] };
      const payment = page.items.find((m) => m.name === "Demo: Payment");
      if (!payment) return false;
      const checks = await fetch(`${api}/api/v1/monitors/${payment.id}/checks?limit=5`, {
        headers: { Authorization: `Bearer ${access}`, "X-Heimdall-Owner-Id": "owner-a" },
      });
      if (!checks.ok) return false;
      const body = (await checks.json()) as { items: unknown[] };
      return body.items.length > 0;
    });
  });

  test("unavailable then recovery opens and resolves an incident with webhook delivery", async () => {
    const access = await token("alice", "alice-demo-pass");
    await fetch(`${webhookControl}/v1/reset`, { method: "POST" });
    await setMode("payment", "healthy");

    let monitorId = "";
    await waitFor("payment monitor id", async () => {
      const monitors = await fetch(`${api}/api/v1/monitors?limit=50`, {
        headers: { Authorization: `Bearer ${access}`, "X-Heimdall-Owner-Id": "owner-a" },
      });
      const page = (await monitors.json()) as { items: { id: string; name: string }[] };
      const payment = page.items.find((m) => m.name === "Demo: Payment");
      if (!payment) return false;
      monitorId = payment.id;
      return true;
    });

    // Ensure a clean baseline (no open incident) before injecting failure.
    await waitFor("no open incident baseline", async () => {
      const res = await fetch(`${api}/api/v1/monitors/${monitorId}/incidents?status=open&limit=10`, {
        headers: { Authorization: `Bearer ${access}`, "X-Heimdall-Owner-Id": "owner-a" },
      });
      if (!res.ok) return false;
      const body = (await res.json()) as { items: { state?: string }[] };
      return body.items.filter((i) => i.state === "open").length === 0;
    });

    const deliveriesBefore = (await (await fetch(`${webhookControl}/v1/deliveries`)).json()) as unknown[];
    const beforeCount = Array.isArray(deliveriesBefore) ? deliveriesBefore.length : 0;

    await setMode("payment", "unavailable");

    await waitFor("open incident on payment", async () => {
      const res = await fetch(`${api}/api/v1/monitors/${monitorId}/incidents?status=open&limit=10`, {
        headers: { Authorization: `Bearer ${access}`, "X-Heimdall-Owner-Id": "owner-a" },
      });
      if (!res.ok) return false;
      const body = (await res.json()) as { items: { state?: string }[] };
      return body.items.some((i) => i.state === "open");
    });

    await waitFor("webhook delivery after open", async () => {
      const res = await fetch(`${webhookControl}/v1/deliveries`);
      const deliveries = (await res.json()) as unknown[];
      return Array.isArray(deliveries) && deliveries.length > beforeCount;
    });

    await setMode("payment", "healthy");

    await waitFor("incident resolved", async () => {
      const res = await fetch(`${api}/api/v1/monitors/${monitorId}/incidents?status=open&limit=10`, {
        headers: { Authorization: `Bearer ${access}`, "X-Heimdall-Owner-Id": "owner-a" },
      });
      if (!res.ok) return false;
      const body = (await res.json()) as { items: { state?: string }[] };
      return body.items.filter((i) => i.state === "open").length === 0;
    });
  });

  test("viewer cannot create monitors; cross-owner denied", async () => {
    const carol = await token("carol", "carol-demo-pass");
    const create = await fetch(`${api}/api/v1/monitors`, {
      method: "POST",
      headers: {
        Authorization: `Bearer ${carol}`,
        "X-Heimdall-Owner-Id": "owner-a",
        "content-type": "application/json",
      },
      body: JSON.stringify({
        name: "should-fail",
        url: "http://demo-fixtures/payment/health",
        intervalSeconds: 60,
        timeoutSeconds: 5,
      }),
    });
    expect(create.status).toBe(403);

    const bob = await token("bob", "bob-demo-pass");
    const cross = await fetch(`${api}/api/v1/monitors?limit=10`, {
      headers: { Authorization: `Bearer ${bob}`, "X-Heimdall-Owner-Id": "owner-a" },
    });
    expect(cross.status).toBe(403);
  });
});
