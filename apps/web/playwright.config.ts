import { defineConfig, devices } from "@playwright/test";
import path from "node:path";

// The e2e suite runs the REAL stack: Go api, worker, janitor and chaos-receiver against a
// fresh PostgreSQL database, plus `next start`. Nothing is mocked. In CI the same suite runs
// against `docker compose up` (set E2E_EXTERNAL=1 to skip starting servers here).
const bin = (name: string) => path.join(__dirname, "..", "..", "bin", process.platform === "win32" ? `${name}.exe` : name);
const dbURL = process.env.E2E_DATABASE_URL ?? "postgres://hookline:hookline@localhost:5432/hookline_e2e?sslmode=disable";
const goEnv = {
  HOOKLINE_ENV: "development",
  DATABASE_URL: dbURL,
  REDIS_URL: process.env.E2E_REDIS_URL ?? "",
  JWT_SIGNING_KEY: "ZTJlLWp3dC1zaWduaW5nLWtleS0zMi1ieXRlcy1sb25nIQ==",
  MASTER_ENCRYPTION_KEY: "ZTJlLW1hc3Rlci1lbmNyeXB0aW9uLWtleS0zMmJ5dGU=",
  ALLOW_HTTP_ENDPOINTS: "true",
  SSRF_ALLOW_PRIVATE: "true",
  RETRY_BASE: "1s",
  RETRY_CAP: "5s",
  RETRY_MAX_ATTEMPTS: "3",
  JANITOR_INTERVAL: "1s",
  API_KEY_RATE_PER_SEC: "100",
  API_KEY_BURST: "200",
};

export default defineConfig({
  testDir: "./e2e",
  timeout: 60_000,
  expect: { timeout: 15_000 },
  fullyParallel: false,
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  reporter: [["list"], ["html", { open: "never" }]],
  use: { baseURL: "http://localhost:3000", trace: "retain-on-failure", screenshot: "only-on-failure" },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
  webServer: process.env.E2E_EXTERNAL
    ? undefined
    : [
        { command: `"${bin("chaos-receiver")}"`, url: "http://localhost:9000/healthz", env: { CHAOS_ADDR: ":9000" }, reuseExistingServer: false },
        { command: `"${bin("api")}" migrate && "${bin("api")}"`, url: "http://localhost:8080/readyz", env: { ...goEnv, HTTP_ADDR: ":8080", METRICS_ADDR: ":9190" }, reuseExistingServer: false },
        { command: `"${bin("worker")}"`, url: "http://localhost:9191/metrics", env: { ...goEnv, METRICS_ADDR: ":9191" }, reuseExistingServer: false },
        { command: `"${bin("janitor")}"`, url: "http://localhost:9192/metrics", env: { ...goEnv, METRICS_ADDR: ":9192" }, reuseExistingServer: false },
        { command: "pnpm start", url: "http://localhost:3000/login", reuseExistingServer: false, timeout: 120_000 },
      ],
});
