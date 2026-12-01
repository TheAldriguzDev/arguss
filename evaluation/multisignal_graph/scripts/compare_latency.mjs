// Compares the graph exploration cost of the same driver scenarios in two
// runs (before and after this change): per attempt, graph queries, graph
// exploration time (server side, elapsedMs) and request latency (CDP).
// Usage: node compare_latency.mjs <before results JSON> <after results JSON>
import { readFileSync } from "node:fs";

function attempts(file) {
  const out = new Map();
  for (const [s, log] of Object.entries(JSON.parse(readFileSync(file, "utf8")))) {
    for (const [attempt, r] of Object.entries(log.redeem || {})) {
      const d = JSON.parse(r.response.body).detection;
      out.set(`${s}|${attempt}`, { queries: d.exploration.queries, graphMs: d.exploration.elapsedMs, emailMs: d.email?.retrieval?.elapsedMs ?? null, latencyMs: r.response.latencyMs });
    }
  }
  return out;
}
const mean = (xs) => { xs = xs.filter((x) => typeof x === "number"); return xs.length ? Math.round(xs.reduce((a, b) => a + b, 0) / xs.length) : "n/a"; };
const [before, after] = process.argv.slice(2).map(attempts);
const rows = [...before.keys()].filter((k) => after.has(k)).map((k) => ({ k, b: before.get(k), a: after.get(k) }));
const changed = rows.filter((r) => r.a.queries !== r.b.queries);
const same = rows.filter((r) => r.a.queries === r.b.queries);
console.log(`matched attempts: ${rows.length}; graph queries changed in ${changed.length}`);
console.log("attempt | queries before -> after | graph ms before -> after | latency ms before -> after");
for (const r of changed) console.log(`${r.k} | ${r.b.queries} -> ${r.a.queries} | ${Math.round(r.b.graphMs)} -> ${Math.round(r.a.graphMs)} | ${r.b.latencyMs ?? "n/a"} -> ${r.a.latencyMs ?? "n/a"}`);
for (const [label, set] of [["changed", changed], ["unchanged", same], ["all", rows]]) {
  console.log(`${label} (${set.length}): mean added graph queries ${(set.reduce((s, r) => s + r.a.queries - r.b.queries, 0) / (set.length || 1)).toFixed(2)}, ` +
    `graph ms ${mean(set.map((r) => r.b.graphMs))} -> ${mean(set.map((r) => r.a.graphMs))}, latency ms ${mean(set.map((r) => r.b.latencyMs))} -> ${mean(set.map((r) => r.a.latencyMs))}`);
}
