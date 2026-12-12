// Bundle analysis by route: compressed JavaScript actually downloaded on a cold cache when a
// signed-in operator opens each page (what users pay), plus what later lazy chunks add.
import { chromium } from "@playwright/test";
import { writeFileSync } from "node:fs";

const base = process.argv[2] ?? "http://localhost:3000";
const email = `bundle-${Date.now()}@example.com`;
const password = "bundle-password-1";
const post = async (path, token, body) => {
  const r = await fetch(base + path, { method: "POST", headers: { "Content-Type": "application/json", ...(token ? { Authorization: `Bearer ${token}` } : {}) }, body: JSON.stringify(body) });
  if (!r.ok) throw new Error(`${path} ${r.status}`);
  return r.json();
};
const t = (await post("/v1/auth/signup", null, { email, password, tenant_name: "Bundle" })).access_token;
await post("/v1/event-types", t, { name: "invoice.paid" });
const app = await post("/v1/apps", t, { name: "Bundle app" });
const ep = await post(`/v1/apps/${app.id}/endpoints`, t, { url: "http://127.0.0.1:9000/hooks/b" });
const msg = await post(`/v1/apps/${app.id}/messages`, t, { event_type: "invoice.paid", payload: { a: 1 } });

const browser = await chromium.launch();
const ctx = await browser.newContext();
const page = await ctx.newPage();
const cdp = await ctx.newCDPSession(page);
await cdp.send("Network.enable");
await cdp.send("Network.setCacheDisabled", { cacheDisabled: true });
await page.goto(`${base}/login`);
await page.getByLabel("Email").fill(email);
await page.getByLabel("Password").fill(password);
await page.getByRole("button", { name: "Sign in" }).click();
await page.getByRole("heading", { name: "Overview" }).waitFor();

let bytes = 0, files = 0;
page.on("requestfinished", async (req) => {
  if (req.resourceType() !== "script") return;
  const s = await req.sizes().catch(() => null);
  if (s) { bytes += s.responseBodySize; files++; }
});
const routes = [
  ["/", "Overview"], ["/apps", "Applications"], [`/apps/${app.id}`, "Application"],
  [`/apps/${app.id}/endpoints/${ep.id}`, "Endpoint detail"], ["/messages", "Messages"],
  [`/messages/${msg.id}`, "Message detail"], ["/settings/api-keys", "API keys"], ["/system", "System"], ["/docs", "API reference"],
];
const rows = [];
for (const [path, name] of routes) {
  bytes = 0; files = 0;
  await page.goto(base + path);                 // full cold load (cache disabled)
  await page.waitForLoadState("networkidle");
  rows.push({ route: name, jsKiB: Math.round(bytes / 1024), scripts: files });
  console.log(`${name.padEnd(18)} ${String(Math.round(bytes / 1024)).padStart(5)} KiB JS (compressed) in ${files} files`);
}
writeFileSync("e2e/bundle-report.json", JSON.stringify({ date: new Date().toISOString(), rows }, null, 2));
await browser.close();
