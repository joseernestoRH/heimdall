import http from "k6/http";
import { check, sleep } from "k6";

// Local reproducible API load (AC-15). Targets loopback only.
// Assumptions (also recorded in CI):
// - one process on 127.0.0.1:8080
// - HEIMDALL_DEV_OWNER_AUTH=true (loopback owner header)
// - HEIMDALL_SCHEDULER_ENABLED=true, memory store, fixtures mixed
// - owner header X-Heimdall-Owner-Id=owner-a
// - ramp ~45s VUs 1→5→10→0; CPU/memory sampled out-of-band into resource-sample.json
// - not a staging or AWS result; do not paste numbers into docs as capacity claims

export const options = {
  scenarios: {
    ramp: {
      executor: "ramping-vus",
      startVUs: 1,
      stages: [
        { duration: "15s", target: 5 },
        { duration: "20s", target: 10 },
        { duration: "10s", target: 0 },
      ],
    },
  },
  thresholds: {
    http_req_failed: ["rate<0.1"],
    http_req_duration: ["p(95)<2000", "p(99)<5000"],
  },
};

const BASE = __ENV.HEIMDALL_BASE_URL || "http://127.0.0.1:8080";
const OWNER = __ENV.HEIMDALL_OWNER_ID || "owner-a";
const headers = {
  accept: "application/json",
  "content-type": "application/json",
  "X-Heimdall-Owner-Id": OWNER,
};

export default function () {
  const live = http.get(`${BASE}/health/live`);
  check(live, { "live 200": (r) => r.status === 200 });

  const list = http.get(`${BASE}/api/v1/monitors`, { headers });
  check(list, { "list monitors 200": (r) => r.status === 200 });

  const overview = http.get(`${BASE}/api/v1/overview`, { headers });
  check(overview, { "overview 200 or 404": (r) => r.status === 200 || r.status === 404 });

  let monitorId = null;
  try {
    const body = list.json();
    if (body && Array.isArray(body.items) && body.items.length > 0) {
      monitorId = body.items[0].id;
    }
  } catch (_) {}

  if (monitorId) {
    const one = http.get(`${BASE}/api/v1/monitors/${monitorId}`, { headers });
    check(one, { "get monitor 200": (r) => r.status === 200 });
    const checks = http.get(`${BASE}/api/v1/monitors/${monitorId}/checks`, { headers });
    check(checks, { "list checks 200": (r) => r.status === 200 });
    const summary = http.get(`${BASE}/api/v1/monitors/${monitorId}/summary`, { headers });
    check(summary, { "summary 200": (r) => r.status === 200 });
  } else if (__VU === 1 && __ITER === 0) {
    const created = http.post(
      `${BASE}/api/v1/monitors`,
      JSON.stringify({
        name: `k6-smoke-${Date.now()}`,
        url: "https://example.invalid/health",
        intervalSeconds: 60,
        timeoutSeconds: 5,
        enabled: false,
      }),
      { headers },
    );
    check(created, { "create monitor 201": (r) => r.status === 201 || r.status === 200 });
  }

  sleep(0.2);
}
