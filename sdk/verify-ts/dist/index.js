// Verify Hookline (Standard Webhooks) signatures. Works in Node 22+, Deno, Bun, browsers and
// edge runtimes (Web Crypto). crypto.subtle.verify compares in constant time.
//
//   const ok = await verifyWebhook({ payload: rawBody, headers: req.headers, secrets: [process.env.HOOKLINE_SECRET!] });
//
// Delivery is at-least-once: deduplicate on the webhook-id header.
export class WebhookVerificationError extends Error {
}
const enc = new TextEncoder();
function header(h, name) {
    if (typeof h.get === "function")
        return h.get(name) ?? "";
    const v = h[name] ?? h[name.toLowerCase()];
    return Array.isArray(v) ? (v[0] ?? "") : (v ?? "");
}
function b64decode(s) {
    const bin = atob(s);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++)
        out[i] = bin.charCodeAt(i);
    return out;
}
/** Throws WebhookVerificationError unless the delivery is authentic and fresh; returns the webhook-id. */
export async function verifyWebhook(opts) {
    const id = header(opts.headers, "webhook-id");
    const ts = header(opts.headers, "webhook-timestamp");
    const sigHeader = header(opts.headers, "webhook-signature");
    if (!id || !ts || !sigHeader)
        throw new WebhookVerificationError("missing webhook headers");
    const sent = Number(ts);
    const now = opts.nowSeconds ?? Math.floor(Date.now() / 1000);
    const tol = opts.toleranceSeconds ?? 300;
    if (!Number.isInteger(sent) || Math.abs(now - sent) > tol)
        throw new WebhookVerificationError("timestamp outside tolerance");
    const body = typeof opts.payload === "string" ? enc.encode(opts.payload) : opts.payload;
    const prefix = enc.encode(`${id}.${ts}.`);
    const data = new Uint8Array(prefix.length + body.length);
    data.set(prefix);
    data.set(body, prefix.length);
    const candidates = sigHeader
        .split(" ")
        .filter((s) => s.startsWith("v1,"))
        .map((s) => {
        try {
            return b64decode(s.slice(3));
        }
        catch {
            return null;
        }
    })
        .filter((s) => s !== null);
    for (const secret of opts.secrets) {
        let raw;
        try {
            raw = b64decode(secret.replace(/^whsec_/, ""));
        }
        catch {
            throw new WebhookVerificationError("secret must be whsec_<base64>");
        }
        const key = await crypto.subtle.importKey("raw", raw, { name: "HMAC", hash: "SHA-256" }, false, ["verify"]);
        for (const sig of candidates) {
            if (await crypto.subtle.verify("HMAC", key, sig, data))
                return id;
        }
    }
    throw new WebhookVerificationError("no valid signature");
}
