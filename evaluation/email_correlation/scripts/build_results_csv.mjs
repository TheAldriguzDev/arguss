// Builds results.csv (one row per redemption attempt) from the browser output
// of e2e_email.mjs and the read-only Supabase export (export_results.sql).
//
// Usage: node build_results_csv.mjs results-<RUN>.json db-<RUN>.json > results.csv
import { readFileSync } from "node:fs";

const [resultsFile, dbFile] = process.argv.slice(2);
if (!resultsFile || !dbFile) throw new Error("usage: node build_results_csv.mjs results-<RUN>.json db-<RUN>.json");
const results = JSON.parse(readFileSync(resultsFile, "utf8"));
const db = JSON.parse(readFileSync(dbFile, "utf8"));

const COLUMNS = [
  "run_id", "scenario", "account", "attempt", "email", "expected_status", "observed_status",
  "expected_risk_score", "observed_risk_score", "expected_email_evidence", "observed_linked", "observed_reasons",
  "is_disposable", "canonical_email", "handle", "normalized_handle", "alphabetic_stem", "alphabetic_tokens",
  "numeric_tokens", "token_key", "email_candidates", "email_linked", "email_truncated", "email_retrieval_ms",
  "graph_queries", "http_status", "requests_sent", "request_latency_ms", "api_matches_db", "ui_matches_db",
  "screenshot", "functional_result", "redemption_id", "account_id", "device_cookie_id", "local_storage_id",
];

// Accounts of the run by email and by ID.
const byEmail = Object.fromEntries(db.accounts.map((a) => [a.email, a]));
const byId = Object.fromEntries(db.accounts.map((a) => [a.id, a]));

// Short signal names for the CSV.
const SHORT = {
  device_cookie_id: "cookie", local_storage_id: "local", canonical_email_match: "canonical",
  email_handle_match: "handle", email_stem_match: "stem", email_token_match: "token",
  email_numeric_match: "numeric", email_handle_similarity: "handle~", email_stem_similarity: "stem~",
};
const short = (signals) => (signals || []).map((s) => SHORT[s] ?? s).join("+");

// Expected outcome of an attempt: the scenario's expectation for its final
// attempt; intermediate attempts are approved with score 0, except Q's first
// attempt by B (handle match, approved at 65).
function expected(s, key, isFinal) {
  if (isFinal) return results[s].expect;
  if (s === "Q" && key === "B#1") return { status: "approved", score: 65, evidence: "email_handle_match" };
  return { status: "approved", score: 0, evidence: "" };
}

// Letter of an account in its scenario (by email), or its short ID.
const letterOf = (s, id) => {
  const email = byId[id]?.email;
  const entry = Object.entries(results[s].emails || {}).find(([, e]) => e === email);
  return entry ? entry[0] : `${String(id).slice(0, 8)}…`;
};

// Linked accounts as LETTER:type:score[signals]{h=..,s=..}.
function linkedText(s, linked) {
  return linked.map((a) => {
    const e = a.emailEvidence;
    const sims = e ? `{h=${e.handleSimilarity ?? "-"},s=${e.stemSimilarity ?? "-"}}` : "";
    return `${letterOf(s, a.accountId)}:${a.correlationType}:${a.correlationScore}[${short(a.matchingSignals)}]${sims}`;
  }).join(";");
}

// Reasons as code:LETTER:score.
function reasonsText(s, reasons) {
  return reasons.map((r) => [r.code, r.matchedAccountId ? letterOf(s, r.matchedAccountId) : null, r.score || null]
    .filter((x) => x !== null).join(":")).join(";");
}

// Comparable summary of an assessment (status excluded for the UI).
const summary = (score, linked, reasons) => JSON.stringify({
  score,
  linked: linked.map((a) => [a.accountId, a.correlationScore]),
  reasons: reasons.map((r) => [r.code, r.matchedAccountId ?? null]),
});

// Does the observed evidence satisfy the expectation? "none": no
// email-linked account; otherwise the account linked by email must carry the
// expected signal.
function evidenceOk(exp, linked) {
  if (exp.evidence === undefined || exp.evidence === "") return true;
  const emailLinked = linked.filter((a) => a.emailEvidence);
  if (exp.evidence === "none") return emailLinked.length === 0;
  return emailLinked.some((a) => a.matchingSignals.includes(exp.evidence));
}

const rows = [];
for (const [s, log] of Object.entries(results)) {
  const keys = Object.keys(log.redeem);
  for (const key of keys) {
    const [who, attempt] = key.split("#");
    const seen = log.redeem[key];
    const account = byEmail[log.emails[who]];
    const exp = expected(s, key, key === keys[keys.length - 1]);
    const body = JSON.parse(seen.response.body);
    const stored = account.redemptions.find((r) => r.id === body.redemptionId);
    const det = body.detection;
    const f = account.features || {};
    const obs = account.observations.find((o) => o.id === stored.observationId);
    const ui = seen.ui;

    const apiMatches = body.status === stored.status &&
      summary(det.riskScore, det.potentialLinkedAccounts, det.reasons) === summary(stored.riskScore, stored.potentialLinkedAccounts, stored.reasons);
    const uiStrengths = ui.linked.map((a) => Number(String(a.strength).match(/\d+/)?.[0]));
    const uiMatches = ui.riskScore === stored.riskScore &&
      JSON.stringify(ui.linked.map((a) => a.id)) === JSON.stringify(stored.potentialLinkedAccounts.map((a) => a.accountId)) &&
      JSON.stringify(uiStrengths) === JSON.stringify(stored.potentialLinkedAccounts.map((a) => a.correlationScore)) &&
      JSON.stringify(ui.reasons.map((r) => r.code)) === JSON.stringify(stored.reasons.map((r) => r.code)) &&
      (ui.email.flag === "Disposable email provider") === Boolean(f.is_disposable);
    const pass = stored.status === exp.status && stored.riskScore === exp.score &&
      evidenceOk(exp, stored.potentialLinkedAccounts) && apiMatches && uiMatches && seen.requests === 1 &&
      (exp.disposable === undefined || exp.disposable === f.is_disposable);

    rows.push({
      run_id: log.run, scenario: s, account: who, attempt, email: account.email,
      expected_status: exp.status, observed_status: stored.status,
      expected_risk_score: exp.score, observed_risk_score: stored.riskScore,
      expected_email_evidence: exp.evidence || "", observed_linked: linkedText(s, stored.potentialLinkedAccounts),
      observed_reasons: reasonsText(s, stored.reasons),
      is_disposable: f.is_disposable, canonical_email: f.canonical_email, handle: f.handle,
      normalized_handle: f.normalized_handle ?? "", alphabetic_stem: f.alphabetic_stem ?? "",
      alphabetic_tokens: (f.alphabetic_tokens || []).join(" "), numeric_tokens: (f.numeric_tokens || []).join(" "),
      token_key: f.token_key ?? "",
      email_candidates: det.email.retrieval.candidates, email_linked: det.email.retrieval.linked,
      email_truncated: det.email.retrieval.truncated, email_retrieval_ms: det.email.retrieval.elapsedMs,
      graph_queries: det.exploration.queries, http_status: seen.response.status, requests_sent: seen.requests,
      request_latency_ms: seen.response.latencyMs, api_matches_db: apiMatches, ui_matches_db: uiMatches,
      screenshot: seen.ui.screenshot.file, functional_result: pass ? "pass" : "FAIL",
      redemption_id: stored.id, account_id: account.id, device_cookie_id: obs?.deviceCookieId, local_storage_id: obs?.localStorageId,
    });
  }
}

const csv = (v) => {
  const text = v === undefined || v === null ? "" : String(v);
  return /[",\n]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text;
};
console.log(COLUMNS.join(","));
for (const row of rows) console.log(COLUMNS.map((c) => csv(row[c])).join(","));
