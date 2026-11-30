// Builds results.csv: one row per redemption attempt of an end-to-end run.
// Combines what the browser saw (e2e.mjs JSON output: API response and the
// detection details rendered by the honeypage) with what Supabase stored
// (export_results.sql, read-only), and compares both with the expected outcome
// of each scenario. No dependencies besides Node and psql.
//
// Usage: DATABASE_URL=... node build_results_csv.mjs <e2e-results.json> > results.csv
import { readFileSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const BOTH = "device_cookie_id+local_storage_id";
const REASON_LINKED = "linked_account_previous_redemption";

// Expected outcome per attempt, from the experiment specification, and the
// ground truth fixed by the scenario design:
// - legitimate: first redemption of the promotion by this person.
// - multi_account_abuse: the same browser user redeems again with a new account.
// - duplicate_redemption: the same account redeems again.
const EXPECTED = {
  "A/A#1": ["legitimate", "approved", 0, "", ""],
  "B/C#1": ["legitimate", "approved", 0, `B/A[${BOTH}];B/B[${BOTH}]`, ""],
  "C/A#1": ["legitimate", "approved", 0, "", ""],
  "C/B#1": ["multi_account_abuse", "pending_review", 100, `C/A[${BOTH}]`, `${REASON_LINKED}:C/A[${BOTH}]`],
  "D/A#1": ["legitimate", "approved", 0, "", ""],
  "D/B#1": ["multi_account_abuse", "pending_review", 80, "D/A[local_storage_id]", `${REASON_LINKED}:D/A[local_storage_id]`],
  "E/A#1": ["legitimate", "approved", 0, "", ""],
  "E/B#1": ["multi_account_abuse", "pending_review", 80, "E/A[device_cookie_id]", `${REASON_LINKED}:E/A[device_cookie_id]`],
  "F/A#1": ["legitimate", "approved", 0, "", ""],
  // Expected by design: V1 cannot link browsers whose identifiers were both deleted.
  "F/B#1": ["multi_account_abuse", "approved", 0, "", ""],
  "G/A#1": ["legitimate", "approved", 0, "", ""],
  "G/A#2": ["duplicate_redemption", "denied", 0, "", "duplicate_redemption"],
};

const COLUMNS = [
  "run_id", "scenario", "account", "attempt", "ground_truth",
  "expected_status", "observed_status", "expected_risk_score", "observed_risk_score",
  "expected_linked", "observed_linked", "expected_reasons", "observed_reasons",
  "identifiers_deleted", "device_id_vs_account_a", "local_id_vs_account_a", "db_ids_match_browser", "observation_ok",
  "http_status", "response_fields", "requests_sent",
  "ui_banner", "ui_message", "ui_risk_score", "ui_linked", "ui_reasons", "ui_badges_consistent",
  "api_matches_db", "ui_matches_db", "screenshot",
  "functional_result", "detection_result",
  "redemption_id", "observation_id", "account_id", "device_cookie_id", "local_storage_id", "created_at",
];

// Parses CSV produced by psql --csv (quoted fields, no embedded newlines).
function parseCsv(text) {
  const rows = text.trim().split("\n").map((line) => {
    const fields = [];
    let field = "", quoted = false;
    for (let i = 0; i < line.length; i++) {
      const ch = line[i];
      if (quoted && ch === '"' && line[i + 1] === '"') { field += '"'; i++; }
      else if (ch === '"') quoted = !quoted;
      else if (ch === "," && !quoted) { fields.push(field); field = ""; }
      else field += ch;
    }
    fields.push(field);
    return fields;
  });
  const [header, ...data] = rows;
  return data.map((r) => Object.fromEntries(header.map((h, i) => [h, r[i]])));
}

// Quotes a value for CSV output.
const csv = (v) => (/[",\n]/.test(String(v)) ? `"${String(v).replace(/"/g, '""')}"` : String(v));

// Reads the persisted redemptions of the run from Supabase (read-only).
function persisted(run) {
  if (!process.env.DATABASE_URL) throw new Error("DATABASE_URL is not set");
  const sql = join(dirname(fileURLToPath(import.meta.url)), "export_results.sql");
  const out = execFileSync("psql", [process.env.DATABASE_URL, "-X", "-q", "--csv", "-v", `run=${run}`, "-f", sql], { encoding: "utf8" });
  return parseCsv(out);
}

// Indexes the browser-side redeem results by redemption ID.
function browserRedeems(e2e) {
  const byId = {};
  for (const [scenario, log] of Object.entries(e2e)) {
    for (const r of Object.values(log.redeem)) {
      const body = JSON.parse(r.response.body);
      byId[body.redemptionId] = { scenario, ...r, body };
    }
  }
  return byId;
}

// Synthetic email e2e-<s>-<account>-<run>@argus.test -> label "S/ACCOUNT".
const label = (email) => {
  const [, s, who] = String(email).split("@")[0].split("-");
  return s && who ? `${s.toUpperCase()}/${who.toUpperCase()}` : `?${email}`;
};
// Signal chips rendered by the honeypage -> signal codes.
const CHIP = { "Device cookie": "device_cookie_id", "Local storage": "local_storage_id" };
const signals = (list, map = (x) => x) => (list || []).map(map).join("+");
const linkedText = (items) => items.map((l) => `${l.label}[${l.signals}]`).sort().join(";");
const reasonsText = (items) => items.map((r) => r.label ? `${r.code}:${r.label}[${r.signals}]` : r.code).join(";");

// Linked accounts and reasons of the API response, in the export format.
function apiDetection(body) {
  const d = body?.detection;
  if (!d) return null;
  const emails = Object.fromEntries(d.potentialLinkedAccounts.map((a) => [a.accountId, a.email]));
  return {
    score: d.riskScore,
    linked: linkedText(d.potentialLinkedAccounts.map((a) => ({ label: label(a.email), signals: signals(a.matchingSignals) }))),
    reasons: reasonsText(d.reasons.map((r) => ({ code: r.code, label: r.matchedAccountId ? label(emails[r.matchedAccountId]) : null, signals: signals(r.matchingSignals) }))),
  };
}

// Linked accounts and reasons as rendered by the honeypage, in the export format.
function uiDetection(ui) {
  if (!ui?.detectionShown) return null;
  return {
    score: ui.riskScore,
    linked: linkedText(ui.linked.map((a) => ({ label: label(a.email), signals: signals(a.signals, (c) => CHIP[c] ?? c) }))),
    reasons: reasonsText(ui.reasons.map((r) => ({ code: r.code, label: r.matched ? label(r.matched.email) : null, signals: signals(r.signals, (c) => CHIP[c] ?? c) }))),
    // "Already redeemed" badge exactly on the linked accounts named by a reason.
    badgesConsistent: ui.linked.every((a) => (a.promotion === "Already redeemed") === ui.reasons.some((r) => r.matched?.id === a.id)),
  };
}

const sameDetection = (x, row) => !!x && x.score === Number(row.risk_score) && x.linked === row.linked && x.reasons === row.reasons;
const deletedText = (d) => (d?.deviceCookie && d?.localStorage ? "both" : d?.deviceCookie ? "device_cookie" : d?.localStorage ? "local_storage" : "none");

// Compares an identifier with the one account A had in the same scenario.
const compare = (value, reference) => (!reference ? "n/a" : value === reference ? "same" : "changed");

// Classifies the decision against the ground truth.
function detectionResult(truth, status) {
  const flagged = status !== "approved";
  if (truth === "legitimate") return flagged ? "false_positive" : "true_negative";
  if (truth === "multi_account_abuse") return flagged ? "true_positive" : "false_negative";
  return status === "denied" ? "blocked_by_duplicate_policy" : "duplicate_not_blocked";
}

const e2e = JSON.parse(readFileSync(process.argv[2], "utf8"));
const run = Object.values(e2e)[0].run;
const browser = browserRedeems(e2e);

console.log(COLUMNS.join(","));
for (const row of persisted(run)) {
  const key = `${row.account}#${row.attempt}`;
  const [truth, expStatus, expScore, expLinked, expReasons] = EXPECTED[key] ?? ["unknown", "", "", "", ""];
  const seen = browser[row.redemption_id] ?? {};
  const log = e2e[row.scenario];
  const letter = row.account.split("/")[1];
  const idsAtSignup = log.ids[letter] ?? {};
  const accountA = log.ids.A ?? {};
  const isAccountA = letter === "A";

  const functional = row.status === expStatus && Number(row.risk_score) === expScore &&
    row.linked === expLinked && row.reasons === expReasons;

  const api = apiDetection(seen.body);
  const ui = uiDetection(seen.ui);

  const values = {
    run_id: run, scenario: row.scenario, account: row.account, attempt: row.attempt, ground_truth: truth,
    expected_status: expStatus, observed_status: row.status,
    expected_risk_score: expScore, observed_risk_score: row.risk_score,
    expected_linked: expLinked, observed_linked: row.linked,
    expected_reasons: expReasons, observed_reasons: row.reasons,
    // Deletion happens after account A, before account B signs up.
    identifiers_deleted: isAccountA ? "none" : deletedText(log.deleted),
    device_id_vs_account_a: isAccountA ? "n/a" : compare(row.device_cookie_id, accountA.device),
    local_id_vs_account_a: isAccountA ? "n/a" : compare(row.local_storage_id, accountA.local),
    db_ids_match_browser: row.device_cookie_id === idsAtSignup.device && row.local_storage_id === idsAtSignup.local,
    observation_ok: row.observation_ok === "t",
    http_status: seen.response?.status ?? "",
    response_fields: seen.body ? Object.keys(seen.body).sort().join("|") : "",
    requests_sent: seen.requests ?? "",
    ui_banner: seen.ui?.bannerTitle ?? "",
    ui_message: seen.ui?.bannerText ?? "",
    ui_risk_score: ui?.score ?? "",
    ui_linked: ui?.linked ?? "",
    ui_reasons: ui?.reasons ?? "",
    ui_badges_consistent: ui?.badgesConsistent ?? "",
    api_matches_db: sameDetection(api, row),
    ui_matches_db: sameDetection(ui, row),
    screenshot: seen.ui?.screenshot?.file ?? "",
    functional_result: functional ? "pass" : "fail",
    detection_result: detectionResult(truth, row.status),
    redemption_id: row.redemption_id, observation_id: row.observation_id, account_id: row.account_id,
    device_cookie_id: row.device_cookie_id, local_storage_id: row.local_storage_id, created_at: row.created_at,
  };
  console.log(COLUMNS.map((c) => csv(values[c])).join(","));
}
