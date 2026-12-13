import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";

// One operator journey through the real stack, then accessibility + responsive checks on
// every route with the data that journey created.

test.describe.configure({ mode: "serial" });

const email = `e2e-${Date.now()}@example.com`;
const password = "correct-horse-battery";
// Where the worker delivers. Default: the chaos receiver on loopback (local runs start every
// process on this machine). Against docker compose the worker reaches it by service name.
const receiverUrl = process.env.E2E_RECEIVER_URL ?? "http://127.0.0.1:9000/hooks/e2e";
let page: Page;
let appUrl = "";
let endpointUrl = "";
let apiKey = "";
let messageId = "";

test.beforeAll(async ({ browser }) => {
  page = await (await browser.newContext()).newPage(); // AxeBuilder needs a context-owned page
});

test.afterAll(async () => {
  await page.close();
});

test("sign up lands on an empty overview", async () => {
  await page.goto("/signup");
  await page.getByLabel("Workspace name").fill("E2E Invoicing");
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Create workspace" }).click();
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect(page.getByText("No delivery attempts in the last 24 hours")).toBeVisible();
  await expect(page.getByText("Every endpoint is active and healthy.")).toBeVisible();
});

test("session survives a reload (refresh cookie, in-memory access token)", async () => {
  await page.reload();
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
});

test("define an event type", async () => {
  await page.goto("/event-types");
  await page.getByRole("button", { name: "New event type" }).first().click();
  await page.getByLabel("Name").fill("invoice.paid");
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("cell", { name: "invoice.paid" }).first()).toBeVisible();
});

test("create an application and an endpoint", async () => {
  await page.goto("/apps");
  await page.getByRole("button", { name: "New application" }).first().click();
  await page.getByLabel("Name").fill("Acme Corp");
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Acme Corp" })).toBeVisible();
  appUrl = page.url();

  await page.getByRole("button", { name: "Add endpoint" }).first().click();
  const url = page.getByLabel("URL");
  await url.fill("ftp://nope");
  await expect(page.getByText(/Use https/)).toBeVisible(); // live validation
  await url.fill(receiverUrl);
  await page.getByRole("button", { name: "Create endpoint" }).click();
  await expect(page.getByRole("tab", { name: "Overview" })).toBeVisible();
  endpointUrl = page.url();
});

test("reveal the signing secret and register it with the receiver", async ({ request }) => {
  await page.getByRole("tab", { name: "Secret" }).click();
  await page.getByRole("button", { name: "Reveal secret" }).click();
  const secret = (await page.locator("code", { hasText: "whsec_" }).first().textContent())!.trim();
  expect(secret).toMatch(/^whsec_/);
  const r = await request.put("http://localhost:9000/control/e2e", { data: { secrets: [secret] } });
  expect(r.status()).toBe(204);
});

test("create an API key (shown once)", async () => {
  await page.goto("/settings/api-keys");
  await page.getByRole("button", { name: "New API key" }).first().click();
  await page.getByLabel("Name").fill("e2e producer");
  await page.getByRole("button", { name: "Create key" }).click();
  apiKey = (await page.locator("code", { hasText: "hl_live_" }).textContent())!.trim();
  expect(apiKey).toMatch(/^hl_live_[0-9a-f]{8}_/);
  await page.getByRole("button", { name: "I have stored it" }).click();
  await expect(page.getByText("hl_live_", { exact: false }).first()).toBeVisible();
});

test("publish through the API and watch the signed delivery succeed", async ({ request }) => {
  const appId = appUrl.split("/apps/")[1];
  const res = await request.post(`http://localhost:8080/v1/apps/${appId}/messages`, {
    headers: { Authorization: `Bearer ${apiKey}`, "Idempotency-Key": "e2e-order-1" },
    data: { event_type: "invoice.paid", payload: { invoice_id: "inv_e2e", amount: 4999, currency: "INR" } },
  });
  expect(res.status()).toBe(202);
  const body = await res.json();
  expect(body.tasks_created).toBe(1);
  messageId = body.id;
  const again = await request.post(`http://localhost:8080/v1/apps/${appId}/messages`, {
    headers: { Authorization: `Bearer ${apiKey}`, "Idempotency-Key": "e2e-order-1" },
    data: { event_type: "invoice.paid", payload: { currency: "INR", amount: 4999, invoice_id: "inv_e2e" } },
  });
  expect(again.status()).toBe(200);
  expect(again.headers()["idempotent-replayed"]).toBe("true");

  await page.goto("/messages");
  await page.getByRole("button", { name: new RegExp(`Open message invoice.paid ${messageId}`) }).or(page.getByLabel(new RegExp(messageId))).first().click();
  await expect(page.getByRole("heading", { name: "invoice.paid" })).toBeVisible();
  await expect(async () => {
    await page.reload();
    await expect(page.getByText("Succeeded").first()).toBeVisible({ timeout: 2000 });
  }).toPass({ timeout: 20_000 });
  await page.getByRole("button", { name: /Attempt 1: Success/ }).click();
  await expect(page.getByRole("dialog").getByRole("paragraph").filter({ hasText: "webhook-signature" })).toBeVisible();
  await page.keyboard.press("Escape");

  const stats = await (await request.get("http://localhost:9000/stats")).json();
  expect(stats.e2e.verified).toBeGreaterThanOrEqual(1);
  expect(stats.e2e.bad_signature).toBe(0);
});

test("rotate the secret with a 24 h overlap", async () => {
  await page.goto(endpointUrl);
  await page.getByRole("tab", { name: "Secret" }).click();
  await page.getByRole("button", { name: "Rotate secret" }).click();
  await page.getByLabel("Type rotate to confirm").fill("rotate");
  await page.getByRole("button", { name: "Rotate", exact: true }).click();
  await expect(page.getByText(/previous secret is still signing/)).toBeVisible();
});

test("pause and resume the endpoint", async () => {
  await page.getByRole("button", { name: "Pause" }).click();
  await expect(page.getByText("Paused").first()).toBeVisible();
  await page.getByRole("button", { name: "Resume" }).click();
  await expect(page.getByRole("button", { name: "Pause" })).toBeVisible();
});

test("replay succeeded deliveries", async () => {
  await page.getByRole("tab", { name: "Replay" }).click();
  await page.getByLabel("succeeded").check();
  await page.getByLabel("dead").uncheck();
  await expect(page.getByText(/1\s*tasks will be re-queued/)).toBeVisible();
  await page.getByRole("button", { name: /Replay 1 tasks/ }).click();
  await expect(page.getByText("completed")).toBeVisible({ timeout: 20_000 });
});

test("keyboard: g m goes to messages, ? opens the shortcut sheet", async () => {
  await page.goto("/");
  await page.keyboard.press("g");
  await page.keyboard.press("m");
  await expect(page.getByRole("heading", { name: "Messages" })).toBeVisible();
  await page.keyboard.press("?");
  await expect(page.getByRole("dialog", { name: "Keyboard shortcuts" })).toBeVisible();
  await page.keyboard.press("Escape");
});

test("command palette: Ctrl+K jumps to a page, an application and a message id", async () => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.keyboard.press("Control+k");
  const input = page.getByPlaceholder("Jump to a page, application or message ID…");
  await expect(input, `page errors: ${errors.join(" | ")}`).toBeVisible({ timeout: 5000 });
  await expect(input).toBeVisible();
  await input.fill("Event types");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("heading", { name: "Event types" })).toBeVisible();

  await page.keyboard.press("Control+k");
  await input.fill("Acme");
  await page.getByRole("option", { name: "Acme Corp" }).click();
  await expect(page.getByRole("heading", { name: "Acme Corp" })).toBeVisible();

  await page.keyboard.press("Control+k");
  await input.fill(messageId);
  await page.getByRole("option", { name: `Open message ${messageId}` }).click();
  await expect(page.getByRole("heading", { name: "invoice.paid" })).toBeVisible();
});

test("export messages as CSV (owner, current filters)", async () => {
  await page.goto("/messages");
  await page.getByRole("button", { name: "Export" }).click();
  const [dl] = await Promise.all([page.waitForEvent("download"), page.getByRole("menuitem", { name: "CSV" }).click()]);
  expect(dl.suggestedFilename()).toMatch(/^hookline-messages-.*\.csv$/);
  const fs = await import("node:fs");
  const text = fs.readFileSync((await dl.path())!, "utf8");
  const lines = text.trim().split("\n");
  expect(lines[0]).toBe("id,application_id,event_type,created_at,payload");
  expect(lines.length).toBeGreaterThanOrEqual(2);
  expect(text).toContain(messageId);
});

test("analytics ranks endpoints and links to them", async () => {
  await page.goto("/analytics");
  await expect(page.getByRole("heading", { name: "Analytics" })).toBeVisible();
  const row = page.getByRole("row", { name: `Open endpoint ${receiverUrl}` });
  await expect(row).toBeVisible();
  await expect(row.getByText("100%")).toBeVisible();
  await expect(page.getByText("No incidents: no breaker has tripped and no endpoint was disabled.")).toBeVisible();
  await row.click();
  await expect(page.getByRole("tab", { name: "Overview" })).toBeVisible();
});

test("loading states: skeletons show while the API is slow", async () => {
  await page.route("**/v1/overview", async (route) => {
    await new Promise((r) => setTimeout(r, 1500));
    await route.continue();
  });
  await page.goto("/");
  await expect(page.locator(".skeleton").first()).toBeVisible();
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect(page.locator(".skeleton")).toHaveCount(0, { timeout: 10_000 });
  await page.unroute("**/v1/overview");
});

test("dark theme: toggle persists and every route passes axe in dark mode", async () => {
  test.setTimeout(180_000);
  await page.goto("/");
  await page.getByRole("button", { name: "Switch to dark theme" }).click();
  await expect(page.locator("html")).toHaveClass(/dark/);
  await page.reload(); // persisted in localStorage, applied before first paint
  await expect(page.locator("html")).toHaveClass(/dark/);
  const failures: string[] = [];
  for (const r of routes()) {
    await page.goto(r.path);
    await page.waitForLoadState("networkidle");
    await expect(page.locator("main h1").first()).toBeVisible();
    await page.screenshot({ path: `e2e/screenshots/dark-${r.name}-1440.png`, fullPage: true });
    const axe = new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21aa"]);
    if (r.name === "docs") axe.include("header").include("nav[aria-label=Primary]");
    for (const v of (await axe.analyze()).violations) failures.push(`dark ${r.name}: ${v.id} (${v.impact}) x${v.nodes.length}: ${v.nodes[0]?.target.join(" ")}`);
  }
  await page.getByRole("button", { name: "Switch to light theme" }).click();
  expect(failures, failures.join("\n")).toEqual([]);
});

const routes = () => [
  { name: "overview", path: "/" },
  { name: "apps", path: "/apps" },
  { name: "app-detail", path: new URL(appUrl).pathname },
  { name: "endpoint-detail", path: new URL(endpointUrl).pathname },
  { name: "messages", path: "/messages" },
  { name: "analytics", path: "/analytics" },
  { name: "message-detail", path: `/messages/${messageId}` },
  { name: "event-types", path: "/event-types" },
  { name: "api-keys", path: "/settings/api-keys" },
  { name: "members", path: "/settings/members" },
  { name: "audit-log", path: "/settings/audit-log" },
  { name: "system", path: "/system" },
  { name: "docs", path: "/docs" },
];

test("accessibility (axe, WCAG 2 A/AA) and responsive screenshots on every route", async () => {
  test.setTimeout(240_000);
  const failures: string[] = [];
  for (const r of routes()) {
    for (const width of [1440, 768, 390]) {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 900 });
      await page.goto(r.path);
      await page.waitForLoadState("networkidle");
      await expect(page.locator("main h1").first()).toBeVisible();
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      if (overflow > 1) failures.push(`${r.name}@${width}: horizontal page overflow ${overflow}px`);
      await page.screenshot({ path: `e2e/screenshots/${r.name}-${width}.png`, fullPage: true });
      if (width === 1440 || width === 390) {
        // Scalar renders a third-party document; audit our shell only on /docs.
        const axe = new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21aa"]);
        if (r.name === "docs") axe.include("header").include("nav[aria-label=Primary]");
        const res = await axe.analyze();
        for (const v of res.violations) failures.push(`${r.name}@${width}: ${v.id} (${v.impact}) x${v.nodes.length}: ${v.nodes[0]?.target.join(" ")}`);
      }
    }
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  expect(failures, failures.join("\n")).toEqual([]);
});

test("login page is accessible and rejects bad credentials", async ({ browser }) => {
  const p = await (await browser.newContext()).newPage();
  await p.goto("/login");
  const res = await new AxeBuilder({ page: p }).withTags(["wcag2a", "wcag2aa"]).analyze();
  expect(res.violations.map((v) => v.id)).toEqual([]);
  await p.getByLabel("Email").fill(email);
  await p.getByLabel("Password").fill("wrong-password!!");
  await p.getByRole("button", { name: "Sign in" }).click();
  await expect(p.getByRole("alert").filter({ hasText: "Email or password is incorrect." })).toBeVisible();
  await p.close();
});
