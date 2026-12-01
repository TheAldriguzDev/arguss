// Joins the driver output (API response + rendered honeypage) with the
// read-only database export into one CSV row per redemption attempt.
// Usage: node build_results_csv.mjs results-<RUN>.json db-<RUN>.json > results.csv
import { readFileSync } from "node:fs";

const [resultsFile, dbFile] = process.argv.slice(2);
const results = JSON.parse(readFileSync(resultsFile, "utf8"));
const db = JSON.parse(readFileSync(dbFile, "utf8"));
const stored = new Map();
for (const a of db.accounts) for (const r of a.redemptions) stored.set(r.id, r);

const csv = (v) => {
  const s = v === null || v === undefined ? "" : String(v);
  return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
};
const header = ["run", "scenario", "title", "attempt", "account", "final_attempt", "expected_status", "expected_score",
  "api_status", "api_score", "db_status", "db_score", "ui_score", "api_matches_db", "ui_matches_db", "requests",
  "linked", "reasons", "graph_queries", "identifier_lookups", "canonical_email_lookups", "graph_ms", "email_ms",
  "latency_ms", "scenario_executed", "expectation_met", "failures"];
console.log(header.join(","));

for (const [s, log] of Object.entries(results)) {
  const accountOf = Object.fromEntries(Object.entries(log.emails || {}).map(([k, v]) => [v, k]));
  for (const [attempt, r] of Object.entries(log.redeem || {})) {
    const api = JSON.parse(r.response.body);
    const d = api.detection;
    const row = stored.get(api.redemptionId);
    const final = log.check?.finalAttempt === attempt;
    const linked = d.potentialLinkedAccounts.map((a) =>
      `${accountOf[a.email] ?? "?"}:${a.correlationType}/d${a.depth}/corr${a.correlationScore}/${a.previousRedemptionStatus}x${a.statusWeight}=${a.riskContribution}`).join(" ");
    const reasons = d.reasons.map((x) => `${x.matchedAccountId ? (accountOf[d.potentialLinkedAccounts.find((a) => a.accountId === x.matchedAccountId)?.email] ?? "?") + ":" : ""}${x.code}`).join(" ");
    console.log([
      log.run, s, log.title, attempt, attempt.split("#")[0], final,
      final ? log.expect.status : "", final ? log.expect.score : "",
      api.status, d.riskScore, row?.status, row?.riskScore, r.ui.riskScore,
      row?.status === api.status && row?.riskScore === d.riskScore,
      r.ui.riskScore === d.riskScore && r.ui.linked.length === d.potentialLinkedAccounts.length,
      r.requests, linked, reasons,
      d.exploration.queries, d.exploration.identifierLookups, d.exploration.canonicalEmailLookups,
      d.exploration.elapsedMs, d.email.retrieval.elapsedMs, r.response.latencyMs,
      log.ok, final ? log.check.pass : "", final ? log.check.failures.join("; ") : "",
    ].map(csv).join(","));
  }
}
