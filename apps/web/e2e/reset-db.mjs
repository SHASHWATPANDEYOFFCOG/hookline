// Resets the dedicated e2e database (never the dev database) before a run. The api's
// `migrate` subcommand then recreates the schema when Playwright starts it.
import { execFileSync } from "node:child_process";

const url = process.env.E2E_DATABASE_URL ?? "postgres://hookline:hookline@localhost:5432/hookline_e2e?sslmode=disable";
if (!/\/hookline_e2e(\?|$)/.test(url) && !process.env.E2E_ALLOW_ANY_DB) {
  console.error(`refusing to reset ${url}: the e2e reset only runs against a database named hookline_e2e`);
  process.exit(1);
}
const psql = process.env.HOOKLINE_PSQL ?? "psql";
execFileSync(psql, [url, "-v", "ON_ERROR_STOP=1", "-qc", "DROP SCHEMA public CASCADE; CREATE SCHEMA public;"], { stdio: "inherit" });
console.log("e2e database reset");
