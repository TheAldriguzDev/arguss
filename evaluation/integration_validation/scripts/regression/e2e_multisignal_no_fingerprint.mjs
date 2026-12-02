// COPY of evaluation/multisignal_graph/scripts/e2e_multisignal.mjs for the integration validation regression, with ONE change:
// Chrome resolves cdn.jsdelivr.net to nothing (--host-resolver-rules), so FingerprintJS cannot
// load and no fingerprint is collected. Isolates the non-fingerprint behaviour of the merged code.
// Everything else (scenarios, helpers, output format) is unchanged.
// End-to-end multi-signal graph scenarios A-H against the honeypage:
// real Chrome + real frontend + real backend + Supabase.
// Every browser of a scenario is its own fresh Chrome profile (isolated
// cookies and local storage), deleted when the scenario ends.
// Copied from ../../email_correlation/scripts/e2e_email.mjs (same CDP client
// and page helpers); the result reader is extended and the scenarios are new.
//
// Usage: node e2e_multisignal.mjs <outDir> [scenario letters]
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
const ONLY = process.argv[3] || "ABCDEFGH";
const RUN = new Date().toISOString().replace(/[-:T.Z]/g, "").slice(0, 12); // UTC, minute precision
// Random per run and never written to disk.
const PASSWORD = "Pw-" + crypto.randomUUID();
const PROMOTION = "WELCOME20";
const VIEWPORT = { width: 1280, height: 900, deviceScaleFactor: 2 };

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
if (!OUT) throw new Error("usage: node e2e_multisignal.mjs <outDir> [scenarios]");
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
    f.firstName.value = "Multisignal"; f.lastName.value = ${JSON.stringify("Synthetic-" + RUN)};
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
  const steps = (root) => [...root.querySelectorAll(".path-step")].map((s) => ({
    edge: s.title, signals: [...s.querySelectorAll(".chip")].map(text), text: text(s) }));
  return {
    bannerKind: m.className.replace("banner", "").trim(),
    bannerTitle: text(m.querySelector("strong")),
    bannerText: text(m.querySelector("p")),
    detectionShown: !details.hidden,
    riskScore: details.hidden ? null : Number(document.querySelector("#risk-score").firstChild.textContent),
    riskLevel: text(document.querySelector("#risk-level")),
    linkedEmpty: text(document.querySelector("#linked .empty")),
    truncationNote: text(document.querySelector("#linked > .note")),
    linked: [...document.querySelectorAll("#linked tr")].slice(1).map((tr) => {
      const cells = tr.querySelectorAll("td");
      return {
        ...account(tr.querySelector(".account")),
        correlation: text(tr.querySelector(".correlation")),
        strength: text(cells[1]?.querySelector(".strength")),
        families: [...tr.querySelectorAll(".family")].map(text),
        path: text(tr.querySelector(".path-line")),
        steps: steps(tr),
        indirectStrength: text([...tr.querySelectorAll(".path > .muted")].find((d) => /Indirect strength/.test(d.textContent))),
        previous: text(tr.querySelector(".previous .badge")),
        contribution: text(tr.querySelector(".previous .strength")),
        formula: text(tr.querySelector(".previous .muted")),
      };
    }),
    reasonsEmpty: text(document.querySelector("#reasons .empty")),
    reasons: [...document.querySelectorAll("#reasons li.reason")].map((li) => ({
      label: text(li.querySelector(".badge")),
      code: text(li.querySelector(".chips .mono")),
      description: text(li.querySelector(":scope > p")),
      matched: account(li.querySelector("dd .account")),
      steps: steps(li),
      facts: [...li.querySelectorAll("dt")].map((dt) => [text(dt), text(dt.nextElementSibling)]),
      note: text(li.querySelector(".note")),
    })),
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
// A random 8-letter tag per person keeps every run's addresses unique and
// unrelated to earlier records; two addresses of one person (one mailbox,
// canonically equal) share their tag. Tags have no digits.
const tagOf = () => Array.from(crypto.getRandomValues(new Uint8Array(8)), (b) => "abcdefghijklmnopqrstuvwxyz"[b % 26]).join("");

// Expected outcome of the final attempt of each scenario, compared with the
// API response and the database. linked: account -> [correlation type, depth,
// previous status, risk contribution]; absent: accounts that must not be linked.
const scenarios = {
  A: { title: "Mixed-signal correlation (C -email-> B -browser-> A)", browsers: 2, run: mixedSignal,
    expect: { account: "C", status: "pending_review", score: 86,
      linked: { B: ["email", 1, "pending_review", 86], A: ["indirect", 2, "approved", 86] },
      steps: { A: [["canonical_email_match"], ["device_cookie_id", "local_storage_id"]] }, absent: [] } },
  B: { title: "Strong canonical match with previous pending review only", browsers: 3, run: pendingOnly,
    expect: { account: "C", status: "pending_review", score: 86,
      linked: { B: ["email", 1, "pending_review", 86], Y: ["indirect", 2, "none", 0] }, absent: ["X"] } },
  C: { title: "Strong canonical match without any previous redemption", browsers: 2, run: noRedemption,
    expect: { account: "C", status: "approved", score: 0, linked: { B: ["email", 1, "none", 0] }, absent: [] } },
  D: { title: "Mixed-signal path in the opposite direction (C -browser-> B -email-> A)", browsers: 2, run: oppositeDirection,
    expect: { account: "C", status: "pending_review", score: 86,
      linked: { B: ["direct", 1, "none", 0], A: ["indirect", 2, "approved", 86] },
      steps: { A: [["device_cookie_id", "local_storage_id"], ["canonical_email_match"]] }, absent: [] } },
  E: { title: "Fuzzy email match to an intermediary", browsers: 2, run: fuzzyIntermediary,
    expect: { account: "C", status: "approved", score: 41, linked: { B: ["email", 0, "pending_review", 41] }, absent: ["A"] } },
  F: { title: "Multiple suspicious attempts by the same account", browsers: 2, run: repeatedAttempts,
    expect: { account: "C", status: "pending_review", score: 86,
      linked: { B: ["email", 1, "pending_review", 86], A: ["indirect", 2, "approved", 86] }, absent: [], reasonsFor: { B: 1 } } },
  G: { title: "Unrelated accounts", browsers: 2, run: unrelated,
    expect: { account: "B", status: "approved", score: 0, linked: {}, absent: ["A"] } },
  H: { title: "Duplicate redemption (unchanged policy)", browsers: 1, run: duplicateRedemption,
    expect: { account: "A", status: "denied", score: 0, linked: {}, absent: [] } },
};

// One Gmail mailbox, two canonically equal addresses (dots and "+" tag).
function mailbox(name) {
  const t = tagOf();
  return [`${name}.${t}@gmail.com`, `${name}${t}+alt@gmail.com`];
}

// Records the account's identifiers after signup.
async function enter(b, log, account, email) {
  log.emails[account] = email;
  await signup(b, email);
  log.ids.push({ account, ...(await identifiers(b)) });
}

// A: A redeems (approved); B, same browser as A, is sent to review (100);
// C, isolated browser, has B's canonical email.
async function mixedSignal([p1, p3], log, s) {
  const [b, c] = mailbox("bruno");
  await enter(p1, log, "A", `ada${tagOf()}@outlook.com`);
  log.redeem["A#1"] = await redeem(p1, `${s}-A-1`); await logout(p1);
  await enter(p1, log, "B", b);
  log.redeem["B#1"] = await redeem(p1, `${s}-B-1`);
  await enter(p3, log, "C", c);
  log.redeem["C#1"] = await redeem(p3, `${s}-C-1`);
}

// B: X redeems; Y has X's canonical email and shares a browser with B; B is
// sent to review through B -browser-> Y -email-> X (86); C has B's canonical
// email. From C, X is three hops away (beyond the maximum depth 2): only B's
// pending review adds risk.
async function pendingOnly([p1, p2, p3], log, s) {
  const [x, y] = mailbox("xavier");
  const [b, c] = mailbox("bianca");
  await enter(p1, log, "X", x);
  log.redeem["X#1"] = await redeem(p1, `${s}-X-1`);
  await enter(p2, log, "Y", y); await logout(p2);
  await enter(p2, log, "B", b);
  log.redeem["B#1"] = await redeem(p2, `${s}-B-1`);
  await enter(p3, log, "C", c);
  log.redeem["C#1"] = await redeem(p3, `${s}-C-1`);
}

// C: B never redeems; C has B's canonical email: correlated, no risk.
async function noRedemption([p1, p2], log, s) {
  const [b, c] = mailbox("carla");
  await enter(p1, log, "B", b);
  await enter(p2, log, "C", c);
  log.redeem["C#1"] = await redeem(p2, `${s}-C-1`);
}

// D: A redeems; B has A's canonical email (another browser, never redeems);
// C uses B's browser with an unrelated email.
async function oppositeDirection([p1, p2], log, s) {
  const [a, b] = mailbox("dario");
  await enter(p1, log, "A", a);
  log.redeem["A#1"] = await redeem(p1, `${s}-A-1`);
  await enter(p2, log, "B", b); await logout(p2);
  await enter(p2, log, "C", `cesare${tagOf()}@outlook.com`);
  log.redeem["C#1"] = await redeem(p2, `${s}-C-1`);
}

// E: as A, but C's email is only fuzzy-similar to B's (handle similarity
// 0.947, score 45): pairwise evidence, never a graph edge, so A is not
// reached; B's pending review weighs on that weak evidence (45 x 0.9).
async function fuzzyIntermediary([p1, p3], log, s) {
  const t = tagOf();
  await enter(p1, log, "A", `elio${tagOf()}@outlook.com`);
  log.redeem["A#1"] = await redeem(p1, `${s}-A-1`); await logout(p1);
  await enter(p1, log, "B", `${t}marcorossi@gmail.com`);
  log.redeem["B#1"] = await redeem(p1, `${s}-B-1`);
  await enter(p3, log, "C", `${t}marcorossii@outlook.com`);
  log.redeem["C#1"] = await redeem(p3, `${s}-C-1`);
}

// F: as A, but B attempts three times (each pending review at 100).
async function repeatedAttempts([p1, p3], log, s) {
  const [b, c] = mailbox("fabio");
  await enter(p1, log, "A", `ada${tagOf()}@outlook.com`);
  log.redeem["A#1"] = await redeem(p1, `${s}-A-1`); await logout(p1);
  await enter(p1, log, "B", b);
  for (let i = 1; i <= 3; i++) log.redeem[`B#${i}`] = await redeem(p1, `${s}-B-${i}`);
  await enter(p3, log, "C", c);
  log.redeem["C#1"] = await redeem(p3, `${s}-C-1`);
}

// G: two unrelated accounts in two browsers.
async function unrelated([p1, p2], log, s) {
  await enter(p1, log, "A", `giulia.verdi${tagOf()}@gmail.com`);
  log.redeem["A#1"] = await redeem(p1, `${s}-A-1`);
  await enter(p2, log, "B", `tommaso.neri${tagOf()}@outlook.com`);
  log.redeem["B#1"] = await redeem(p2, `${s}-B-1`);
}

// H: the same account redeems twice: denied by the one-per-account rule.
async function duplicateRedemption([p1], log, s) {
  await enter(p1, log, "A", `hugo${tagOf()}@outlook.com`);
  log.redeem["A#1"] = await redeem(p1, `${s}-A-1`);
  log.redeem["A#2"] = await redeem(p1, `${s}-A-2`);
}

// Compares the final attempt with the expectations (API response).
function check(log, expect) {
  const attempts = Object.keys(log.redeem).filter((k) => k.startsWith(expect.account + "#"));
  const final = log.redeem[attempts[attempts.length - 1]];
  const body = JSON.parse(final.response.body);
  const d = body.detection;
  const accountOf = Object.fromEntries(Object.entries(log.emails).map(([k, v]) => [v, k]));
  const linked = Object.fromEntries(d.potentialLinkedAccounts.map((a) => [accountOf[a.email] ?? a.email, a]));
  const failures = [];
  if (body.status !== expect.status) failures.push(`status ${body.status} != ${expect.status}`);
  if (d.riskScore !== expect.score) failures.push(`score ${d.riskScore} != ${expect.score}`);
  for (const [name, [type, depth, previous, contribution]] of Object.entries(expect.linked)) {
    const a = linked[name];
    if (!a) { failures.push(`${name} not linked`); continue; }
    const got = [a.correlationType, a.depth, a.previousRedemptionStatus, a.riskContribution];
    if (JSON.stringify(got) !== JSON.stringify([type, depth, previous, contribution])) failures.push(`${name} ${JSON.stringify(got)}`);
  }
  for (const [name, steps] of Object.entries(expect.steps || {})) {
    const got = (linked[name]?.pathEvidence || []).map((st) => st.matchingSignals);
    if (JSON.stringify(got) !== JSON.stringify(steps)) failures.push(`${name} steps ${JSON.stringify(got)}`);
  }
  for (const name of expect.absent) if (linked[name]) failures.push(`${name} unexpectedly linked`);
  for (const [name, n] of Object.entries(expect.reasonsFor || {})) {
    const id = linked[name]?.accountId;
    const got = d.reasons.filter((r) => r.matchedAccountId === id).length;
    if (got !== n) failures.push(`${got} reasons for ${name}`);
  }
  // The honeypage shows the API outcome; one request per double click.
  for (const [k, r] of Object.entries(log.redeem)) {
    const api = JSON.parse(r.response.body);
    if (r.requests !== 1) failures.push(`${k}: ${r.requests} requests`);
    if (r.ui.riskScore !== api.detection.riskScore) failures.push(`${k}: UI score ${r.ui.riskScore} != API ${api.detection.riskScore}`);
    if (r.ui.linked.length !== api.detection.potentialLinkedAccounts.length) failures.push(`${k}: UI linked rows differ`);
  }
  return { pass: failures.length === 0, failures, finalAttempt: `${expect.account}#${attempts.length}`, observedStatus: body.status, observedScore: d.riskScore };
}

const results = {};
for (const s of ONLY) {
  const scenario = scenarios[s];
  const browsers = [];
  const log = { run: RUN, title: scenario.title, startedAt: new Date().toISOString(), expect: scenario.expect, emails: {}, ids: [], redeem: {} };
  try {
    for (let i = 1; i <= scenario.browsers; i++) browsers.push(await launch(`browser${i}`));
    log.browser = browsers[0].product;
    await scenario.run(browsers, log, s);
    log.ok = true;
    log.check = check(log, scenario.expect);
  } catch (e) { log.ok = false; log.error = String(e.stack || e); }
  finally { for (const b of browsers) await b.close(); }
  results[s] = log;
  console.log(s, log.ok ? (log.check.pass ? "PASS" : "MISMATCH " + log.check.failures.join("; ")) : "FAILED " + log.error);
}
writeFileSync(join(OUT, `results-${RUN}.json`), JSON.stringify(results, null, 2));
console.log("run", RUN);
