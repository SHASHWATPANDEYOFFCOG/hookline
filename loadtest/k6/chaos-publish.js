// Publishes at a fixed rate while a chaos action (PostgreSQL restart) happens, and records
// every status code. Accepted message ids are logged so the script can check none was lost.
import http from "k6/http";
import { Counter } from "k6/metrics";

const accepted = new Counter("accepted_202");
const unavailable = new Counter("unavailable_503");
const unavailableWithRetryAfter = new Counter("unavailable_503_with_retry_after");
const other = new Counter("other_status");

export const options = {
  scenarios: { pub: { executor: "constant-arrival-rate", rate: Number(__ENV.RATE || 50), timeUnit: "1s", duration: __ENV.DURATION || "40s", preAllocatedVUs: 50, maxVUs: 200 } },
};

export default function () {
  const res = http.post(`${__ENV.API}/v1/apps/${__ENV.APP}/messages`, JSON.stringify({ event_type: "invoice.paid", payload: { t: Date.now() } }), {
    headers: { Authorization: `Bearer ${__ENV.KEY}`, "Content-Type": "application/json" },
    timeout: "10s",
  });
  if (res.status === 202) {
    accepted.add(1);
    console.log("ACCEPTED " + res.json("id"));
  } else if (res.status === 503) {
    unavailable.add(1);
    if (res.headers["Retry-After"]) unavailableWithRetryAfter.add(1);
  } else {
    other.add(1);
    console.log(`OTHER ${res.status} ${res.body}`);
  }
}
