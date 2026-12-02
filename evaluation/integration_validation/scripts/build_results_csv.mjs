// Joins the driver output with the database export into one CSV row per
// redemption attempt (stdout). Accounts of the scenario are named (A1, B2...);
// accounts of other scenarios linked through this machine's shared
// fingerprint are counted in other_linked.
// Usage: node build_results_csv.mjs <results.json> <db.json> [<results.json> <db.json> ...]
import { readFileSync } from "node:fs";

const files = process.argv.slice(2);
if (files.length < 2 || files.length % 2) throw new Error("usage: build_results_csv.mjs <results.json> <db.json> ...");

const columns = ["run", "proxy", "scenario", "title", "kind", "attempt", "account", "browser", "simulated_device", "cdn", "x_forwarded_for",
  "signup_wait_ms", "promotions_delay_ms", "fp_sent_visitor", "fp_sent_version", "fp_sent_components",
  "db_visitor", "db_version", "db_device_hash", "db_components", "db_ip", "db_user_agent", "db_address_normalized",
  "http_status", "api_status", "api_score", "db_status", "db_score", "ui_score", "api_matches_db", "ui_matches_db", "requests",
  "linked", "other_linked", "retrieval_rows", "retrieval_truncated", "graph_queries", "graph_ms", "latency_ms",
  "checked", "expectation_met", "failures"];

const csv = (v) => {
  const s = v === null || v === undefined ? "" : String(v);
  return /[",\n]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s;
};
const short = (s, n = 8) => (s ? String(s).slice(0, n) : "");

console.log(columns.join(","));
for (let i = 0; i < files.length; i += 2) {
  const results = JSON.parse(readFileSync(files[i], "utf8"));
  const db = JSON.parse(readFileSync(files[i + 1], "utf8"));
  for (const [s, log] of Object.entries(results.scenarios)) {
    const names = Object.fromEntries(Object.entries(log.accountIds || {}).map(([name, id]) => [id, name]));
    const checked = new Set((log.expect || []).map((e) => e.account));
    for (const [attempt, r] of Object.entries(log.redeem)) {
      const account = attempt.split("#")[0];
      const accountId = log.accountIds?.[account];
      const entered = log.ids.find((x) => x.account === account);
      const browser = log.browsers.find((b) => b.name === r.browser) || {};
      let api = null;
      try { api = JSON.parse(r.response.body); } catch { /* no body */ }
      const stored = db.redemptions.find((x) => api?.redemptionId && x.id === api.redemptionId);
      const o = stored && db.observations.find((x) => x.id === stored.observationId);
      const linked = api?.detection?.potentialLinkedAccounts || [];
      const own = linked.filter((l) => names[l.accountId]);
      const isLast = Object.keys(log.redeem).filter((k) => k.startsWith(account + "#")).pop() === attempt;
      const failures = isLast && checked.has(account) ? (log.failures || []).filter((f) => f.startsWith(account + ":")) : null;
      const row = {
        run: results.run, proxy: results.proxy, scenario: s, title: log.title, kind: log.kind, attempt, account,
        browser: browser.product, simulated_device: browser.emulated || "", cdn: browser.cdn, x_forwarded_for: browser.xff || "",
        signup_wait_ms: entered?.signup.submitToRequestMs, promotions_delay_ms: entered?.promotionsDelayMs,
        fp_sent_visitor: short(r.fingerprint?.visitorId), fp_sent_version: r.fingerprint?.version ?? "",
        fp_sent_components: r.fingerprint?.components ? Object.keys(r.fingerprint.components).length : "",
        db_visitor: short(o?.fingerprintId), db_version: o?.fingerprintVersion ?? "", db_device_hash: short(o?.deviceHash),
        db_components: o?.fingerprintComponents ? Object.keys(o.fingerprintComponents).length : 0,
        db_ip: o?.ipAddress ?? "", db_user_agent: o ? o.userAgent !== null : "",
        db_address_normalized: o?.normalizedAddress ? Object.values(o.normalizedAddress).join(" | ") : "",
        http_status: r.response?.status, api_status: api?.status ?? "", api_score: api?.detection?.riskScore ?? "",
        db_status: stored?.status ?? "", db_score: stored?.riskScore ?? "", ui_score: r.ui.riskScore ?? "",
        api_matches_db: stored ? stored.status === api.status && stored.riskScore === api.detection.riskScore : "",
        ui_matches_db: stored ? r.ui.riskScore === stored.riskScore : "", requests: r.requests,
        linked: own.map((l) => `${names[l.accountId]}:${l.matchingSignals.join("+")}/corr${l.correlationScore}/${l.previousRedemptionStatus}=${l.riskContribution}`).join(" "),
        other_linked: linked.length - own.length,
        retrieval_rows: api?.detection?.observations?.rows ?? "", retrieval_truncated: (api?.detection?.observations?.truncated || []).join("+"),
        graph_queries: api?.detection?.exploration?.queries ?? "", graph_ms: api?.detection?.exploration?.elapsedMs ?? "",
        latency_ms: r.response?.latencyMs,
        checked: failures !== null, expectation_met: failures === null ? "" : failures.length === 0, failures: (failures || []).join("; "),
      };
      console.log(columns.map((c) => csv(row[c])).join(","));
    }
  }
}
