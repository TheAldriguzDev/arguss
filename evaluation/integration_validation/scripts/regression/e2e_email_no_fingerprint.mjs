// COPY of evaluation/email_correlation/scripts/e2e_email.mjs for the integration validation regression, with ONE change:
// Chrome resolves cdn.jsdelivr.net to nothing (--host-resolver-rules), so FingerprintJS cannot
// load and no fingerprint is collected. Isolates the non-fingerprint behaviour of the merged code.
// Everything else (scenarios, helpers, output format) is unchanged.
// End-to-end email correlation scenarios A-Q against the honeypage:
// real Chrome + real frontend + real backend + Supabase.
// Every browser of a scenario is its own fresh Chrome profile (isolated
// cookies and local storage), deleted when the scenario ends.
// Adapted from ../../graph_correlation/scripts/e2e_graph.mjs (same CDP client
// and page helpers); the scenarios and the result reader are new.
//
// Usage: node e2e_email.mjs <outDir> [scenario letters]
// Writes <outDir>/results-<RUN>.json and <outDir>/screenshots/<S>-<ACCOUNT>-<ATTEMPT>.png
//
// WARNING: writes synthetic accounts, observations and redemptions to the
// database the backend is connected to.
import { spawn } from "node:child_process";
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync, existsSync, rmSync } from "node:fs";
import { join } from "node:path";

const CHROME = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const FE = "http://localhost:5173";
const BE = "http://localhost:3000";
const OUT = process.argv[2];
const ONLY = process.argv[3] || "ABCDEFGHIJKLMNOPQ";
const RUN = new Date().toISOString().replace(/[-:T.Z]/g, "").slice(0, 12); // UTC, minute precision
// Random per run and never written to disk.
const PASSWORD = "Pw-" + crypto.randomUUID();
const PROMOTION = "WELCOME20";
const VIEWPORT = { width: 1280, height: 900, deviceScaleFactor: 2 };

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
if (!OUT) throw new Error("usage: node e2e_email.mjs <outDir> [scenarios]");
mkdirSync(join(OUT, "screenshots"), { recursive: true });

// ---------- minimal CDP client (same approach as baseline_v1/scripts/e2e.mjs) ----------
async function launch(name) {
  const profile = mkdtempSync(join(OUT, "profile-"));
  const proc = spawn(CHROME, ["--headless=new", "--remote-debugging-port=0", `--user-data-dir=${profile}`,
    "--no-first-run", "--no-default-browser-check", `--window-size=${VIEWPORT.width},${VIEWPORT.height}`,
    "--hide-scrollbars", "--lang=en-US", "--host-resolver-rules=MAP cdn.jsdelivr.net ~NOTFOUND", "about:blank"], { stdio: "ignore" });
  const portFile = join(profile, "DevToolsActivePort");
  for (let i = 0; i < 100 && !existsSync(portFile); i++) await sleep(100);
  const port = readFileSync(portFile, "utf8").split("\n")[0];
  const pages = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json();
  const ws = new WebSocket(pages.find((p) => p.type === "page").webSocketDebuggerUrl);
  await new Promise((r) => ws.addEventListener("open", r, { once: true }));

  let id = 0;
  const pending = new Map();
  const listeners = [];
  ws.addEventListener("message", (e) => {
    const msg = JSON.parse(e.data);
    if (msg.id && pending.has(msg.id)) {
      const { resolve, reject } = pending.get(msg.id);
      pending.delete(msg.id);
      msg.error ? reject(new Error(msg.error.message)) : resolve(msg.result);
    } else if (msg.method) listeners.forEach((l) => l(msg));
  });
  const send = (method, params = {}) => new Promise((resolve, reject) => {
    const n = ++id;
    pending.set(n, { resolve, reject });
    ws.send(JSON.stringify({ id: n, method, params }));
  });

  // Status, body and latency (CDP monotonic timestamps) of every POST /api/redeem.
  const redeemResponses = [];
  const requests = new Map();
  listeners.push(async (msg) => {
    const { requestId } = msg.params || {};
    if (msg.method === "Network.requestWillBeSent" && msg.params.request.url === BE + "/api/redeem" && msg.params.request.method === "POST") {
      requests.set(requestId, { sent: msg.params.timestamp });
    }
    if (msg.method === "Network.responseReceived" && requests.has(requestId)) {
      requests.get(requestId).status = msg.params.response.status;
    }
    if (msg.method === "Network.loadingFinished" && requests.has(requestId)) {
      const r = requests.get(requestId);
      const latencyMs = Math.round((msg.params.timestamp - r.sent) * 1000);
      try {
        const { body } = await send("Network.getResponseBody", { requestId });
        redeemResponses.push({ status: r.status, body, latencyMs });
      } catch (e) {
        redeemResponses.push({ status: r.status, error: String(e), latencyMs });
      }
    }
  });

  await send("Page.enable");
  await send("Runtime.enable");
  await send("Network.enable");
  await send("Emulation.setDeviceMetricsOverride", { ...VIEWPORT, mobile: false });
  const { product } = await send("Browser.getVersion");

  const close = async () => {
    try { await send("Browser.close"); } catch { proc.kill(); }
    await sleep(300);
    rmSync(profile, { recursive: true, force: true });
  };
  return { name, send, close, redeemResponses, product };
}

// ---------- page helpers ----------
async function evaluate(b, expression) {
  const { result, exceptionDetails } = await b.send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true });
  if (exceptionDetails) throw new Error(exceptionDetails.text + " " + (exceptionDetails.exception?.description || ""));
  return result.value;
}

async function waitFor(b, expression, what, timeout = 20000) {
  const end = Date.now() + timeout;
  while (Date.now() < end) {
    try { const v = await evaluate(b, expression); if (v) return v; } catch { /* navigating */ }
    await sleep(150);
  }
  throw new Error("timeout waiting for " + what);
}

async function open(b, path) {
  await b.send("Page.navigate", { url: FE + path });
  await waitFor(b, `location.pathname === ${JSON.stringify(path)} && document.readyState === "complete"`, "load " + path);
  await waitFor(b, `!!localStorage.getItem("argus-local-id")`, "browser init");
}

// Identifiers currently held by Chrome (the cookie is HttpOnly: read through CDP).
async function identifiers(b) {
  const { cookies } = await b.send("Network.getCookies", { urls: [BE] });
  const device = cookies.find((c) => c.name === "argus-device-id");
  const local = await evaluate(b, `localStorage.getItem("argus-local-id")`);
  return { browser: b.name, device: device?.value ?? null, local };
}

async function signup(b, email) {
  await open(b, "/signup");
  await evaluate(b, `(() => {
    const f = document.querySelector("#signup-form");
    f.firstName.value = "Email"; f.lastName.value = ${JSON.stringify("Synthetic-" + RUN)};
    f.email.value = ${JSON.stringify(email)}; f.password.value = ${JSON.stringify(PASSWORD)};
    f.requestSubmit(); return true; })()`);
  await waitFor(b, `location.pathname === "/honey"`, "signup redirect for " + email);
}

async function login(b, email) {
  await open(b, "/login");
  await evaluate(b, `(() => {
    const f = document.querySelector("#login-form");
    f.email.value = ${JSON.stringify(email)}; f.password.value = ${JSON.stringify(PASSWORD)};
    f.requestSubmit(); return true; })()`);
  await waitFor(b, `location.pathname === "/honey"`, "login redirect for " + email);
}

async function logout(b) {
  await waitFor(b, `document.readyState === "complete" && !!document.querySelector("#logout")`, "logout button");
  await evaluate(b, `document.querySelector("#logout").click(), true`);
  await waitFor(b, `location.pathname === "/"`, "logout redirect");
}

// Everything the honeypage shows about the outcome, read from the DOM.
const READ_RESULT = `(() => {
  const m = document.querySelector("#redeem-message");
  const details = document.querySelector("#detection");
  const text = (n) => n ? n.textContent.trim() : null;
  const account = (cell) => cell ? { email: text(cell.querySelector("div")), id: cell.querySelector(".mono")?.title ?? null } : null;
  return {
    bannerKind: m.className.replace("banner", "").trim(),
    bannerTitle: text(m.querySelector("strong")),
    bannerText: text(m.querySelector("p")),
    detectionShown: !details.hidden,
    riskScore: details.hidden ? null : Number(document.querySelector("#risk-score").firstChild.textContent),
    riskLevel: text(document.querySelector("#risk-level")),
    linkedEmpty: text(document.querySelector("#linked .empty")),
    truncationNote: text(document.querySelector("#linked .note")),
    linked: [...document.querySelectorAll("#linked tr")].slice(1).map((tr) => ({
      ...account(tr.querySelector(".account")),
      correlation: text(tr.querySelector(".correlation")),
      strength: text(tr.querySelector(".strength")),
      families: [...tr.querySelectorAll(".family")].map(text),
      emailEvidence: text([...tr.querySelectorAll(".evidence")].find((e) => text(e.querySelector(".family")) === "Email")),
      signals: tr.dataset.correlation === "indirect" ? [] : [...tr.querySelectorAll(".chip")].map(text),
      path: text(tr.querySelector(".path-line")),
      steps: [...tr.querySelectorAll(".path-step")].map((s) => ({ edge: s.title, signals: [...s.querySelectorAll(".chip")].map(text) })),
      promotion: text(tr.querySelector(".badge")),
    })),
    reasonsEmpty: text(document.querySelector("#reasons .empty")),
    reasons: [...document.querySelectorAll("#reasons li.reason")].map((li) => ({
      label: text(li.querySelector(".badge")),
      code: text(li.querySelector(".chips .mono")),
      description: text(li.querySelector(":scope > p")),
      matched: account(li.querySelector("dd .account")),
      signals: [...li.querySelectorAll("dl .chip")].map(text),
      path: text(li.querySelector("dd.path-line")),
      facts: [...li.querySelectorAll("dt")].map((dt) => [text(dt), text(dt.nextElementSibling)]),
    })),
    email: {
      flag: text(document.querySelector("#email .badge")),
      facts: [...document.querySelectorAll("#email dt")].map((dt) => [text(dt), text(dt.nextElementSibling)]),
      summary: text(document.querySelector("#email .note")) ?? text(document.querySelector("#email .empty")),
    },
  };
})()`;

// Clicks Redeem (twice: the page must send a single request), waits for the
// final banner, reads the rendered result and screenshots it.
async function redeem(b, name) {
  const code = JSON.stringify(PROMOTION);
  await waitFor(b, `[...document.querySelectorAll("#promotions li")].some(li => li.querySelector(".promo-code").textContent === ${code})`, "promotion list");
  const before = b.redeemResponses.length;
  await evaluate(b, `(() => { const li = [...document.querySelectorAll("#promotions li")].find(l => l.querySelector(".promo-code").textContent === ${code});
    const btn = li.querySelector("button"); btn.click(); btn.click(); return true; })()`);
  await waitFor(b, `(() => { const m = document.querySelector("#redeem-message");
    return /\\b(ok|warn|bad)\\b/.test(m.className) && !document.querySelector("#promotions button").disabled; })()`, "redeem result");
  await sleep(900); // smooth scroll and late responses
  const ui = await evaluate(b, READ_RESULT);
  const responses = b.redeemResponses.slice(before);
  ui.screenshot = await screenshot(b, name);
  return { browser: b.name, ui, requests: responses.length, response: responses[0] };
}

// Screenshot of the whole "Redemption result" section (variable height).
async function screenshot(b, name) {
  const box = await evaluate(b, `(() => { const r = document.querySelector("#result").getBoundingClientRect();
    return { top: r.top + scrollY, height: r.height }; })()`);
  const y = Math.max(0, Math.round(box.top) - 24);
  const height = Math.round(box.height) + 48;
  const { data } = await b.send("Page.captureScreenshot", { format: "png", captureBeyondViewport: true,
    clip: { x: 0, y, width: VIEWPORT.width, height, scale: 1 } });
  const file = `screenshots/${name}.png`;
  writeFileSync(join(OUT, file), Buffer.from(data, "base64"));
  return { file, height };
}


// ---------- synthetic emails ----------
// A random 8-letter tag per scenario keeps every run's addresses unique and
// unrelated to earlier records, while the two accounts of a pair share it
// (they model one person). Tags have no digits, so they never add numbers.
// 8 letters keep two runs of the same scenario (shared base name, different
// tags) below the 0.8 fuzzy threshold; 5 letters did not (see README).
const tagOf = () => Array.from(crypto.getRandomValues(new Uint8Array(8)), (b) => "abcdefghijklmnopqrstuvwxyz"[b % 26]).join("");

// Expected outcome of the final attempt of each scenario (from the
// specification and the documented heuristics), compared in the CSV.
// evidence is an email signal the email-matched account must have ("none":
// no email-linked account at all).
const scenarios = {
  // Pairs: account A (browser 1) signs up and redeems; account B (browser 2,
  // different identifiers, no shared account) signs up and redeems.
  A: pair((t) => [`mar.co${t}@gmail.com`, `marco${t}@gmail.com`], { status: "pending_review", score: 95, evidence: "canonical_email_match" }),
  B: pair((t) => [`marco${t}+first@gmail.com`, `marco${t}+second@gmail.com`], { status: "pending_review", score: 95, evidence: "canonical_email_match" }),
  C: pair((t) => [`marco${t}@gmail.com`, `marco${t}@googlemail.com`], { status: "pending_review", score: 95, evidence: "canonical_email_match" }),
  D: pair((t) => [`marco.rossi${t}+1@outlook.com`, `marco.rossi${t}+2@outlook.com`], { status: "pending_review", score: 95, evidence: "canonical_email_match" }),
  E: pair((t) => [`marcorossi${t}69@gmail.com`, `marcorossi${t}69@outlook.com`], { status: "approved", score: 65, evidence: "email_handle_match" }),
  F: pair((t) => [`marco.rossi${t}1969@gmail.com`, `marco.rossi${t}69@outlook.com`], { status: "approved", score: 60, evidence: "email_numeric_match" }),
  G: pair((t) => [`marco.rossi${t}@gmail.com`, `rossi${t}.marco@yahoo.com`], { status: "approved", score: 50, evidence: "email_token_match" }),
  H: pair((t) => [`${t}marcorossi@gmail.com`, `${t}marcorossii@outlook.com`], { status: "approved", score: 45, evidence: "email_handle_similarity" }),
  I: pair((t) => [`giulia.verdi${t}@gmail.com`, `tommaso.neri${tagOf()}@outlook.com`], { status: "approved", score: 0, evidence: "none" }),
  // J: one account with a disposable provider: flag only.
  J: single((t) => `marco${t}@mailinator.com`, { status: "approved", score: 0, evidence: "none", disposable: true }),
  // K: the same generic handle at two (synthetic, unique) domains.
  K: pair((t) => [`info@${t}-shop.test`, `info@${t}-store.test`], { status: "approved", score: 0, evidence: "none" }),
  // L: canonical match, but A never redeems: link recorded, no risk.
  L: pair((t) => [`luca.bruni${t}@gmail.com`, `lucabruni${t}+promo@gmail.com`], { status: "approved", score: 0, evidence: "canonical_email_match" }, false),
  M: { browsers: 1, run: sameAccountBrowserAndEmail, expect: { status: "pending_review", score: 100, evidence: "canonical_email_match" } },
  N: { browsers: 2, run: differentAccounts, expect: { status: "approved", score: 65, evidence: "email_handle_match" } },
  O: { browsers: 2, run: graphAndEmail, expect: { status: "approved", score: 65, evidence: "email_handle_match" } },
  // P: two unrelated people with similar common names. The shared run tag
  // (needed to avoid matching earlier runs) raises their similarity from
  // 0.818 (names alone) to 0.895.
  P: pair((t) => [`anna.bianchi.${t}@gmail.com`, `anna.bianco.${t}@outlook.com`], { status: "approved", score: 39, evidence: "email_stem_similarity" }),
  // Q: duplicate redemption by an account with an email match.
  Q: { browsers: 2, run: duplicate, expect: { status: "denied", score: 65, evidence: "email_handle_match" } },
};

// A pair scenario: A redeems (unless aRedeems is false), then B redeems
// from a separate profile.
function pair(emails, expect, aRedeems = true) {
  return {
    browsers: 2, expect,
    async run([b1, b2], log, s) {
      const [a, b] = emails(tagOf());
      log.emails = { A: a, B: b };
      await signup(b1, a); log.ids.push({ account: "A", ...(await identifiers(b1)) });
      if (aRedeems) log.redeem["A#1"] = await redeem(b1, `${s}-A-1`);
      await signup(b2, b); log.ids.push({ account: "B", ...(await identifiers(b2)) });
      log.redeem["B#1"] = await redeem(b2, `${s}-B-1`);
    },
  };
}

// A single-account scenario.
function single(email, expect) {
  return {
    browsers: 1, expect,
    async run([b1], log, s) {
      const a = email(tagOf());
      log.emails = { A: a };
      await signup(b1, a); log.ids.push({ account: "A", ...(await identifiers(b1)) });
      log.redeem["A#1"] = await redeem(b1, `${s}-A-1`);
    },
  };
}

// M: A and B use the same browser and canonically equal emails: one linked
// account carrying both browser and email signals, max(100, 95).
async function sameAccountBrowserAndEmail([b1], log, s) {
  const t = tagOf();
  log.emails = { A: `sara.conti${t}@gmail.com`, B: `saraconti${t}+b@gmail.com` };
  await signup(b1, log.emails.A); log.ids.push({ account: "A", ...(await identifiers(b1)) });
  log.redeem["A#1"] = await redeem(b1, `${s}-A-1`); await logout(b1);
  await signup(b1, log.emails.B); log.ids.push({ account: "B", ...(await identifiers(b1)) });
  log.redeem["B#1"] = await redeem(b1, `${s}-B-1`);
}

// N: C shares browser 1 with X (never redeemed, unrelated email) and has the
// same handle as Y (browser 2, redeemed): two linked accounts, one per family.
async function differentAccounts([b1, b2], log, s) {
  const t = tagOf();
  log.emails = { X: `paolo.ferri${tagOf()}@gmail.com`, Y: `elena${t}marino77@gmail.com`, C: `elena${t}marino77@outlook.com` };
  await signup(b2, log.emails.Y); log.ids.push({ account: "Y", ...(await identifiers(b2)) });
  log.redeem["Y#1"] = await redeem(b2, `${s}-Y-1`);
  await signup(b1, log.emails.X); log.ids.push({ account: "X", ...(await identifiers(b1)) }); await logout(b1);
  await signup(b1, log.emails.C); log.ids.push({ account: "C", ...(await identifiers(b1)) });
  log.redeem["C#1"] = await redeem(b1, `${s}-C-1`);
}

// O: graph C-A-B as in graph scenario A (B redeemed in browser 1), and B's
// email has the same handle as C's: B appears once, indirect with its path,
// plus email evidence; max(50, 65).
async function graphAndEmail([b1, b2], log, s) {
  const t = tagOf();
  log.emails = { A: `marta.galli${tagOf()}@gmail.com`, B: `${t}giorgiolombardi@gmail.com`, C: `${t}giorgio.lombardi@outlook.com` };
  await signup(b1, log.emails.A); log.ids.push({ account: "A", ...(await identifiers(b1)) }); await logout(b1);
  await signup(b1, log.emails.B); log.ids.push({ account: "B", ...(await identifiers(b1)) });
  log.redeem["B#1"] = await redeem(b1, `${s}-B-1`); await logout(b1);
  await login(b2, log.emails.A); log.ids.push({ account: "A", ...(await identifiers(b2)) }); await logout(b2);
  await signup(b2, log.emails.C); log.ids.push({ account: "C", ...(await identifiers(b2)) });
  log.redeem["C#1"] = await redeem(b2, `${s}-C-1`);
}

// Q: a handle match (65, approved), then B redeems a second time: denied by
// the one-per-account rule (which needs an approved first redemption), with
// the email evidence still computed and stored.
async function duplicate([b1, b2], log, s) {
  const t = tagOf();
  log.emails = { A: `niccolo${t}@gmail.com`, B: `niccolo${t}@outlook.com` };
  await signup(b1, log.emails.A); log.ids.push({ account: "A", ...(await identifiers(b1)) });
  log.redeem["A#1"] = await redeem(b1, `${s}-A-1`);
  await signup(b2, log.emails.B); log.ids.push({ account: "B", ...(await identifiers(b2)) });
  log.redeem["B#1"] = await redeem(b2, `${s}-B-1`);
  log.redeem["B#2"] = await redeem(b2, `${s}-B-2`);
}

const results = {};
for (const s of ONLY) {
  const scenario = scenarios[s];
  const browsers = [];
  const log = { run: RUN, startedAt: new Date().toISOString(), expect: scenario.expect, ids: [], redeem: {} };
  try {
    for (let i = 1; i <= scenario.browsers; i++) browsers.push(await launch(`browser${i}`));
    log.browser = browsers[0].product;
    await scenario.run(browsers, log, s);
    log.ok = true;
  } catch (e) { log.ok = false; log.error = String(e.stack || e); }
  finally { for (const b of browsers) await b.close(); }
  results[s] = log;
  console.log(s, log.ok ? "ok" : "FAILED " + log.error);
}
writeFileSync(join(OUT, `results-${RUN}.json`), JSON.stringify(results, null, 2));
console.log("run", RUN);
