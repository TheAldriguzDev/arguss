// End-to-end validation of the redesigned honeypage result (final UI) on the
// essential demo scenarios: real Chrome + real frontend + real backend +
// Supabase. Copied from ../../final_scoring/scripts/e2e_final_scoring.mjs
// (CDP client, page helpers and scenarios unchanged); the DOM reading, the UI
// checks, the screenshots (default view, expanded view, one narrow view) and
// the case list are new. Chrome runs with --no-proxy-server (the macOS
// automatic proxy configuration otherwise stalls every fresh profile 60 s).
//
// Every browser is a fresh profile (isolated cookies and local storage),
// deleted when its scenario ends. All profiles run on ONE physical machine,
// so every fresh profile reports the same FingerprintJS visitor ID and device
// hash: scenarios that isolate another mechanism (persistent identifiers,
// email, graph) block the FingerprintJS CDN by request interception.
//
// Each case redeems its own synthetic promotion (FU-<RUN>-<case>), created
// before and deactivated after the case, so accounts of other cases (all
// sharing this machine's fingerprint) are correlated but add no risk.
//
// Usage: node e2e_final_ui.mjs <outDir> [case prefixes]
// Writes <outDir>/results-<RUN>.json and <outDir>/screenshots/<case>-<ACCOUNT>[-expanded|-narrow].png
//
// WARNING: writes synthetic accounts, observations, promotions and
// redemptions to the database the backend is connected to.
import { spawn, spawnSync } from "node:child_process";
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync, existsSync, rmSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const BROWSERS = { chrome: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" };
const FE = "http://localhost:5173";
const BE = "http://localhost:3000";
const CDN = "https://cdn.jsdelivr.net/";
// Used by the copied interception code only (cdn: "v4"), not by these cases.
const FPJS_5 = "fingerprintjs@5.3.0";
const FPJS_4 = "https://cdn.jsdelivr.net/npm/@fingerprintjs/fingerprintjs@4.6.2/+esm";
const SAFE_PSQL = join(dirname(fileURLToPath(import.meta.url)), "safe_psql.mjs");
const args = process.argv.slice(2);
const PROXY = args.includes("--proxy");
const [OUT, ONLY = ""] = args.filter((a) => a !== "--proxy");
const RUN = new Date().toISOString().replace(/[-:T.Z]/g, "").slice(0, 14); // UTC, second precision (unique promotion codes)
// Random per run and never written to disk.
const PASSWORD = "Pw-" + crypto.randomUUID();
const VIEWPORT = { width: 1280, height: 900, deviceScaleFactor: 1 };
// Screenshots stop after this height (CSS px): same-machine runs link every
// fresh profile by fingerprint, which makes the linked accounts table long.
const MAX_SCREENSHOT_HEIGHT = 2600;
const SLOW_CDN_MS = 20000;

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
if (!OUT) throw new Error("usage: node e2e_final_scoring.mjs <outDir> [cases] [--proxy]");
mkdirSync(join(OUT, "screenshots"), { recursive: true });
let PROMOTION = null; // the current case's promotion code

// ---------- synthetic promotions (sanitized psql, values are generated here) ----------
function psql(sql) {
  const res = spawnSync("node", [SAFE_PSQL, "-q", "-At", "-c", sql], { encoding: "utf8" });
  if (res.status !== 0) throw new Error("safe_psql failed: " + res.stderr);
  return res.stdout.trim();
}
const createPromotion = (code, c) => psql(`insert into promotions (code, description, active) values ('${code}',
  'Final UI validation ${RUN}, case ${c} (synthetic)', true)`);
const deactivatePromotion = (code) => psql(`update promotions set active = false where code = '${code}'`);

// ---------- minimal CDP client ----------
// options: browser (chrome|brave), cdn (real|blocked|slow|fake|v4), fake
// (FingerprintJS result served by the fake module), emulate (simulated
// device), xff (X-Forwarded-For added to backend requests).
async function launch(name, options = {}) {
  const profile = mkdtempSync(join(OUT, "profile-"));
  const proc = spawn(BROWSERS[options.browser || "chrome"], ["--headless=new", "--remote-debugging-port=0", `--user-data-dir=${profile}`,
    // No proxy resolution: on this Mac the system PAC URL (http://wpad/wpad.dat)
    // made the first request of every fresh profile wait 60 s.
    "--no-proxy-server",
    "--no-first-run", "--no-default-browser-check", `--window-size=${VIEWPORT.width},${VIEWPORT.height}`,
    "--hide-scrollbars", "--lang=en-US", "about:blank"], { stdio: "ignore" });
  const portFile = join(profile, "DevToolsActivePort");
  for (let i = 0; i < 150 && !existsSync(portFile); i++) await sleep(100);
  const port = readFileSync(portFile, "utf8").split("\n")[0];
  // The DevTools endpoint may refuse connections for a moment after start.
  let pages = [];
  for (let i = 0; i < 50 && !pages.some((p) => p.type === "page"); i++) {
    try { pages = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json(); } catch { /* not ready */ }
    await sleep(100);
  }
  if (!pages.some((p) => p.type === "page")) { proc.kill(); throw new Error(`${name}: no DevTools page`); }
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

  // Every backend request (path, wall time, fingerprint header sent) and the
  // status, body and latency of every POST /api/redeem.
  const backendRequests = [];
  const redeemResponses = [];
  const requests = new Map();
  listeners.push(async (msg) => {
    const { requestId } = msg.params || {};
    if (msg.method === "Network.requestWillBeSent" && msg.params.request.url.startsWith(BE) && msg.params.request.method !== "OPTIONS") {
      const h = msg.params.request.headers;
      backendRequests.push({ path: new URL(msg.params.request.url).pathname, method: msg.params.request.method,
        wallTimeMs: Math.round(msg.params.wallTime * 1000), fingerprint: h["X-Argus-Fingerprint"] ?? null });
    }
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

  // Request interception: the FingerprintJS CDN and the forwarding header.
  const state = { cdn: options.cdn || "real", fake: options.fake, xff: options.xff, cdnRequests: [] };
  listeners.push(async (msg) => {
    if (msg.method !== "Fetch.requestPaused") return;
    const { requestId, request } = msg.params;
    try {
      if (request.url.startsWith(CDN)) {
        state.cdnRequests.push({ url: request.url, mode: state.cdn, at: Date.now() });
        if (state.cdn === "blocked") return await send("Fetch.failRequest", { requestId, errorReason: "ConnectionRefused" });
        if (state.cdn === "slow") await sleep(SLOW_CDN_MS);
        if (state.cdn === "v4" && request.url.includes(FPJS_5)) return await send("Fetch.continueRequest", { requestId, url: FPJS_4 });
        if (state.cdn === "fake") {
          return await send("Fetch.fulfillRequest", { requestId, responseCode: 200, body: Buffer.from(fakeModule(state.fake)).toString("base64"),
            responseHeaders: [{ name: "Content-Type", value: "text/javascript" }, { name: "Access-Control-Allow-Origin", value: "*" }] });
        }
        return await send("Fetch.continueRequest", { requestId });
      }
      const headers = Object.entries(request.headers).map(([name, value]) => ({ name, value }));
      if (state.xff) headers.push({ name: "X-Forwarded-For", value: state.xff });
      await send("Fetch.continueRequest", { requestId, headers });
    } catch { /* target closed */ }
  });

  await send("Page.enable");
  await send("Runtime.enable");
  await send("Network.enable");
  // No HTTP cache: every page load requests the library, so the CDN
  // interception always applies.
  await send("Network.setCacheDisabled", { cacheDisabled: true });
  await send("Fetch.enable", { patterns: [{ urlPattern: CDN + "*" }, { urlPattern: BE + "/*" }] });
  await send("Emulation.setDeviceMetricsOverride", { ...VIEWPORT, mobile: false, ...(options.emulate?.screen || {}) });
  if (options.emulate) await emulate(send, options.emulate);
  const { product } = await send("Browser.getVersion");

  const close = async () => {
    try { await send("Browser.close"); } catch { proc.kill(); }
    await sleep(400);
    rmSync(profile, { recursive: true, force: true });
  };
  return { name, send, close, redeemResponses, backendRequests, product, state, emulated: options.emulate?.label ?? null };
}

// Simulated device profile (CDP emulation, the physical machine is unchanged).
async function emulate(send, e) {
  if (e.timezone) await send("Emulation.setTimezoneOverride", { timezoneId: e.timezone });
  if (e.hardwareConcurrency) await send("Emulation.setHardwareConcurrencyOverride", { hardwareConcurrency: e.hardwareConcurrency });
  if (e.maxTouchPoints) await send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: e.maxTouchPoints });
  if (e.userAgent) await send("Emulation.setUserAgentOverride", { userAgent: e.userAgent, platform: e.platform, acceptLanguage: e.acceptLanguage });
}

// A FingerprintJS stand-in returning a fixed result (tampered library).
function fakeModule(result) {
  const components = Object.fromEntries(Object.entries(result.components).map(([k, v]) => [k, { value: v, duration: 0 }]));
  const value = JSON.stringify({ visitorId: result.visitorId, version: result.version, components, confidence: { score: 0.4 } });
  return `export async function load() { return { async get() { return ${value}; } }; }\nexport default { load };\n`;
}

// ---------- page helpers ----------
async function evaluate(b, expression) {
  const { result, exceptionDetails } = await b.send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true });
  if (exceptionDetails) throw new Error(exceptionDetails.text + " " + (exceptionDetails.exception?.description || ""));
  return result.value;
}

async function waitFor(b, expression, what, timeout = 30000) {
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

// Identifiers currently held by the browser (the cookie is HttpOnly: read through CDP).
async function identifiers(b) {
  const { cookies } = await b.send("Network.getCookies", { urls: [BE] });
  const device = cookies.find((c) => c.name === "argus-device-id");
  const local = await evaluate(b, `localStorage.getItem("argus-local-id")`);
  return { browser: b.name, device: device?.value ?? null, local };
}

// Deletes the persistent identifiers (all cookies and local storage).
async function clearIdentifiers(b) {
  await b.send("Network.clearBrowserCookies");
  await b.send("Storage.clearDataForOrigin", { origin: FE, storageTypes: "local_storage" });
}

// Submits a form and returns how long the request waited after the submit.
async function submit(b, form, fields, path) {
  const before = b.backendRequests.length;
  const submittedAt = Date.now();
  await evaluate(b, `(() => { const f = document.querySelector(${JSON.stringify(form)});
    ${Object.entries(fields).map(([k, v]) => `f[${JSON.stringify(k)}].value = ${JSON.stringify(v)};`).join(" ")}
    f.requestSubmit(); return true; })()`);
  await waitFor(b, `location.pathname === "/honey"`, `${form} redirect`);
  const sent = b.backendRequests.slice(before).find((r) => r.path === path);
  return { submitToRequestMs: sent ? sent.wallTimeMs - submittedAt : null, fingerprint: summarize(sent?.fingerprint) };
}

async function signup(b, email) {
  await open(b, "/signup");
  return submit(b, "#signup-form", { firstName: "Integration", lastName: "Synthetic-" + RUN, email, password: PASSWORD }, "/auth/signup");
}

async function login(b, email) {
  await open(b, "/login");
  return submit(b, "#login-form", { email, password: PASSWORD }, "/auth/login");
}

async function logout(b) {
  await waitFor(b, `document.readyState === "complete" && !!document.querySelector("#logout")`, "logout button");
  await evaluate(b, `document.querySelector("#logout").click(), true`);
  await waitFor(b, `location.pathname === "/"`, "logout redirect");
}

// The fingerprint header as sent: visitor ID, version and component names.
function summarize(header) {
  if (!header) return null;
  try {
    const fp = JSON.parse(header);
    return { visitorId: fp.visitorId, version: fp.version, components: fp.components };
  } catch { return { raw: header.slice(0, 80) }; }
}

// Everything the redesigned honeypage shows about the outcome, read from the DOM.
const READ_RESULT = `(() => {
  const m = document.querySelector("#redeem-message");
  const details = document.querySelector("#detection");
  const text = (n) => n ? n.textContent.trim() : null;
  const all = (s, root = document) => [...root.querySelectorAll(s)];
  return {
    bannerKind: m.className.replace("banner", "").trim(),
    bannerTitle: text(m.querySelector("strong")),
    bannerText: text(m.querySelector("p")),
    detectionShown: !details.hidden,
    riskScore: details.hidden ? null : Number(document.querySelector("#risk-score").firstChild.textContent),
    riskLevel: details.hidden ? null : text(document.querySelector("#risk-level")),
    primaryReason: text(document.querySelector("#primary-reason strong")),
    primaryText: text(document.querySelector("#primary-reason p")),
    stats: Object.fromEntries(all("#stats .stat").map((s) => [text(s.querySelector("dt")), Number(text(s.querySelector("dd")))])),
    breakdown: Object.fromEntries(all("#breakdown .term").map((t) => [text(t.querySelector(".term-label")), text(t.querySelector(".term-value"))])),
    accounts: all("#linked .account-row").map((r) => ({
      email: text(r.querySelector(".acc-email")), evidence: text(r.querySelector(".acc-evidence")),
      previous: text(r.querySelector(".acc-previous")), contribution: Number(text(r.querySelector(".acc-risk strong"))),
      chain: all(".chain .node", r).map(text), edges: all(".chain .edge", r).map(text) })),
    visibleRows: all("#linked .accounts > .account-row").length,
    openDetails: all("#detection details[open]").length,
    techSections: all("#technical details.tech > summary").map(text),
    warnings: all("#linked .warning").map(text),
    empty: text(document.querySelector("#linked .empty")),
  };
})()`;

// Opens the top correlated account, the score computation and the named
// technical sections (for the expanded screenshot).
const expand = (sections) => `(() => {
  const open = (n) => { if (n) n.open = true; };
  open(document.querySelector("#linked .account-row"));
  open(document.querySelector("#breakdown details.explain"));
  for (const s of document.querySelectorAll("#technical details.tech")) {
    if (${JSON.stringify(sections)}.includes(s.querySelector("summary").textContent)) open(s);
  }
  return true;
})()`;

// Fills the honeypage shipping address (empty fields are left blank).
async function fillAddress(b, address) {
  await evaluate(b, `(() => { const f = document.querySelector("#address");
    ${Object.entries(address).map(([k, v]) => `f[${JSON.stringify(k)}].value = ${JSON.stringify(v)};`).join(" ")} return true; })()`);
}

// Clicks Redeem (twice: the page must send a single request), waits for the
// final banner, reads the rendered result and screenshots it.
async function redeem(b, name, address, shot = {}) {
  const code = JSON.stringify(PROMOTION);
  await waitFor(b, `[...document.querySelectorAll("#promotions li")].some(li => li.querySelector(".promo-code").textContent === ${code})`, "promotion list");
  if (address) await fillAddress(b, address);
  const before = b.redeemResponses.length;
  const beforeRequests = b.backendRequests.length;
  await evaluate(b, `(() => { const li = [...document.querySelectorAll("#promotions li")].find(l => l.querySelector(".promo-code").textContent === ${code});
    const btn = li.querySelector("button"); btn.click(); btn.click(); return true; })()`);
  await waitFor(b, `(() => { const m = document.querySelector("#redeem-message");
    return /\\b(ok|warn|bad)\\b/.test(m.className) && !document.querySelector("#promotions button").disabled; })()`, "redeem result");
  await sleep(900); // smooth scroll and late responses
  const ui = await evaluate(b, READ_RESULT);
  const responses = b.redeemResponses.slice(before);
  const sent = b.backendRequests.slice(beforeRequests).find((r) => r.path === "/api/redeem");
  if (name) {
    ui.screenshot = await screenshot(b, name);
    await evaluate(b, expand(shot.sections || []));
    await sleep(300);
    ui.expandedScreenshot = await screenshot(b, `${name}-expanded`);
    if (shot.sections?.length) ui.technicalScreenshot = await screenshot(b, `${name}-technical`, VIEWPORT.width, "#technical");
    if (shot.narrow) ui.narrowScreenshot = await screenshot(b, `${name}-narrow`, 390);
  }
  return { browser: b.name, ui, requests: responses.length, response: responses[0], fingerprint: summarize(sent?.fingerprint) };
}

// Screenshot of the "Redemption result" section, or of another element (variable height).
async function screenshot(b, name, width = VIEWPORT.width, selector = "#result") {
  if (width !== VIEWPORT.width) {
    await b.send("Emulation.setDeviceMetricsOverride", { ...VIEWPORT, width, mobile: false });
    await sleep(400);
  }
  const box = await evaluate(b, `(() => { const r = document.querySelector(${JSON.stringify(selector)}).getBoundingClientRect();
    return { top: r.top + scrollY, height: r.height }; })()`);
  const y = Math.max(0, Math.round(box.top) - 24);
  const height = Math.min(Math.round(box.height) + 48, MAX_SCREENSHOT_HEIGHT);
  const { data } = await b.send("Page.captureScreenshot", { format: "png", captureBeyondViewport: true,
    clip: { x: 0, y, width, height, scale: 1 } });
  if (width !== VIEWPORT.width) await b.send("Emulation.setDeviceMetricsOverride", { ...VIEWPORT, mobile: false });
  const file = `screenshots/${name}.png`;
  writeFileSync(join(OUT, file), Buffer.from(data, "base64"));
  return { file, height };
}

// How long the honeypage's GET /api/promotions waited after navigation
// start (it waits for the identifiers and, at most 2 s, the fingerprint).
async function promotionsDelay(b) {
  const origin = await evaluate(b, `performance.timeOrigin`);
  for (let i = 0; i < 100; i++) {
    const r = b.backendRequests.find((x) => x.path === "/api/promotions" && x.wallTimeMs >= origin);
    if (r) return Math.round(r.wallTimeMs - origin);
    await sleep(100);
  }
  return null;
}


// ---------- synthetic data ----------
// Random letters keep every account's email unrelated to all others (no
// email evidence between accounts), unless a case derives them on purpose.
const tagOf = (n = 8) => Array.from(crypto.getRandomValues(new Uint8Array(n)), (x) => "abcdefghijklmnopqrstuvwxyz"[x % 26]).join("");
const emailOf = () => `${tagOf(10)}.${tagOf(6)}@example.com`;
// A unique postal code, so no committed address ever matches by chance.
const addressOf = () => ({ street: "Corso Buenos Aires", number: "5", postalCode: "Z" + tagOf(5).toUpperCase(), city: "Milano", country: "IT" });
const BLOCKED = { cdn: "blocked" }; // isolates a mechanism from same-machine fingerprints

// ---------- case runner ----------
const results = [];

// Signs up a named account in a browser.
async function enter(b, log, account, email = emailOf()) {
  log.emails[account] = email;
  const timing = await signup(b, email);
  log.ids.push({ account, ...(await identifiers(b)), cdn: b.state.cdn, fingerprintSent: !!timing.fingerprint, xff: b.state.xff ?? null });
}

// Redeems for a named account and records the outcome; screenshots only
// checked attempts.
async function attempt(b, log, account, { address, shot = false, sections, narrow } = {}) {
  const name = `${log.case}-${account}`;
  const r = await redeem(b, shot ? name : null, address, { sections, narrow });
  let body = null;
  try { body = JSON.parse(r.response?.body || "null"); } catch { /* recorded raw */ }
  log.attempts.push({ account, status: body?.status ?? null, httpStatus: r.response?.status ?? null, requests: r.requests,
    uiScore: r.ui.riskScore, ui: r.ui, detection: body?.detection ?? null });
  return body;
}

// Runs one case with its own promotion and browsers (closed afterwards).
async function runCase(c, title, kind, fn, expect) {
  if (ONLY && !ONLY.split(",").some((p) => c.startsWith(p))) return;
  PROMOTION = `FU-${RUN}-${c}`;
  createPromotion(PROMOTION, c);
  const log = { case: c, title, kind, promotion: PROMOTION, emails: {}, ids: [], attempts: [], browsers: [] };
  const browsers = [];
  const browser = async (name, options = {}) => {
    const b = await launch(`${c}-${name}`, { ...options, xff: PROXY ? options.xff : undefined });
    // Idempotent close: a case may close a browser early.
    const close = b.close;
    let closed = false;
    b.close = async () => { if (!closed) { closed = true; await close(); } };
    browsers.push(b);
    log.browsers.push({ name, product: b.product, cdn: b.state.cdn, xff: b.state.xff ?? null });
    return b;
  };
  const started = Date.now();
  try {
    await fn(browser, log);
  } catch (e) {
    log.error = String(e?.stack || e);
  } finally {
    for (const b of browsers) await b.close();
    deactivatePromotion(PROMOTION);
  }
  log.durationMs = Date.now() - started;
  log.checks = check(log, expect);
  results.push(log);
  const last = log.attempts.at(-1);
  console.log(`${c}: ${last?.status} ${last?.detection?.riskScore} ${log.checks.every((x) => x.ok) ? "OK" : "FAILED " + JSON.stringify(log.checks.filter((x) => !x.ok))}`);
}

// Summarizes the checked attempt: score, scoring and each named linked
// account (signals, correlation breakdown, previous status, contribution).
function summarizeAttempt(log, a) {
  const names = Object.fromEntries(Object.entries(log.emails).map(([k, v]) => [v, k]));
  const d = a.detection;
  const linked = {};
  for (const l of d?.potentialLinkedAccounts || []) {
    const name = names[l.email];
    if (!name) continue;
    linked[name] = { type: l.correlationType, depth: l.depth, signals: l.matchingSignals, correlation: l.correlationScore,
      direct: l.correlation?.directScore, indirect: l.correlation?.indirectScore ?? 0, selected: l.correlation?.selected,
      z: l.correlation?.z, families: (l.correlation?.families || []).filter((f) => f.feature > 0).map((f) => `${f.family}=${f.feature}`),
      path: (l.path || []).map((id) => names[(d.potentialLinkedAccounts.find((x) => x.accountId === id) || {}).email] || (id === l.path[0] ? "self" : id.slice(0, 8))),
      previous: l.previousRedemptionStatus, contribution: l.riskContribution };
  }
  return { account: a.account, status: a.status, score: d?.riskScore ?? null, uiScore: a.uiScore, scoring: d?.scoring ?? null,
    linkedTotal: (d?.potentialLinkedAccounts || []).length, linked, reasons: (d?.reasons || []).map((r) => r.code) };
}

// Compares the checked (last) attempt with the expectation.
function check(log, e) {
  const out = [];
  const add = (what, ok, detail) => out.push({ what, ok: !!ok, detail });
  if (log.error) add("no error", false, log.error.split("\n")[0]);
  const a = log.attempts.at(-1);
  if (!a) return [...out, { what: "attempt", ok: false }];
  const s = summarizeAttempt(log, a);
  log.summary = s;
  add("api = ui score", s.score === s.uiScore, `${s.score} vs ${s.uiScore}`);
  if (e.status) add("status", s.status === e.status, s.status);
  if (e.score !== undefined) add("score", s.score === e.score, s.score);
  if (e.maxScore !== undefined) add("score below", s.score <= e.maxScore, s.score);
  for (const [name, want] of Object.entries(e.linked || {})) {
    const l = s.linked[name];
    if (!l) { add(`${name} linked`, false, "absent"); continue; }
    if (want.signals) add(`${name} signals`, JSON.stringify(l.signals) === JSON.stringify(want.signals), l.signals);
    if (want.correlation !== undefined) add(`${name} correlation`, l.correlation === want.correlation, l.correlation);
    if (want.selected) add(`${name} selected`, l.selected === want.selected, l.selected);
    if (want.indirect !== undefined) add(`${name} indirect`, Math.abs(l.indirect - want.indirect) < 1e-9, l.indirect);
    if (want.path) add(`${name} path`, JSON.stringify(l.path) === JSON.stringify(want.path), l.path);
  }
  for (const name of e.absent || []) add(`${name} not linked`, !s.linked[name], s.linked[name]?.signals);
  if (e.bonus !== undefined) add("bonus", Math.abs((s.scoring?.multiplicityBonus ?? -1) - e.bonus) < 0.05, s.scoring?.multiplicityBonus);
  if (e.qualifying !== undefined) add("qualifying accounts", s.scoring?.qualifyingAccounts === e.qualifying, s.scoring?.qualifyingAccounts);
  return [...out, ...checkUI(a, e)];
}

// Checks the redesigned page against the API response of the same attempt.
const DECISION_TITLES = { approved: "Approved", pending_review: "Pending review", denied: "Denied" };
function checkUI(a, e) {
  const out = [];
  const add = (what, ok, detail) => out.push({ what: `ui: ${what}`, ok: !!ok, detail });
  const ui = a.ui;
  const linked = a.detection?.potentialLinkedAccounts || [];
  const count = (status) => linked.filter((l) => l.previousRedemptionStatus === status).length;
  add("decision banner", ui.bannerTitle === DECISION_TITLES[a.status], ui.bannerTitle);
  add("final risk term", Number(ui.breakdown["Final risk"]) === a.detection?.riskScore, ui.breakdown["Final risk"]);
  add("correlated accounts count", ui.stats["Correlated accounts"] === linked.length, ui.stats);
  add("approved / pending counts", ui.stats["Previously approved"] === count("approved")
    && ui.stats["Previously pending review"] === count("pending_review"), ui.stats);
  add("one row per account", ui.accounts.length === linked.length, ui.accounts.length);
  add("first rows visible", ui.visibleRows === Math.min(10, linked.length), ui.visibleRows);
  add("sorted by contribution", ui.accounts.every((r, i) => i === 0 || ui.accounts[i - 1].contribution >= r.contribution),
    ui.accounts.map((r) => r.contribution).slice(0, 12));
  add("collapsed by default", ui.openDetails === 0, ui.openDetails);
  add("8 technical sections", ui.techSections.length === 8, ui.techSections);
  if (e.primary) add("primary reason", ui.primaryReason === e.primary, ui.primaryReason);
  if (e.chainLength) add("graph chain", ui.accounts[0]?.chain.length === e.chainLength && ui.accounts[0].chain[0] === "This account", ui.accounts[0]?.chain);
  return out;
}

// ---------- cases ----------
// A: persistent storage. A1 redeems; A2 signs up in the same browser after
// logout (real fingerprint: everything matches).
async function persistentStorage(browser, log) {
  const p1 = await browser("p1");
  await enter(p1, log, "A1"); await attempt(p1, log, "A1"); await logout(p1);
  await enter(p1, log, "A2"); await attempt(p1, log, "A2", { shot: true });
}

// A-iso: the same with FingerprintJS blocked: persistent identifiers only.
async function persistentStorageIsolated(browser, log) {
  const p1 = await browser("p1", BLOCKED);
  await enter(p1, log, "A1"); await attempt(p1, log, "A1"); await logout(p1);
  await enter(p1, log, "A2"); await attempt(p1, log, "A2", { shot: true });
}

// B: fingerprinting. B2 in a fresh profile of the same machine (other
// persistent identifiers, same visitor ID and device hash).
async function fingerprinting(browser, log) {
  const p1 = await browser("p1");
  await enter(p1, log, "B1"); await attempt(p1, log, "B1");
  const p2 = await browser("p2");
  await enter(p2, log, "B2"); await attempt(p2, log, "B2", { shot: true });
}

// C: email aliasing. Two isolated profiles, canonically equivalent Gmail
// addresses (dots and a plus suffix), FingerprintJS blocked.
async function emailAliasing(browser, log) {
  const stem = tagOf(10);
  const p1 = await browser("p1", BLOCKED);
  await enter(p1, log, "C1", `${stem.slice(0, 4)}.${stem.slice(4)}@gmail.com`); await attempt(p1, log, "C1");
  const p2 = await browser("p2", BLOCKED);
  await enter(p2, log, "C2", `${stem}+promo@gmail.com`);
  await attempt(p2, log, "C2", { shot: true, sections: ["Email analysis", "Scoring parameters"] });
}

// D: storage-based graph. A uses env1 and env2 (other identifiers); B is
// created in env1 and redeems; C is created in env2 and redeems. Only
// persistent identifiers link them (FingerprintJS blocked, unrelated emails,
// no address, no IP on localhost).
async function storageGraph(browser, log) {
  const env1 = await browser("env1", BLOCKED);
  const env2 = await browser("env2", BLOCKED);
  await enter(env1, log, "A"); await logout(env1);
  await enter(env1, log, "B"); await attempt(env1, log, "B"); await logout(env1);
  await login(env2, log.emails.A); await logout(env2);
  log.ids.push({ account: "A (login env2)", ...(await identifiers(env2)) });
  await enter(env2, log, "C"); await attempt(env2, log, "C", { shot: true, narrow: true });
}

// E: mixed-signal graph. A redeems in p1; B (same browser) has a Gmail
// alias of C and is sent to review; C, in an isolated profile, redeems.
async function mixedGraph(browser, log) {
  const stem = tagOf(10);
  const p1 = await browser("p1", BLOCKED);
  await enter(p1, log, "A"); await attempt(p1, log, "A"); await logout(p1);
  await enter(p1, log, "B", `${stem.slice(0, 3)}.${stem.slice(3)}@gmail.com`); await attempt(p1, log, "B");
  const p3 = await browser("p3", BLOCKED);
  await enter(p3, log, "C", `${stem}+c@gmail.com`); await attempt(p3, log, "C", { shot: true });
}

// F: complementary evidence. The same pair of accounts (X redeemed, Y
// redeems from a fresh profile) with one or more families present.
function complementary({ handle, fingerprint, address }) {
  return async (browser, log) => {
    const stem = tagOf(10);
    const shared = address ? addressOf() : null;
    const options = fingerprint ? {} : BLOCKED;
    const px = await browser("px", options);
    await enter(px, log, "X", handle ? `${stem}69@gmail.com` : emailOf());
    await attempt(px, log, "X", { address: shared || undefined });
    const py = await browser("py", options);
    await enter(py, log, "Y", handle ? `${stem}69@outlook.com` : emailOf());
    await attempt(py, log, "Y", { address: shared || undefined, shot: true });
  };
}

// G: multiplicity. n accounts with Gmail aliases of one address redeem from
// isolated profiles (the first is approved, the next ones are sent to review
// by the earlier ones); then the probe P, another alias, redeems.
function multiplicity(n) {
  return async (browser, log) => {
    const stem = tagOf(10);
    for (let k = 1; k <= n; k++) {
      const p = await browser(`p${k}`, BLOCKED);
      await enter(p, log, `R${k}`, `${stem}+${k}@gmail.com`); await attempt(p, log, `R${k}`);
      await p.close(); // keeps at most two browsers open
    }
    const probe = await browser("probe", BLOCKED);
    await enter(probe, log, "P", `${stem.slice(0, 5)}.${stem.slice(5)}@gmail.com`); await attempt(probe, log, "P", { shot: true });
  };
}

// H: negative cases, two accounts in fresh profiles.
function negative({ fingerprint = false, address = false, fuzzy = false, xff = null }) {
  return async (browser, log) => {
    const stem = tagOf(10);
    const shared = address ? addressOf() : null;
    const options = fingerprint ? {} : BLOCKED;
    const p1 = await browser("p1", { ...options, xff });
    await enter(p1, log, "N1", fuzzy ? `${stem}@gmail.com` : emailOf()); await attempt(p1, log, "N1", { address: shared || undefined });
    const p2 = await browser("p2", { ...options, xff });
    await enter(p2, log, "N2", fuzzy ? `${stem}x@outlook.com` : emailOf()); await attempt(p2, log, "N2", { address: shared || undefined, shot: true });
  };
}

// Dup: the same account redeems the promotion twice (one per account).
async function duplicate(browser, log) {
  const p1 = await browser("p1", BLOCKED);
  await enter(p1, log, "U"); await attempt(p1, log, "U"); await attempt(p1, log, "U", { shot: true });
}

// ---------- run ----------
const H = ["device_cookie_id", "local_storage_id"];
await runCase("H1", "Approved: unrelated accounts", "real, CDN blocked", negative({}),
  { status: "approved", score: 0, absent: ["N1"], primary: "No correlated accounts found" });
await runCase("Fa", "Approved below threshold: email handle only", "real, CDN blocked", complementary({ handle: true }),
  { status: "approved", score: 75, linked: { X: { correlation: 75 } }, primary: "Email-linked account already redeemed" });
await runCase("Dup", "Denied: duplicate redemption", "real, CDN blocked", duplicate,
  { status: "denied", primary: "Duplicate redemption" });
await runCase("Aiso", "Pending review: persistent identifiers", "real, CDN blocked", persistentStorageIsolated,
  { status: "pending_review", score: 98, linked: { A1: { signals: [...H, "http_headers"], correlation: 98 } }, primary: "Linked account already redeemed" });
await runCase("C", "Canonical email (Gmail alias)", "real, two isolated profiles, CDN blocked", emailAliasing,
  { status: "pending_review", score: 95, linked: { C1: { correlation: 95 } }, primary: "Email-linked account already redeemed" });
await runCase("D", "Graph C -> A -> B (persistent identifiers)", "real, two isolated profiles, CDN blocked", storageGraph,
  { status: "pending_review", score: 90, linked: { B: { selected: "indirect", indirect: 90, path: ["self", "A", "B"] } },
    primary: "Indirectly linked account already redeemed", chainLength: 3 });
await runCase("E", "Mixed-signal graph C -email-> B -storage-> A", "real, two isolated profiles, CDN blocked", mixedGraph,
  { status: "pending_review", score: 90, qualifying: 1, linked: { A: { selected: "indirect", indirect: 85.5, path: ["self", "B", "A"] } } });
await runCase("Fc", "Email handle + fingerprint", "real, real fingerprint", complementary({ handle: true, fingerprint: true }),
  { status: "pending_review", score: 99, linked: { X: { correlation: 99 } } });
await runCase("G3", "Multiplicity: 3 previously redeemed accounts", "real, isolated profiles, CDN blocked", multiplicity(3),
  { status: "pending_review", score: 100, bonus: 7.2, qualifying: 2 });

const file = join(OUT, `results-${RUN}.json`);
writeFileSync(file, JSON.stringify({ run: RUN, results }, null, 2));
console.log(`run ${RUN}: ${results.length} cases, ${results.filter((r) => r.checks.every((x) => x.ok)).length} met every expectation -> ${file}`);
