// Lighthouse on authenticated pages. Playwright signs in inside a persistent Chromium profile
// that exposes remote debugging; Lighthouse then audits in the same browser, and each new tab
// restores the session through the refresh cookie (the access token lives in memory only).
//
//   node e2e/lighthouse.mjs [baseURL]      (stack must be running: api, worker, next start)
import { chromium } from "@playwright/test";
import lighthouse from "lighthouse";
import desktopConfig from "lighthouse/core/config/desktop-config.js";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const base = process.argv[2] ?? "http://localhost:3000";
const email = `lh-${Date.now()}@example.com`;
const password = "lighthouse-password-1";

async function api(path, token, body) {
  const res = await fetch(base + path, {
    method: body ? "POST" : "GET",
    headers: { "Content-Type": "application/json", ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  });
  if (!res.ok) throw new Error(`${path}: ${res.status} ${await res.text()}`);
  return res.json();
}

// Real data through the real API so pages are not measured in their empty state.
const session = await api("/v1/auth/signup", null, { email, password, tenant_name: "Lighthouse" });
const t = session.access_token;
await api("/v1/event-types", t, { name: "invoice.paid" });
const app = await api("/v1/apps", t, { name: "Lighthouse app" });
const ep = await api(`/v1/apps/${app.id}/endpoints`, t, { url: "http://127.0.0.1:9000/hooks/lh" });
for (let i = 0; i < 20; i++) await api(`/v1/apps/${app.id}/messages`, t, { event_type: "invoice.paid", payload: { i } });
await new Promise((r) => setTimeout(r, 3000)); // let the worker deliver

const port = 9333;
const ctx = await chromium.launchPersistentContext(mkdtempSync(join(tmpdir(), "hl-lh-")), {
  headless: true,
  args: [`--remote-debugging-port=${port}`],
});
const page = ctx.pages()[0] ?? (await ctx.newPage());
await page.goto(`${base}/login`);
await page.getByLabel("Email").fill(email);
await page.getByLabel("Password").fill(password);
await page.getByRole("button", { name: "Sign in" }).click();
await page.getByRole("heading", { name: "Overview" }).waitFor();

const targets = [
  { name: "Overview", path: "/" },
  { name: "Endpoint detail", path: `/apps/${app.id}/endpoints/${ep.id}` },
  { name: "Login (unauthenticated)", path: "/login" },
];
const rows = [];
for (const preset of (process.env.PRESETS ?? "mobile,desktop").split(",")) {
  for (const tg of targets) {
    const flags = { port, output: "json", logLevel: "error", disableStorageReset: true, onlyCategories: ["performance", "accessibility", "best-practices"] };
    const result = await lighthouse(base + tg.path, flags, preset === "desktop" ? desktopConfig : undefined);
    const c = result.lhr.categories;
    const a = result.lhr.audits;
    const row = {
      preset,
      page: tg.name,
      performance: Math.round(c.performance.score * 100),
      accessibility: Math.round(c.accessibility.score * 100),
      bestPractices: Math.round(c["best-practices"].score * 100),
      fcp: a["first-contentful-paint"].displayValue,
      lcp: a["largest-contentful-paint"].displayValue,
      tbt: a["total-blocking-time"].displayValue,
      cls: a["cumulative-layout-shift"].displayValue,
      finalUrl: result.lhr.finalDisplayedUrl,
      lcpElement: a["largest-contentful-paint-element"]?.details?.items?.[0]?.items?.[0]?.node?.snippet?.slice(0, 120),
      topScripts: (a["bootup-time"]?.details?.items ?? []).slice(0, 4).map((i) => ({ url: String(i.url).replace(base, "").slice(0, 70), scriptingMs: Math.round(i.scripting) })),
      unusedJsKiB: Math.round((a["unused-javascript"]?.details?.overallSavingsBytes ?? 0) / 1024),
      totalKiB: Math.round((a["total-byte-weight"]?.numericValue ?? 0) / 1024),
    };
    rows.push(row);
    console.log(JSON.stringify(row));
  }
}
writeFileSync("e2e/lighthouse-results.json", JSON.stringify({ date: new Date().toISOString(), lighthouse: "13", rows }, null, 2));
await ctx.close();
