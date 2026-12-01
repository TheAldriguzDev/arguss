// Builds results.csv: one row per redemption attempt of a graph correlation
// run. Combines what the browser saw (e2e_graph.mjs JSON: API response,
// latency and the rendered honeypage) with what Supabase stored
// (export_results.sql, read-only), and compares both with the expected
// outcome of each attempt. No dependencies besides Node and psql.
//
// Usage: DATABASE_URL=... node build_results_csv.mjs <e2e-results.json> > results.csv
import { readFileSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const BOTH = "device_cookie_id+local_storage_id";
const DIRECT = "linked_account_previous_redemption";
const INDIRECT = "indirectly_linked_account_previous_redemption";
// C -> A directly and C -> A -> B indirectly, both signals on each step.
const GRAPH = `A:direct:1[${BOTH}];B:indirect:2(C>A>B)`;
const GRAPH_EVIDENCE = `B{C>A[${BOTH}],A>B[${BOTH}]}`;

// Expected [status, score, linked, path evidence, reasons] per attempt,
// from the experiment specification.
const EXPECTED = {
  "A/B#1": ["approved", 0, `A:direct:1[${BOTH}]`, "", ""],
  "A/C#1": ["approved", 50, GRAPH, GRAPH_EVIDENCE, `${INDIRECT}:B:2(C>A>B)`],
  "B/C#1": ["approved", 0, GRAPH, GRAPH_EVIDENCE, ""],
  "C/B#1": ["approved", 0, `A:direct:1[${BOTH}]`, "", ""],
  // A redeems from browser 2: exploration starts from browser 2's
  // identifiers only, where A has no other account yet.
  "C/A#1": ["approved", 0, "", "", ""],
  "C/C#1": ["pending_review", 100, GRAPH, GRAPH_EVIDENCE, `${DIRECT}:A[${BOTH}];${INDIRECT}:B:2(C>A>B)`],
  "D/E#1": ["approved", 0, "", "", ""],
  // E (depth 3, already redeemed) is beyond the maximum depth.
  "D/C#1": ["approved", 0, GRAPH, GRAPH_EVIDENCE, ""],
  "E/A#1": ["approved", 0, "", "", ""],
  "E/B#1": ["approved", 0, "", "", ""],
};

const COLUMNS = [
  "run_id", "scenario", "account", "attempt", "browser",
  "expected_status", "observed_status", "expected_risk_score", "observed_risk_score",
  "expected_linked", "observed_linked", "expected_path_evidence", "observed_path_evidence",
  "expected_reasons", "observed_reasons",
  "observation_ok", "db_ids_match_browser", "scenario_browsers_distinct_ids",
  "http_status", "requests_sent", "request_latency_ms",
  "graph_queries", "graph_identifier_lookups", "graph_exploration_ms", "graph_truncated",
  "ui_banner", "ui_risk_score", "ui_linked", "ui_reasons",
  "api_matches_db", "ui_matches_db", "screenshot", "functional_result",
  "redemption_id", "account_id", "device_cookie_id", "local_storage_id", "created_at",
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

const csv = (v) => (/[",\n]/.test(String(v)) ? `"${String(v).replace(/"/g, '""')}"` : String(v));

// Reads the persisted redemptions of the run from Supabase (read-only).
function persisted(run) {
  if (!process.env.DATABASE_URL) throw new Error("DATABASE_URL is not set");
  const sql = join(dirname(fileURLToPath(import.meta.url)), "export_results.sql");
  const out = execFileSync("psql", [process.env.DATABASE_URL, "-X", "-q", "--csv", "-v", `run=${run}`, "-f", sql], { encoding: "utf8" });
  return parseCsv(out);
}

// Synthetic email graph-<s>-<letter>-<run>@argus.test -> letter.
const letter = (email) => String(email).split("@")[0].split("-")[2]?.toUpperCase() ?? "?";
const CHIP = { "Device cookie": "device_cookie_id", "Local storage": "local_storage_id" };
const byDepth = (a, b) => a.depth - b.depth || a.letter.localeCompare(b.letter);

// Formats linked accounts, path evidence and reasons like export_results.sql.
function format(linked, reasons) {
  const sorted = [...linked].sort(byDepth);
  return {
    linked: sorted.map((l) => `${l.letter}:${l.type}:${l.depth}` + (l.type === "indirect" ? `(${l.path})` : `[${l.signals}]`)).join(";"),
    evidence: sorted.filter((l) => l.type === "indirect").map((l) => `${l.letter}{${l.steps}}`).join(";"),
    reasons: reasons.map((r) => r.code + (r.letter ? `:${r.letter}` : "") + (r.path ? `:${r.depth}(${r.path})` : r.signals ? `[${r.signals}]` : "")).join(";"),
  };
}

// The API's detection details in the export format. The current account
// (first of every path) is the redeeming one.
function apiDetection(body, self) {
  const d = body?.detection;
  if (!d) return null;
  const names = Object.fromEntries(d.potentialLinkedAccounts.map((a) => [a.accountId, letter(a.email)]));
  const name = (id, path) => (id === path[0] ? self : names[id] ?? "?");
  const linked = d.potentialLinkedAccounts.map((a) => ({
    letter: letter(a.email), type: a.correlationType, depth: a.depth, signals: a.matchingSignals.join("+"),
    path: a.path.map((id) => name(id, a.path)).join(">"),
    steps: (a.pathEvidence || []).map((s) => `${name(s.fromAccountId, a.path)}>${name(s.toAccountId, a.path)}[${s.matchingSignals.join("+")}]`).join(","),
  }));
  const reasons = d.reasons.map((r) => ({
    code: r.code, letter: r.matchedAccountId ? names[r.matchedAccountId] : null, depth: r.depth,
    signals: r.matchingSignals?.join("+"), path: r.path?.map((id) => name(id, r.path)).join(">"),
  }));
  return { score: d.riskScore, ...format(linked, reasons) };
}

// The honeypage rendering in the export format.
function uiDetection(ui, self) {
  if (!ui?.detectionShown) return null;
  const name = (text) => (text === "This account" ? self : letter(text));
  const path = (text) => (text ? text.split(" → ").map(name).join(">") : "");
  const linked = ui.linked.map((a) => {
    const [type, depth] = a.correlation.toLowerCase().split(" · depth ");
    return {
      letter: letter(a.email), type, depth: Number(depth), signals: a.signals.map((c) => CHIP[c] ?? c).join("+"),
      path: path(a.path), steps: a.steps.map((s) => `${path(s.edge)}[${s.signals.map((c) => CHIP[c] ?? c).join("+")}]`).join(","),
    };
  });
  const reasons = ui.reasons.map((r) => ({
    code: r.code, letter: r.matched ? letter(r.matched.email) : null,
    // A path of N accounts has depth N - 1.
    depth: r.path ? r.path.split(" → ").length - 1 : undefined,
    signals: r.signals.length ? r.signals.map((c) => CHIP[c] ?? c).join("+") : undefined, path: r.path ? path(r.path) : undefined,
  }));
  return { score: ui.riskScore, ...format(linked, reasons) };
}

const same = (x, row) => !!x && x.score === Number(row.risk_score) && x.linked === row.linked &&
  x.evidence === row.path_evidence && x.reasons === row.reasons;

// True when no two browsers of the scenario share a cookie or local storage ID.
function distinctBrowsers(log) {
  const byBrowser = {};
  for (const i of log.ids) byBrowser[i.browser] = i;
  const values = Object.values(byBrowser);
  return new Set(values.map((i) => i.device)).size === values.length && new Set(values.map((i) => i.local)).size === values.length;
}

const e2e = JSON.parse(readFileSync(process.argv[2], "utf8"));
const run = Object.values(e2e)[0].run;

console.log(COLUMNS.join(","));
for (const row of persisted(run)) {
  const key = `${row.scenario}/${row.account}#${row.attempt}`;
  const [expStatus, expScore, expLinked, expEvidence, expReasons] = EXPECTED[key] ?? ["", "", "", "", ""];
  const log = e2e[row.scenario];
  const seen = log.redeem[`${row.account}#${row.attempt}`] ?? {};
  const body = seen.response?.body ? JSON.parse(seen.response.body) : null;
  const ids = log.ids.filter((i) => i.account === row.account && i.browser === seen.browser).at(-1) ?? {};
  const exploration = body?.detection?.exploration ?? {};
  const api = apiDetection(body, row.account);
  const ui = uiDetection(seen.ui, row.account);

  const functional = row.status === expStatus && Number(row.risk_score) === expScore && row.linked === expLinked &&
    row.path_evidence === expEvidence && row.reasons === expReasons;

  const values = {
    run_id: run, scenario: row.scenario, account: row.account, attempt: row.attempt, browser: seen.browser ?? "",
    expected_status: expStatus, observed_status: row.status, expected_risk_score: expScore, observed_risk_score: row.risk_score,
    expected_linked: expLinked, observed_linked: row.linked, expected_path_evidence: expEvidence, observed_path_evidence: row.path_evidence,
    expected_reasons: expReasons, observed_reasons: row.reasons,
    observation_ok: row.observation_ok === "t",
    db_ids_match_browser: row.device_cookie_id === ids.device && row.local_storage_id === ids.local,
    scenario_browsers_distinct_ids: distinctBrowsers(log),
    http_status: seen.response?.status ?? "", requests_sent: seen.requests ?? "", request_latency_ms: seen.response?.latencyMs ?? "",
    graph_queries: exploration.queries ?? "", graph_identifier_lookups: exploration.identifierLookups ?? "",
    graph_exploration_ms: exploration.elapsedMs ?? "", graph_truncated: exploration.truncated ?? "",
    ui_banner: seen.ui?.bannerTitle ?? "", ui_risk_score: ui?.score ?? "", ui_linked: ui?.linked ?? "", ui_reasons: ui?.reasons ?? "",
    api_matches_db: same(api, row), ui_matches_db: same(ui, row),
    screenshot: seen.ui?.screenshot?.file ?? "", functional_result: functional ? "pass" : "fail",
    redemption_id: row.redemption_id, account_id: row.account_id,
    device_cookie_id: row.device_cookie_id, local_storage_id: row.local_storage_id, created_at: row.created_at,
  };
  console.log(COLUMNS.map((c) => csv(values[c])).join(","));
}
