import { randomBytes } from "node:crypto";
import { expect, test, type APIRequestContext } from "@playwright/test";
import { API, expectNoHorizontalOverflow, PRIMARY_OWNER, SECONDARY_OWNER, settle } from "./support";

// Synthetic infrastructure metrics sent to the local fixture stack over
// authenticated OTLP/JSON. Stores are in memory.
const OTLP = "http://127.0.0.1:18081";
const run = randomBytes(3).toString("hex");
const CLUSTER = `e2e-${run}`;
const MIB = 2 ** 20;
const MIN = 60_000;

const attrs = (a: Record<string, string>) => Object.entries(a).map(([key, stringValue]) => ({ key, value: { stringValue } }));
const nanos = (ms: number) => `${BigInt(ms) * 1_000_000n}`;
const resource = (a: Record<string, string>, metrics: object[]) => ({
  resource: { attributes: attrs({ "k8s.cluster.name": CLUSTER, "k8s.namespace.name": "shop", ...a }) },
  scopeMetrics: [{ metrics }],
});
const gauge = (name: string, unit: string, times: number[], asDouble: number) => ({
  name,
  unit,
  gauge: { dataPoints: times.map((t) => ({ timeUnixNano: nanos(t), asDouble })) },
});
const counter = (name: string, start: number, times: number[], cores: number) => ({
  name,
  unit: "s",
  sum: {
    aggregationTemporality: 2,
    isMonotonic: true,
    dataPoints: times.map((t) => ({ startTimeUnixNano: nanos(start), timeUnixNano: nanos(t), asDouble: ((t - start) / 1000) * cores })),
  },
});
/** Samples every 30 s in [from, to]. */
const every = (from: number, to: number) => Array.from({ length: Math.floor((to - from) / 30_000) + 1 }, (_, i) => from + i * 30_000);

function pod(name: string, uid: string, owner: string, start: number, times: number[], opts: { cores: number; limit?: number; restarts?: number }) {
  const id = { "k8s.pod.name": name, "k8s.pod.uid": uid };
  const limits = opts.limit
    ? [gauge("k8s.container.cpu_limit", "{cpu}", times, opts.limit), gauge("k8s.container.memory_limit", "By", times, 512 * MIB)]
    : [];
  return [
    resource({ ...id, "k8s.statefulset.name": owner }, [gauge("heimdall.pod.info", "", times, 1)]),
    resource(id, [
      gauge("k8s.pod.phase", "", times, 2),
      counter("k8s.pod.cpu.time", start, times, opts.cores),
      gauge("k8s.pod.memory.working_set", "By", times, 256 * MIB),
    ]),
    resource({ ...id, "k8s.container.name": "app" }, [
      counter("container.cpu.time", start, times, opts.cores),
      gauge("container.memory.working_set", "By", times, 256 * MIB),
      gauge("k8s.container.cpu_request", "{cpu}", times, 0.25),
      gauge("k8s.container.memory_request", "By", times, 128 * MIB),
      gauge("k8s.container.restarts", "{restart}", times, opts.restarts ?? 0),
      ...limits,
    ]),
  ];
}

const workload = (name: string, times: number[], desired: number, ready: number) =>
  resource({ "k8s.statefulset.name": name }, [
    gauge("k8s.statefulset.desired_pods", "{pod}", times, desired),
    gauge("k8s.statefulset.ready_pods", "{pod}", times, ready),
  ]);

async function send(request: APIRequestContext, owner: string, resourceMetrics: object[]) {
  const created = await request.post(`${API}/telemetry/credentials`, {
    headers: { "X-Heimdall-Owner-Id": owner },
    data: { name: `infra-e2e-${run}` },
  });
  expect(created.status()).toBe(201);
  const { token } = (await created.json()) as { token: string };
  const res = await request.post(`${OTLP}/v1/metrics`, { headers: { Authorization: `Bearer ${token}` }, data: { resourceMetrics } });
  expect(res.status()).toBe(200);
}

const span = () => `from=${new Date(Date.now() - 3600_000).toISOString()}&to=${new Date().toISOString()}`;
async function list(request: APIRequestContext, owner: string) {
  const res = await request.get(`${API}/infra/resources?${span()}&scope=${CLUSTER}&kind=workload`, { headers: { "X-Heimdall-Owner-Id": owner } });
  expect(res.status()).toBe(200);
  return ((await res.json()) as { items: { id: string; name: string }[] }).items;
}

test.describe("infrastructure", () => {
  test.beforeAll(async ({ request }) => {
    const now = Date.now() - 5_000;
    const live = every(now - 10 * MIN, now);
    const early = every(now - 30 * MIN, now - 20 * MIN);
    const late = every(now - 12 * MIN, now);
    const old = every(now - 12 * MIN, now - 7 * MIN);
    await send(request, PRIMARY_OWNER, [
      workload("orders", live, 3, 2),
      ...pod("orders-0", "o0", "orders", now - 60 * MIN, live, { cores: 0.25, limit: 0.5 }),
      ...pod("orders-1", "o1", "orders", now - 60 * MIN, live, { cores: 0.5, limit: 1 }),
      workload("queue", [...early, ...late], 1, 1),
      ...pod("queue-0", "q-first", "queue", now - 60 * MIN, early, { cores: 0.2 }),
      ...pod("queue-0", "q-second", "queue", now - 12.5 * MIN, late.slice(0, 10), { cores: 0.2 }),
      ...pod("queue-0", "q-second", "queue", now - 7.25 * MIN, late.slice(10), { cores: 0.2, restarts: 1 }),
      workload("retired", old, 1, 1),
      ...pod("retired-0", "r0", "retired", now - 60 * MIN, old, { cores: 0.1, limit: 1 }),
    ]);
    await send(request, SECONDARY_OWNER, [workload("orders", live, 9, 9), workload("foreign", live, 1, 1)]);
  });

  test("goes from the inventory to a container in three selections", async ({ page }) => {
    await page.goto("/?window=24h");
    await settle(page);
    await page.getByRole("link", { name: "Infrastructure", exact: true }).click();
    await expect(page).toHaveURL(/\/infrastructure\?window=1h/);
    const row = page.getByRole("row", { name: /^orders shop StatefulSet/ });
    await expect(row).toContainText("2 of 3 replicas");
    await expect(row).toContainText("0.75 cores");
    await expect(row).toContainText("512 MiB");

    await row.getByRole("link", { name: "orders" }).click();
    const cpu = page.getByRole("region", { name: "CPU" });
    await expect(cpu).toContainText("Request0.5 cores");
    await expect(cpu).toContainText("Limit1.5 cores");
    await expect(cpu).toContainText("Utilization50%");
    await expect(page.getByRole("region", { name: "Replicas" })).toContainText("Missing1");

    await page.getByRole("region", { name: "Pods" }).getByRole("link", { name: "orders-0" }).click();
    await expect(page.getByRole("heading", { name: "orders-0", level: 1 })).toBeVisible();
    await page.getByRole("region", { name: "Containers" }).getByRole("link", { name: "app" }).click();
    await expect(page.getByRole("heading", { name: "app", level: 1 })).toBeVisible();
    await expect(cpu).toContainText("Usage0.25 cores");
    await expect(cpu).toContainText("Limit0.5 cores");
    await expect(page.getByRole("region", { name: "Memory" })).toContainText("Limit512 MiB");
  });

  test("marks lifecycle events, gaps and unknown limits", async ({ page }) => {
    await page.goto(`/infrastructure?window=1h&kind=pod&scope=${CLUSTER}`);
    await page.getByRole("link", { name: "queue-0" }).click();
    const events = page.getByRole("region", { name: "Lifecycle events" });
    await expect(events).toContainText("Restart");
    await expect(events).toContainText("Instance changed");
    const chart = page.getByRole("figure", { name: /^Memory/ });
    await expect(chart.locator('[data-event="instance_changed"]')).toHaveCount(1);
    expect(await chart.locator('[data-series="memory.usage"] [data-segment]').count()).toBeGreaterThan(1);
    await expect(page.getByRole("region", { name: "CPU" })).toContainText("Unknownlimit not set");

    await page.setViewportSize({ width: 390, height: 844 });
    await settle(page);
    await expectNoHorizontalOverflow(page);
    await page.getByRole("link", { name: "All resources" }).click();
    await expect(page.getByLabel("Kind")).toHaveValue("pod");
  });

  test("shows stale data, an empty filter and the unsupported window", async ({ page }) => {
    await page.goto(`/infrastructure?window=1h&kind=workload&scope=${CLUSTER}`);
    const row = page.getByRole("row", { name: /retired/ });
    await expect(row).toContainText("Stale");
    await expect(row).toContainText(/last 256 MiB \d+m ago/);
    await row.getByRole("link").click();
    await expect(page.getByRole("note")).toContainText("stopped reporting");

    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto("/infrastructure?window=1h");
    await expect(page.getByRole("table")).toBeVisible();
    await settle(page);
    await expectNoHorizontalOverflow(page);
    await page.getByLabel("Namespace").fill("nowhere");
    await page.getByRole("button", { name: "Apply" }).click();
    await expect(page.getByText("No matching resources")).toBeVisible();

    await page.goto("/infrastructure?window=7d");
    await expect(page.getByText("Infrastructure covers at most 24 hours")).toBeVisible();
    await page.getByRole("button", { name: "Show last hour" }).click();
    await expect(page.getByRole("table")).toBeVisible();
  });

  test("keeps owners apart", async ({ page, request }) => {
    const mine = await list(request, PRIMARY_OWNER);
    const theirs = await list(request, SECONDARY_OWNER);
    expect(mine.map((i) => i.name)).toEqual(["orders", "queue", "retired"]);
    expect(theirs.map((i) => i.name)).toEqual(["foreign", "orders"]);

    const res = await request.get(`${API}/infra/resources/${mine[0]?.id}?${span()}`, { headers: { "X-Heimdall-Owner-Id": SECONDARY_OWNER } });
    expect(res.status()).toBe(404);

    await page.goto(`/infrastructure?window=1h&kind=workload&scope=${CLUSTER}`);
    await expect(page.getByRole("row", { name: /orders/ })).toContainText("2 of 3 replicas");
    await expect(page.getByRole("link", { name: "foreign" })).toHaveCount(0);
    await page.goto(`/infrastructure/${theirs[1]?.id}?window=1h`);
    await expect(page.getByText("Resource not found")).toBeVisible();
  });
});
