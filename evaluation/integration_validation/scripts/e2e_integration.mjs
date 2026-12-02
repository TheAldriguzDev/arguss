// End-to-end validation of the fingerprinting integration, scenarios A-M:
// real Chrome (and Brave for C) + real frontend + real backend + Supabase.
// Every browser is its own fresh profile (isolated cookies and local storage),
// deleted when the scenario ends. All profiles run on ONE physical machine:
// different "devices" are simulated with CDP emulation, and tampered,
// slow or unavailable FingerprintJS libraries with CDP request interception.
// Copied from ../../multisignal_graph/scripts/e2e_multisignal.mjs (same CDP
// client and page helpers); interception, emulation and scenarios are new.
//
// Each scenario redeems its own synthetic promotion (created before and
// deactivated after the scenario through safe_psql.mjs), so the accounts of
// one scenario add no promotion risk to another: they all share this
// machine's fingerprint.
//
// Usage: node e2e_integration.mjs <outDir> [scenario letters] [--proxy]
//   --proxy: the backend runs with TRUSTED_PROXIES=127.0.0.1/32,::1/128 and
//   every request carries the X-Forwarded-For header of its scenario.
// Writes <outDir>/results-<RUN>.json and <outDir>/screenshots/<S>-<ACCOUNT>-<N>.png
//
// WARNING: writes synthetic accounts, observations, promotions and
// redemptions to the database the backend is connected to.
import { spawn, spawnSync } from "node:child_process";
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync, existsSync, rmSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const BROWSERS = {
  chrome: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  brave: "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
};
const FE = "http://localhost:5173";
const BE = "http://localhost:3000";
const CDN = "https://cdn.jsdelivr.net/";
// The pinned library, and a real older release. The 4.6.2 dist/fp.esm.js
// imports the bare specifier "tslib", which browsers cannot resolve: the
// jsDelivr "+esm" build bundles it (its own imports are not redirected).
const FPJS_5 = "fingerprintjs@5.3.0";
const FPJS_4 = "https://cdn.jsdelivr.net/npm/@fingerprintjs/fingerprintjs@4.6.2/+esm";
const SAFE_PSQL = join(dirname(fileURLToPath(import.meta.url)), "safe_psql.mjs");
const args = process.argv.slice(2);
const PROXY = args.includes("--proxy");
const [OUT, ONLY = "ABCDEFGHIJKLM"] = args.filter((a) => a !== "--proxy");
const RUN = new Date().toISOString().replace(/[-:T.Z]/g, "").slice(0, 12); // UTC, minute precision
// Random per run and never written to disk.
const PASSWORD = "Pw-" + crypto.randomUUID();
const VIEWPORT = { width: 1280, height: 900, deviceScaleFactor: 2 };
// Longer than the frontend's 2 s fingerprint timeout.
const SLOW_CDN_MS = 20000;
// Logins of scenario M: more than the 100-row fingerprint retrieval limit.
const M_LOGINS = 105;

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
if (!OUT) throw new Error("usage: node e2e_integration.mjs <outDir> [scenarios] [--proxy]");
mkdirSync(join(OUT, "screenshots"), { recursive: true });
let PROMOTION = null; // the current scenario's promotion code

// ---------- synthetic promotions (sanitized psql, values are generated here) ----------
function psql(sql) {
  const res = spawnSync("node", [SAFE_PSQL, "-q", "-At", "-c", sql], { encoding: "utf8" });
  if (res.status !== 0) throw new Error("safe_psql failed: " + res.stderr);
  return res.stdout.trim();
}
const createPromotion = (code, s) => psql(`insert into promotions (code, description, active) values ('${code}',
  'Integration validation ${RUN}, scenario ${s} (synthetic)', true)`);
const deactivatePromotion = (code) => psql(`update promotions set active = false where code = '${code}'`);

// ---------- minimal CDP client ----------
// options: browser (chrome|brave), cdn (real|blocked|slow|fake|v4), fake
// (FingerprintJS result served by the fake module), emulate (simulated
// device), xff (X-Forwarded-For added to backend requests).
async function launch(name, options = {}) {
  const profile = mkdtempSync(join(OUT, "profile-"));
  const proc = spawn(BROWSERS[options.browser || "chrome"], ["--headless=new", "--remote-debugging-port=0", `--user-data-dir=${profile}`,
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

// Everything the honeypage shows about the outcome, read from the DOM.
const READ_RESULT = `(() => {
  const m = document.querySelector("#redeem-message");
  const details = document.querySelector("#detection");
  const text = (n) => n ? n.textContent.trim() : null;
  return {
    bannerKind: m.className.replace("banner", "").trim(),
    bannerTitle: text(m.querySelector("strong")),
    bannerText: text(m.querySelector("p")),
    detectionShown: !details.hidden,
    riskScore: details.hidden ? null : Number(document.querySelector("#risk-score").firstChild.textContent),
    linkedRows: [...document.querySelectorAll("#linked tr")].slice(1).length,
    linkedEmpty: text(document.querySelector("#linked .empty")),
    notes: [...document.querySelectorAll("#linked > .note")].map(text),
    chips: [...document.querySelectorAll("#linked tr")].slice(1).map((tr) => [...tr.querySelectorAll(".chip")].map(text)),
  };
})()`;

// Fills the honeypage shipping address (empty fields are left blank).
async function fillAddress(b, address) {
  await evaluate(b, `(() => { const f = document.querySelector("#address");
    ${Object.entries(address).map(([k, v]) => `f[${JSON.stringify(k)}].value = ${JSON.stringify(v)};`).join(" ")} return true; })()`);
}

// Clicks Redeem (twice: the page must send a single request), waits for the
// final banner, reads the rendered result and screenshots it.
async function redeem(b, name, address) {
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
  ui.screenshot = await screenshot(b, name);
  return { browser: b.name, ui, requests: responses.length, response: responses[0], fingerprint: summarize(sent?.fingerprint) };
}

// Screenshot of the whole "Redemption result" section (variable height).
async function screenshot(b, name) {
  const box = await evaluate(b, `(() => { const r = document.querySelector("#result").getBoundingClientRect();
    return { top: r.top + scrollY, height: r.height }; })()`);
  const y = Math.max(0, Math.round(box.top) - 24);
  const height = Math.round(box.height) + 48;
  const { data } = await b.send("Page.captureScreenshot", { format: "png", captureBeyondViewport: true,
    clip: { x: 0, y, width: VIEWPORT.width, height, scale: 1 } });
  const file = `screenshots/${name}${PROXY ? "-proxy" : ""}.png`;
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
// email evidence between accounts).
const tagOf = (n = 8) => Array.from(crypto.getRandomValues(new Uint8Array(n)), (x) => "abcdefghijklmnopqrstuvwxyz"[x % 26]).join("");
const hex32 = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (x) => x.toString(16).padStart(2, "0")).join("");
const emailOf = () => `${tagOf(10)}.${tagOf(6)}@example.com`;

// Simulated devices (CDP emulation on the same machine).
const WINDOWS_TOUCH_LAPTOP = {
  label: "simulated Windows touch laptop (screen 2560x1440, 4 threads, 10 touch points, America/New_York, Win32)",
  screen: { screenWidth: 2560, screenHeight: 1440 }, hardwareConcurrency: 4, maxTouchPoints: 10, timezone: "America/New_York",
  userAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36",
  platform: "Win32", acceptLanguage: "en-US",
};
const LINUX_DESKTOP = {
  label: "simulated Linux desktop (screen 1920x1080, 16 threads, Europe/Berlin, Linux x86_64)",
  screen: { screenWidth: 1920, screenHeight: 1080 }, hardwareConcurrency: 16, timezone: "Europe/Berlin",
  userAgent: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36",
  platform: "Linux x86_64", acceptLanguage: "de-DE",
};
const OTHER_TIMEZONE = { label: "same machine, only the timezone emulated (America/New_York)", timezone: "America/New_York" };

const MILANO = { street: "Corso Buenos Aires", number: "5", postalCode: "20124", city: "Milano", country: "IT" };

// Expected outcome of the checked attempts of each scenario (the last
// attempt of the named account): status, score, the signals of named linked
// accounts, signals that must be absent, accounts that must not be linked,
// direct retrieval tiers that must be truncated, attempts that must fail
// with 400, and the longest wait before signup. Undefined fields are not
// checked; expect null: exploratory (outcome recorded only).
const scenarios = {
  A: { title: "Same browser: fingerprint stability across observations", kind: "real", run: sameBrowser,
    expect: [{ account: "A2", status: "pending_review", score: 100,
      signals: { A1: ["device_cookie_id", "local_storage_id", "fingerprint_id", "device_hash", "http_headers"] } }] },
  B: { title: "Cookie and local storage deleted", kind: "real", run: storageDeleted,
    expect: [{ account: "B2", status: "pending_review", score: 90, signals: { B1: ["fingerprint_id", "device_hash", "http_headers"] } }] },
  C: { title: "Different browsers on the same device (Chrome, Brave)", kind: "real (two browsers, one physical device)", run: otherBrowser,
    expect: null },
  D: { title: "Different devices (simulated device profiles)", kind: "simulated (CDP emulation)", run: otherDevices,
    expect: [{ account: "D2", status: "approved", score: 0, absent: ["D1"] },
      { account: "D3", status: "approved", score: 0, absent: ["D1", "D2"] }] },
  E: { title: "Missing fingerprint (CDN unavailable)", kind: "real browser, CDN blocked by interception", run: missingFingerprint,
    expect: [{ account: "E2", status: "pending_review", score: 100, signals: { E1: ["device_cookie_id", "local_storage_id", "http_headers"] },
      noFingerprint: true }] },
  F: { title: "Invalid or incomplete fingerprint", kind: "simulated (tampered library served by interception)", run: invalidFingerprint,
    expect: [{ account: "F2", status: "approved", score: 0, absent: ["F1"] },
      { account: "F3", status: "approved", score: 0, absent: ["F0", "F1", "F2"] }] },
  G: { title: "Incompatible fingerprint versions", kind: "real FingerprintJS 4.6.2 + simulated 5.4.0 result", run: incompatibleVersions,
    expect: [{ account: "G2", status: "approved", absentSignals: { G1: ["fingerprint_id"] } },
      { account: "G3", status: "approved", score: 40, signals: { G1: ["device_hash", "http_headers"] } }] },
  H: { title: "Slow FingerprintJS CDN", kind: "real browser, CDN response delayed 20 s by interception", run: slowCdn,
    expect: [{ account: "H1", status: "approved", score: 0, maxSignupWaitMs: 3000 }] },
  I: { title: "Shared IP address", kind: PROXY ? "trusted proxy simulated (X-Forwarded-For added by interception)" : "spoofed X-Forwarded-For, no trusted proxy",
    run: sharedIp,
    expect: [{ account: "I2", status: "approved", score: 0, absent: ["I1"] },
      PROXY
        ? { account: "I3", status: "pending_review", score: 100, signals: { I1: ["fingerprint_id", "device_hash", "ip_address", "http_headers"] }, absent: ["I2"] }
        : { account: "I3", status: "pending_review", score: 90, signals: { I1: ["fingerprint_id", "device_hash", "http_headers"] }, absent: ["I2"] }] },
  J: { title: "Matching shipping addresses", kind: "real browser, fingerprint blocked to isolate the address", run: matchingAddresses,
    expect: [{ account: "J2", status: "approved", score: 50, signals: { J1: ["shipping_address", "http_headers"] } },
      { account: "J3", status: "approved", score: 50, signals: { J1: ["shipping_address", "http_headers"] } }] },
  K: { title: "Unrelated shipping addresses", kind: "real browser, fingerprint blocked", run: unrelatedAddresses,
    expect: [{ account: "K2", status: "approved", score: 0, absent: ["K1"] },
      { account: "K3", status: "approved", score: 0, absent: ["K1", "K2"] }] },
  L: { title: "Invalid shipping address", kind: "real", run: invalidAddress,
    expect: [{ account: "L1", status: "approved", score: 0, rejected: ["L1#1", "L1#2"] }] },
  M: { title: "Observation retrieval limits", kind: "real", run: retrievalLimits,
    expect: [{ account: "M2", status: "pending_review", score: 90, signals: { M1: ["fingerprint_id", "device_hash", "http_headers"] }, truncated: ["fingerprint"] },
      { account: "M3", status: "pending_review", score: 100, signals: { M1: ["device_cookie_id", "local_storage_id", "fingerprint_id", "device_hash", "http_headers"] } }] },
};

// Signs up a named account and records its identifiers and the timing.
async function enter(b, log, account) {
  const email = emailOf();
  log.emails[account] = email;
  const timing = await signup(b, email);
  log.ids.push({ account, ...(await identifiers(b)), emulated: b.emulated, cdn: b.state.cdn, signup: timing,
    promotionsDelayMs: await promotionsDelay(b) });
}

// A: A1 signs up, redeems, logs out and in again; A2 signs up in the same browser.
async function sameBrowser([p1], log, s) {
  await enter(p1, log, "A1");
  log.redeem["A1#1"] = await redeem(p1, `${s}-A1-1`); await logout(p1);
  log.logins = [await login(p1, log.emails.A1)]; await logout(p1);
  await enter(p1, log, "A2");
  log.redeem["A2#1"] = await redeem(p1, `${s}-A2-1`);
}

// B: B1 redeems; cookies and local storage are deleted; B2 signs up.
async function storageDeleted([p1], log, s) {
  await enter(p1, log, "B1");
  log.redeem["B1#1"] = await redeem(p1, `${s}-B1-1`); await logout(p1);
  await clearIdentifiers(p1);
  await enter(p1, log, "B2");
  log.redeem["B2#1"] = await redeem(p1, `${s}-B2-1`);
}

// C: C1 redeems in Chrome; C2 redeems in Brave (fresh profiles, same machine).
async function otherBrowser([chrome, brave], log, s) {
  await enter(chrome, log, "C1");
  log.redeem["C1#1"] = await redeem(chrome, `${s}-C1-1`);
  await enter(brave, log, "C2");
  log.redeem["C2#1"] = await redeem(brave, `${s}-C2-1`);
}

// D: D1 redeems (real profile); D2 (simulated Windows laptop) and D3
// (only the timezone changed) redeem from fresh profiles.
async function otherDevices([p1, p2, p3], log, s) {
  await enter(p1, log, "D1");
  log.redeem["D1#1"] = await redeem(p1, `${s}-D1-1`);
  await enter(p2, log, "D2");
  log.redeem["D2#1"] = await redeem(p2, `${s}-D2-1`);
  await enter(p3, log, "D3");
  log.redeem["D3#1"] = await redeem(p3, `${s}-D3-1`);
}

// E: E1 redeems; the CDN becomes unreachable; E2 signs up in the same browser.
async function missingFingerprint([p1], log, s) {
  await enter(p1, log, "E1");
  log.redeem["E1#1"] = await redeem(p1, `${s}-E1-1`); await logout(p1);
  p1.state.cdn = "blocked";
  await enter(p1, log, "E2");
  log.redeem["E2#1"] = await redeem(p1, `${s}-E2-1`);
}

// F: F1 and F2 report the same incomplete components (3 of 7) with random
// visitor IDs; F3 reports F0's real visitor ID with a malformed version and
// wrongly typed components. F0 is a real account that redeems first.
async function invalidFingerprint([p0, p1, p2, p3], log, s) {
  await enter(p0, log, "F0");
  log.redeem["F0#1"] = await redeem(p0, `${s}-F0-1`);
  const real = log.ids[0].signup.fingerprint;
  const incomplete = { timezone: real.components.timezone, platform: real.components.platform, colorDepth: real.components.colorDepth };
  p1.state.fake = { visitorId: hex32(), version: "5.3.0", components: incomplete };
  p2.state.fake = { visitorId: hex32(), version: "5.3.0", components: incomplete };
  p3.state.fake = { visitorId: real.visitorId, version: "5.3", components: {
    screenResolution: real.components.screenResolution.join("x"), hardwareConcurrency: String(real.components.hardwareConcurrency),
    colorDepth: -1, touchSupport: null, timezone: real.components.timezone + "; DROP", platform: "", colorGamut: "CMYK" } };
  log.fakes = { F1: p1.state.fake, F2: p2.state.fake, F3: p3.state.fake };
  await enter(p1, log, "F1");
  log.redeem["F1#1"] = await redeem(p1, `${s}-F1-1`);
  await enter(p2, log, "F2");
  log.redeem["F2#1"] = await redeem(p2, `${s}-F2-1`);
  await enter(p3, log, "F3");
  log.redeem["F3#1"] = await redeem(p3, `${s}-F3-1`);
}

// G: G1 redeems with FingerprintJS 5.3.0; G2 loads the real 4.6.2 release;
// G3 reports G1's visitor ID and components as version 5.4.0.
async function incompatibleVersions([p1, p2, p3], log, s) {
  await enter(p1, log, "G1");
  log.redeem["G1#1"] = await redeem(p1, `${s}-G1-1`);
  await enter(p2, log, "G2");
  log.redeem["G2#1"] = await redeem(p2, `${s}-G2-1`);
  const real = log.ids[0].signup.fingerprint;
  p3.state.fake = { visitorId: real.visitorId, version: "5.4.0", components: real.components };
  log.fakes = { G3: p3.state.fake };
  await enter(p3, log, "G3");
  log.redeem["G3#1"] = await redeem(p3, `${s}-G3-1`);
}

// H: the CDN answers after 20 s. Signup, promotions and redemption must not
// wait for it longer than the frontend timeout.
async function slowCdn([p1], log, s) {
  await enter(p1, log, "H1");
  log.redeem["H1#1"] = await redeem(p1, `${s}-H1-1`);
  log.cdnRequests = p1.state.cdnRequests;
}

// I: I1 redeems; I2 (simulated other device, no shared identifier) shares
// the network address; I3 uses I1's browser after deleting its identifiers.
async function sharedIp([p1, p2], log, s) {
  await enter(p1, log, "I1");
  log.redeem["I1#1"] = await redeem(p1, `${s}-I1-1`); await logout(p1);
  await enter(p2, log, "I2");
  log.redeem["I2#1"] = await redeem(p2, `${s}-I2-1`);
  await clearIdentifiers(p1);
  await enter(p1, log, "I3");
  log.redeem["I3#1"] = await redeem(p1, `${s}-I3-1`);
}

// J: J1 redeems with an address; J2 (same street, other spelling) and J3
// (typo) redeem from fresh profiles without fingerprint.
async function matchingAddresses([p1, p2, p3], log, s) {
  await enter(p1, log, "J1");
  log.redeem["J1#1"] = await redeem(p1, `${s}-J1-1`, MILANO);
  await enter(p2, log, "J2");
  log.redeem["J2#1"] = await redeem(p2, `${s}-J2-1`, { street: "C.so Buenos Aires", number: "5", postalCode: "20 124", city: "Milan", country: "it" });
  await enter(p3, log, "J3");
  log.redeem["J3#1"] = await redeem(p3, `${s}-J3-1`, { street: "Corso Buenos Aries", number: "5", postalCode: "20124", city: "Milano", country: "IT" });
}

// K: K1 redeems with an address; K2 (same postal code, other street and
// number) and K3 (other city) redeem from fresh profiles without fingerprint.
async function unrelatedAddresses([p1, p2, p3], log, s) {
  await enter(p1, log, "K1");
  log.redeem["K1#1"] = await redeem(p1, `${s}-K1-1`, MILANO);
  await enter(p2, log, "K2");
  log.redeem["K2#1"] = await redeem(p2, `${s}-K2-1`, { street: "Via Vittor Pisani", number: "12", postalCode: "20124", city: "Milano", country: "IT" });
  await enter(p3, log, "K3");
  log.redeem["K3#1"] = await redeem(p3, `${s}-K3-1`, { street: "Via Roma", number: "5", postalCode: "10121", city: "Torino", country: "IT" });
}

// L: punctuation-only and whitespace-only fields are rejected; the same
// account then redeems with a valid address.
async function invalidAddress([p1], log, s) {
  await enter(p1, log, "L1");
  log.redeem["L1#1"] = await redeem(p1, `${s}-L1-1`, { street: ". , ;", number: "  ", postalCode: "20124", city: "Milano", country: "IT" });
  log.redeem["L1#2"] = await redeem(p1, `${s}-L1-2`, { street: "Via Roma", number: "-", postalCode: "20124", city: "Milano", country: "IT" });
  log.redeem["L1#3"] = await redeem(p1, `${s}-L1-3`, MILANO);
}

// M: M1 logs in M_LOGINS times through the frontend's api.js (one
// observation each, same fingerprint), then redeems; M2 (fresh profile,
// same machine) is retrieved through the truncated fingerprint tier; M3 uses
// M1's browser (identifier tier, never crowded out).
async function retrievalLimits([p1, p2], log, s) {
  await enter(p1, log, "M1");
  const started = Date.now();
  const statuses = await evaluate(p1, `(async () => {
    const { post } = await import("/js/api.js");
    const statuses = [];
    for (let i = 0; i < ${M_LOGINS}; i++) {
      statuses.push((await post("/auth/login", { email: ${JSON.stringify(log.emails.M1)}, password: ${JSON.stringify(PASSWORD)} })).status);
      await new Promise((r) => setTimeout(r, 300)); // stays below the 300 requests/minute limiter
    }
    return statuses; })()`);
  log.logins = { count: statuses.length, statuses: [...new Set(statuses)], seconds: Math.round((Date.now() - started) / 1000) };
  await open(p1, "/honey");
  log.redeem["M1#1"] = await redeem(p1, `${s}-M1-1`); await logout(p1);
  await enter(p2, log, "M2");
  log.redeem["M2#1"] = await redeem(p2, `${s}-M2-1`);
  await enter(p1, log, "M3");
  log.redeem["M3#1"] = await redeem(p1, `${s}-M3-1`);
}

// Browser options per scenario.
const browsersOf = {
  A: [{}], B: [{}], C: [{}, { browser: "brave" }],
  D: [{}, { emulate: WINDOWS_TOUCH_LAPTOP }, { emulate: OTHER_TIMEZONE }],
  E: [{}], F: [{}, { cdn: "fake" }, { cdn: "fake" }, { cdn: "fake" }],
  G: [{}, { cdn: "v4" }, { cdn: "fake" }], H: [{ cdn: "slow" }],
  I: [{ xff: "198.51.100.23" }, { xff: "198.51.100.23", emulate: LINUX_DESKTOP }],
  J: [{}, { cdn: "blocked" }, { cdn: "blocked" }], K: [{}, { cdn: "blocked" }, { cdn: "blocked" }],
  L: [{}], M: [{}, {}],
};

// ---------- checks ----------
// Parses the API response of an attempt.
function apiOf(attempt) {
  try { return JSON.parse(attempt.response.body); } catch { return null; }
}

// Compares the checked attempts with the expectations; returns the failures
// (null for exploratory scenarios).
function check(log, expectations) {
  if (!expectations) return null;
  const failures = [];
  for (const expect of expectations) failures.push(...checkOne(log, expect).map((f) => `${expect.account}: ${f}`));
  return failures;
}

function checkOne(log, expect) {
  const attempt = Object.entries(log.redeem).filter(([k]) => k.startsWith(expect.account + "#")).pop()?.[1];
  const api = attempt && apiOf(attempt);
  if (!api?.detection) return ["no API response with detection details"];
  const failures = [];
  const idOf = log.accountIds || {};
  if (expect.status !== undefined && api.status !== expect.status) failures.push(`status ${api.status} != ${expect.status}`);
  if (expect.score !== undefined && api.detection.riskScore !== expect.score) failures.push(`score ${api.detection.riskScore} != ${expect.score}`);
  const linked = Object.fromEntries(api.detection.potentialLinkedAccounts.map((l) => [l.accountId, l]));
  for (const [account, signals] of Object.entries(expect.signals || {})) {
    const l = linked[idOf[account]];
    if (!l) { failures.push(`${account} not linked`); continue; }
    const got = l.matchingSignals.join(",");
    if (got !== signals.join(",")) failures.push(`${account} signals ${got} != ${signals.join(",")}`);
  }
  for (const [account, signals] of Object.entries(expect.absentSignals || {})) {
    for (const signal of signals) if (linked[idOf[account]]?.matchingSignals.includes(signal)) failures.push(`${account} has ${signal}`);
  }
  for (const account of expect.absent || []) if (linked[idOf[account]]) failures.push(`${account} linked`);
  for (const tier of expect.truncated || []) {
    if (!api.detection.observations?.truncated?.includes(tier)) failures.push(`${tier} retrieval not reported as truncated`);
  }
  for (const key of expect.rejected || []) {
    const r = log.redeem[key];
    if (r?.response?.status !== 400 || r.ui.bannerTitle !== "Redemption failed") failures.push(`${key} not rejected (${r?.response?.status})`);
  }
  const entered = log.ids.find((i) => i.account === expect.account);
  if (expect.noFingerprint && (entered?.signup.fingerprint || attempt.fingerprint)) failures.push("fingerprint sent");
  if (expect.maxSignupWaitMs && !(entered?.signup.submitToRequestMs <= expect.maxSignupWaitMs)) {
    failures.push(`signup waited ${entered?.signup.submitToRequestMs} ms`);
  }
  if (attempt.requests !== 1) failures.push(`${attempt.requests} redeem requests`);
  if (attempt.ui.riskScore !== api.detection.riskScore) failures.push(`UI score ${attempt.ui.riskScore}`);
  return failures;
}

// Account IDs of the run's accounts, read through the API responses would
// miss accounts that never redeem: read them from the database instead.
function accountIds(emails) {
  const list = Object.values(emails).map((e) => `'${e}'`).join(",");
  if (!list) return {};
  const rows = psql(`select email || '|' || id from accounts where email in (${list})`).split("\n").filter(Boolean);
  const byEmail = Object.fromEntries(rows.map((r) => r.split("|")));
  return Object.fromEntries(Object.entries(emails).map(([account, e]) => [account, byEmail[e]]));
}

const results = { run: RUN, proxy: PROXY, scenarios: {} };
for (const s of ONLY) {
  const scenario = scenarios[s];
  PROMOTION = `IV-${RUN}-${s}${PROXY ? "P" : ""}`;
  const browsers = [];
  const log = { run: RUN, title: scenario.title, kind: scenario.kind, promotion: PROMOTION, proxy: PROXY,
    startedAt: new Date().toISOString(), expect: scenario.expect, emails: {}, ids: [], redeem: {} };
  try {
    createPromotion(PROMOTION, s);
    for (const [i, options] of browsersOf[s].entries()) {
      browsers.push(await launch(`${options.browser || "chrome"}${i + 1}`, options));
    }
    log.browsers = browsers.map((b) => ({ name: b.name, product: b.product, emulated: b.emulated, cdn: b.state.cdn, xff: b.state.xff ?? null }));
    await scenario.run(browsers, log, s);
    log.accountIds = accountIds(log.emails);
    log.failures = check(log, scenario.expect);
    log.ok = true;
  } catch (e) { log.ok = false; log.error = String(e.stack || e); }
  finally {
    for (const b of browsers) await b.close();
    try { deactivatePromotion(PROMOTION); } catch (e) { log.deactivateError = String(e); }
  }
  results.scenarios[s] = log;
  console.log(s, log.ok ? (log.failures === null ? "ran (exploratory)" : log.failures.length ? "UNEXPECTED " + log.failures.join("; ") : "as expected") : "FAILED " + log.error);
}
writeFileSync(join(OUT, `results-${RUN}${PROXY ? "-proxy" : ""}.json`), JSON.stringify(results, null, 2));
console.log("run", RUN);
// A browser that ignored Browser.close can keep the event loop alive.
process.exit(0);
