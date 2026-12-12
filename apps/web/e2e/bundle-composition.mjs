// Initial (non-async) client JS for a route, grouped by npm package, from `next analyze`.
//   pnpm exec next analyze --output --snapshot base && pnpm exec next analyze export --snapshot base > graph.jsonl
//   node e2e/bundle-composition.mjs graph.jsonl /system
import { readFileSync } from "node:fs";

const [file = "graph.jsonl", route = "/system"] = process.argv.slice(2);
const rows = readFileSync(file, "utf8").split("\n").filter(Boolean).map((l) => JSON.parse(l));
const initial = new Set(rows.filter((x) => x.type === "group" && x.route === route && x.kind !== "async").flatMap((g) => g.outputs));
const by = {};
let total = 0;
for (const p of rows.filter((x) => x.type === "part" && x.route === route && initial.has(x.filename))) {
  const segs = (p.source_path || "").split("/node_modules/");
  const last = segs[segs.length - 1];
  const pkg = segs.length > 1 ? last.split("/").slice(0, last.startsWith("@") ? 2 : 1).join("/") : "(app code)";
  by[pkg] = (by[pkg] || 0) + p.compressed_size;
  total += p.compressed_size;
}
console.log(`${route}: ${Math.round(total / 1024)} KiB initial client JS (compressed)`);
for (const [k, v] of Object.entries(by).sort((a, b) => b[1] - a[1]).slice(0, 12)) console.log(`${String(Math.round(v / 1024)).padStart(5)} KiB  ${k}`);
