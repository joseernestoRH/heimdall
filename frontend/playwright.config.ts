import { defineConfig, devices } from "@playwright/test";

// E2E runs against a dedicated local stack: the Go API with synthetic dev
// fixtures (scheduler disabled, so no outbound probes) and Next.js, which
// proxies /api/v1 with a server-injected development owner header.
const API_PORT = 18080;
const OTLP_HTTP_PORT = 18081;
const OTLP_GRPC_PORT = 18082;
const WEB_PORT = 15173;
const isCI = Boolean(process.env.CI);

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: false,
  workers: 1,
  forbidOnly: isCI,
  retries: isCI ? 1 : 0,
  reporter: isCI ? [["list"], ["html", { open: "never" }]] : "list",
  timeout: 60_000,
  expect: { timeout: 15_000 },
  use: {
    baseURL: `http://127.0.0.1:${WEB_PORT}`,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
  projects: [
    {
      name: "e2e",
      testMatch: /(?:console|apm|infra|logs)\.spec\.ts/,
      use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } },
    },
    {
      name: "screenshots",
      testMatch: /screenshots\.spec\.ts/,
      use: { ...devices["Desktop Chrome"], deviceScaleFactor: 1 },
    },
    {
      // Requires demo compose + HEIMDALL_E2E_DEMO=1; no local webServer.
      // localhost matches HEIMDALL_OIDC_REDIRECT_URI. Compose publishes that
      // port on 127.0.0.1 only.
      name: "demo-lab",
      testMatch: /(?:demo-lab|private-agents|agent-lifecycle)\.spec\.ts/,
      timeout: 600_000,
      retries: 0,
      use: { ...devices["Desktop Chrome"], baseURL: "http://localhost:3000" },
    },
    {
      // Requires the unified lab (infrastructure/local/demo/lab.sh start).
      name: "unified-lab",
      testMatch: /unified-lab\.spec\.ts/,
      timeout: 180_000,
      retries: 0,
      use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 }, baseURL: "http://localhost:3000" },
    },
  ],
  webServer: process.env.HEIMDALL_E2E_DEMO === "1" ? undefined : [
    {
      command: "go run ./cmd/heimdall",
      cwd: "../backend",
      url: `http://127.0.0.1:${API_PORT}/health/live`,
      reuseExistingServer: false,
      timeout: 120_000,
      env: {
        HEIMDALL_DEV_OWNER_AUTH: "true",
        HEIMDALL_HTTP_ADDR: `127.0.0.1:${API_PORT}`,
        HEIMDALL_SCHEDULER_ENABLED: "false",
        HEIMDALL_DEV_FIXTURES: "mixed",
        HEIMDALL_OTLP_HTTP_ADDR: `127.0.0.1:${OTLP_HTTP_PORT}`,
        HEIMDALL_OTLP_GRPC_ADDR: `127.0.0.1:${OTLP_GRPC_PORT}`,
      },
    },
    {
      command: `npx next dev --hostname 127.0.0.1 --port ${WEB_PORT}`,
      url: `http://127.0.0.1:${WEB_PORT}`,
      reuseExistingServer: false,
      timeout: 120_000,
      env: {
        HEIMDALL_API_PROXY: `http://127.0.0.1:${API_PORT}`,
        NODE_ENV: "development",
      },
    },
  ],
});
