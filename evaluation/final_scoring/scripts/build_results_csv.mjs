// Builds results.csv: one row per case (its checked, last attempt), from the
// driver output and the database export of the same run. API, honeypage and
// stored scores and statuses are compared.
// Usage: node build_results_csv.mjs results-<RUN>.json db-<RUN>.json [results-<RUN2>-proxy.json db-<RUN2>.json] > results.csv
import { readFileSync } from "node:fs";

const files = process.argv.slice(2);
const csv = (v) => {
  const s = v === null || v === undefined ? "" : typeof v === "object" ? JSON.stringify(v) : String(v);
  return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
};
const round = (v, d = 2) => (typeof v === "number" ? Number(v.toFixed(d)) : "");

const header = ["run", "proxy", "case", "title", "kind", "account", "status", "api_score", "ui_score", "db_status", "db_score",
  "api_matches_db", "ui_matches_api", "base_risk", "multiplicity_bonus", "qualifying_accounts", "effective_count", "final_risk",
  "linked_total", "linked", "reasons", "expectation_met", "failures"];
console.log(header.join(","));

for (let i = 0; i < files.length; i += 2) {
  const driver = JSON.parse(readFileSync(files[i], "utf8"));
  const db = JSON.parse(readFileSync(files[i + 1], "utf8"));
  for (const r of driver.results) {
    const s = r.summary || {};
    const stored = db.redemptions.filter((x) => x.promotion === r.promotion && x.email === r.emails[s.account]).at(-1) || {};
    const linked = Object.entries(s.linked || {}).map(([name, l]) =>
      `${name}:${l.type}/d${l.depth}/[${(l.signals || []).join("+")}]/corr=${l.correlation}/direct=${round(l.direct)}/indirect=${round(l.indirect)}/${l.selected}/${l.previous}=${l.contribution}`).join("; ");
    const failures = (r.checks || []).filter((c) => !c.ok).map((c) => `${c.what}: ${JSON.stringify(c.detail)}`).join("; ");
    const sc = s.scoring || {};
    console.log([driver.run, driver.proxy, r.case, r.title, r.kind, s.account, s.status, s.score, s.uiScore, stored.status, stored.riskScore,
      stored.riskScore === s.score && stored.status === s.status, s.uiScore === s.score,
      round(sc.baseRisk), round(sc.multiplicityBonus), sc.qualifyingAccounts, round(sc.effectiveCount, 3), round(sc.finalRisk),
      s.linkedTotal, linked, (s.reasons || []).join("+"), (r.checks || []).every((c) => c.ok), failures].map(csv).join(","));
  }
}
