// Ingest throughput and latency: ramps the publish rate against one API replica.
// Each message fans out to the app's endpoints (3 in the benchmark setup).
import http from "k6/http";
import { check } from "k6";

const API = __ENV.API || "http://localhost:8080";
const KEY = __ENV.KEY;
const APP = __ENV.APP;

export const options = {
  discardResponseBodies: true,
  scenarios: {
    ramp: {
      executor: "ramping-arrival-rate",
      startRate: 50,
      timeUnit: "1s",
      preAllocatedVUs: 100,
      maxVUs: 400,
      stages: [
        { target: 100, duration: "20s" },
        { target: 200, duration: "20s" },
        { target: 400, duration: "20s" },
        { target: 600, duration: "20s" },
        { target: 800, duration: "20s" },
      ],
    },
  },
  thresholds: { http_req_failed: ["rate<0.01"], "http_req_duration{expected_response:true}": ["p(95)<250"] },
  summaryTrendStats: ["avg", "p(50)", "p(95)", "p(99)", "max"],
};

export default function () {
  const res = http.post(
    `${API}/v1/apps/${APP}/messages`,
    JSON.stringify({ event_type: "invoice.paid", payload: { invoice_id: `inv_${__VU}_${__ITER}`, amount: 4999, sent_at_ms: Date.now() } }),
    { headers: { Authorization: `Bearer ${KEY}`, "Content-Type": "application/json" } },
  );
  check(res, { "202": (r) => r.status === 202 });
}
