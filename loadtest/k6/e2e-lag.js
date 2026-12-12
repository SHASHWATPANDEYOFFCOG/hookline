// End-to-end delivery lag at a fixed publish rate. Payloads carry sent_at_ms; the chaos
// receiver records receipt time per route, so lag = receive - publish (same machine clock).
import http from "k6/http";
import { check, sleep } from "k6";

const API = __ENV.API || "http://localhost:8080";
const CHAOS = __ENV.CHAOS || "http://localhost:9000";
const RATE = Number(__ENV.RATE || 100);
const DURATION = __ENV.DURATION || "60s";

export const options = {
  discardResponseBodies: true,
  scenarios: { fixed: { executor: "constant-arrival-rate", rate: RATE, timeUnit: "1s", duration: DURATION, preAllocatedVUs: 50, maxVUs: 200 } },
  summaryTrendStats: ["avg", "p(50)", "p(95)", "p(99)", "max"],
};

export function setup() {
  http.post(`${CHAOS}/reset`);
}

export default function () {
  const res = http.post(
    `${API}/v1/apps/${__ENV.APP}/messages`,
    JSON.stringify({ event_type: "invoice.paid", payload: { sent_at_ms: Date.now(), vu: __VU, it: __ITER } }),
    { headers: { Authorization: `Bearer ${__ENV.KEY}`, "Content-Type": "application/json" } },
  );
  check(res, { "202": (r) => r.status === 202 });
}

export function teardown() {
  sleep(8); // let in-flight deliveries land before reading receiver stats
  console.log("CHAOS_STATS " + http.get(`${CHAOS}/stats`, { responseType: "text" }).body);
}
