import http from "k6/http";
import { check, sleep } from "k6";

// Local reproducible smoke load (AC-15). Targets loopback only.
// Assumptions: one process, GET /health/live, about 45s, VUs 1→5→10→0.
// CI uploads the k6 summary for that SHA. Do not copy those numbers into docs.
// CPU and memory are not sampled. This is not a staging measurement.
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
    http_req_failed: ["rate<0.05"],
    http_req_duration: ["p(95)<500", "p(99)<1500"],
  },
};

const BASE = __ENV.HEIMDALL_BASE_URL || "http://127.0.0.1:8080";

export default function () {
  const live = http.get(`${BASE}/health/live`);
  check(live, { "live 200": (r) => r.status === 200 });
  sleep(0.2);
}
