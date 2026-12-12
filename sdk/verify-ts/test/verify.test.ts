import assert from "node:assert/strict";
import { test } from "node:test";
import { verifyWebhook, WebhookVerificationError } from "../src/index.ts";

// Standard Webhooks spec vector.
const secret = "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw";
const headers = {
  "webhook-id": "msg_p5jXN8AQM9LWM0D4loKWxJek",
  "webhook-timestamp": "1614265330",
  "webhook-signature": "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=",
};
const payload = '{"test": 2432232314}';
const nowSeconds = 1614265330;

test("accepts the spec vector", async () => {
  assert.equal(await verifyWebhook({ payload, headers, secrets: [secret], nowSeconds }), headers["webhook-id"]);
});

test("accepts a Headers object and bytes", async () => {
  await verifyWebhook({ payload: new TextEncoder().encode(payload), headers: new Headers(headers), secrets: [secret], nowSeconds });
});

test("rejects tampering, stale timestamps and wrong secrets", async () => {
  const bad = [
    { payload: '{"test": 1}', headers, secrets: [secret], nowSeconds },
    { payload, headers: { ...headers, "webhook-id": "msg_other" }, secrets: [secret], nowSeconds },
    { payload, headers, secrets: [secret], nowSeconds: nowSeconds + 301 },
    { payload, headers, secrets: [secret], nowSeconds: nowSeconds - 301 },
    { payload, headers, secrets: ["whsec_c2Vjb25kLXNlY3JldC1rZXk="], nowSeconds },
    { payload, headers: { ...headers, "webhook-signature": "v2,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=" }, secrets: [secret], nowSeconds },
    { payload, headers: { "webhook-id": "x" }, secrets: [secret], nowSeconds },
  ];
  for (const o of bad) await assert.rejects(verifyWebhook(o), WebhookVerificationError);
});

test("rotation: either secret verifies a header with two signatures", async () => {
  const both = { ...headers, "webhook-signature": "v1,bm9wZQ== " + headers["webhook-signature"] };
  await verifyWebhook({ payload, headers: both, secrets: ["whsec_c2Vjb25kLXNlY3JldC1rZXk=", secret], nowSeconds });
});
