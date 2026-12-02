// Shared helpers of the live demo scripts: a headed Chrome driven through
// the real frontend, synthetic data, one promotion per scenario run and the
// presentation checkpoints.
//
// The CDP client and the page helpers come from
// evaluation/final_ui/scripts/e2e_final_ui.mjs (validated), trimmed to what
// the demo needs. Same Chrome configuration (--no-proxy-server, fresh
// profile per browser, HTTP cache disabled, FingerprintJS blocked by request
// interception when a scenario isolates another signal), but headed.
//
// WARNING: writes synthetic accounts, observations, a promotion and
// redemptions to the database the backend is connected to.
import { spawn, spawnSync } from "node:child_process";
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync, existsSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { createInterface } from "node:readline/promises";

const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const FE = "http://localhost:5173";
const BE = "http://localhost:3000";
const CDN = "https://cdn.jsdelivr.net/"; // FingerprintJS is loaded from jsDelivr
const SAFE_PSQL = join(dirname(fileURLToPath(import.meta.url)), "safe_psql.mjs");
const SHOTS = process.env.DEMO_SCREENSHOTS; // optional: a screenshot at every checkpoint
const STEP_TIMEOUT_MS = 20000; // longest wait for one page step
const LAUNCH_TIMEOUT_MS = 15000; // longest wait for Chrome to start
const PASSWORD = "Pw-" + crypto.randomUUID(); // random per run, never printed or stored

// Unique per run: promotion codes and account last names.
export const RUN = Date.now().toString(36).toUpperCase();

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const short = (id) => (id ? id.slice(0, 8) + "…" : "none");

// ---------- terminal ----------
const rl = createInterface({ input: process.stdin, output: process.stdout });
const started = Date.now();
let pausedMs = 0;
let shots = 0;
const browsers = [];

export const step = (text) => console.log(`\n▶ ${text}`);
export const info = (text) => console.log(`  ${text}`);

// Waits for Enter: the presenter explains what the audience sees.
export async function checkpoint(b, text) {
  if (SHOTS && b) await screenshot(b);
  const at = Date.now();
  await rl.question(`\n⏸  ${text}\n   Press Enter to continue… `);
  pausedMs += Date.now() - at;
}

// ---------- database (sanitized psql, values are generated here) ----------
function psql(sql) {
  const res = spawnSync("node", [SAFE_PSQL, "-q", "-At", "-c", sql], { encoding: "utf8", timeout: 30000 });
  if (res.status !== 0) throw new Error("safe_psql failed: " + (res.stderr || "timeout"));
  return res.stdout.trim();
}

// Creates the scenario's own promotion. Active promotions of earlier demo
// runs are deactivated first, so the honeypage lists only this one (and the
// non-synthetic WELCOME20).
function createPromotion(code, title) {
  psql(`update promotions set active = false where active and code like 'DEMO%'`);
  psql(`insert into promotions (code, description, active) values ('${code}', 'Live demo: ${title}, run ${RUN} (synthetic)', true)`);
}
const deactivatePromotion = (code) => psql(`update promotions set active = false where code = '${code}'`);

// ---------- synthetic data ----------
// Random letters keep every email unrelated to all others (no email evidence),
// unless a scenario derives two of them on purpose.
export const tagOf = (n = 8) => Array.from(crypto.getRandomValues(new Uint8Array(n)), (x) => "abcdefghijklmnopqrstuvwxyz"[x % 26]).join("");
export const emailOf = () => `${tagOf(10)}.${tagOf(6)}@example.com`;

// ---------- headed Chrome (minimal CDP client) ----------
// fingerprint: false blocks the FingerprintJS CDN, isolating the other signals.
export async function launch(name, { fingerprint = true, position = "0,0" } = {}) {
  const at = Date.now();
  const profile = mkdtempSync(join(tmpdir(), "argus-demo-"));
  const proc = spawn(CHROME, ["--remote-debugging-port=0", `--user-data-dir=${profile}`,
    // No proxy resolution: on this Mac the system PAC URL (http://wpad/wpad.dat)
    // made the first request of every fresh profile wait 60 s.
    "--no-proxy-server",
    "--no-first-run", "--no-default-browser-check", "--disable-search-engine-choice-screen",
    "--window-size=1280,900", `--window-position=${position}`, "--lang=en-US", "about:blank"], { stdio: "ignore" });

  const portFile = join(profile, "DevToolsActivePort");
  const end = Date.now() + LAUNCH_TIMEOUT_MS;
  while (!existsSync(portFile) && Date.now() < end) await sleep(100);
  let pages = [];
  while (!pages.some((p) => p.type === "page") && Date.now() < end) {
    try {
      const port = readFileSync(portFile, "utf8").split("\n")[0];
      pages = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json();
    } catch { await sleep(100); } // not ready yet
  }
  if (!pages.some((p) => p.type === "page")) { proc.kill(); throw new Error(`${name}: Chrome did not start within ${LAUNCH_TIMEOUT_MS / 1000} s`); }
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

  // The response body of every POST /api/redeem: the actual detection result.
  const redeemResponses = [];
  const redeemRequests = new Set();
  listeners.push(async (msg) => {
    const p = msg.params || {};
    if (msg.method === "Network.requestWillBeSent" && p.request.url === BE + "/api/redeem" && p.request.method === "POST") redeemRequests.add(p.requestId);
    if (msg.method === "Network.loadingFinished" && redeemRequests.has(p.requestId)) {
      try { redeemResponses.push(JSON.parse((await send("Network.getResponseBody", { requestId: p.requestId })).body)); } catch { /* recorded as missing */ }
    }
  });

  // Fingerprint isolation: every FingerprintJS request fails (validated approach).
  if (!fingerprint) {
    listeners.push((msg) => {
      if (msg.method === "Fetch.requestPaused") send("Fetch.failRequest", { requestId: msg.params.requestId, errorReason: "ConnectionRefused" }).catch(() => {});
    });
  }

  await send("Page.enable");
  await send("Runtime.enable");
  await send("Network.enable");
  // No HTTP cache: every page load requests the library, so the interception always applies.
  await send("Network.setCacheDisabled", { cacheDisabled: true });
  if (!fingerprint) await send("Fetch.enable", { patterns: [{ urlPattern: CDN + "*" }] });

  const close = async () => {
    try { await send("Browser.close"); } catch { proc.kill(); }
    await sleep(400);
    rmSync(profile, { recursive: true, force: true });
  };
  const b = { name, send, close, redeemResponses, fingerprint };
  browsers.push(b);
  info(`${name}: fresh Chrome profile ready in ${((Date.now() - at) / 1000).toFixed(1)} s (fingerprinting ${fingerprint ? "enabled" : "blocked"})`);
  return b;
}

// ---------- page helpers ----------
async function evaluate(b, expression) {
  const { result, exceptionDetails } = await b.send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true });
  if (exceptionDetails) throw new Error(exceptionDetails.text + " " + (exceptionDetails.exception?.description || ""));
  return result.value;
}

async function waitFor(b, expression, what, timeout = STEP_TIMEOUT_MS) {
  const end = Date.now() + timeout;
  while (Date.now() < end) {
    try { const v = await evaluate(b, expression); if (v) return v; } catch { /* navigating */ }
    await sleep(100);
  }
  throw new Error(`${b.name}: timeout (${timeout / 1000} s) waiting for ${what}`);
}

async function open(b, path) {
  await b.send("Page.navigate", { url: FE + path });
  await waitFor(b, `location.pathname === ${JSON.stringify(path)} && document.readyState === "complete"`, "load " + path);
  await waitFor(b, `!!localStorage.getItem("argus-local-id")`, "browser identification (/browser/init)");
}

// Fills and submits the signup form, then waits for the honeypage.
export async function signup(b, email) {
  await open(b, "/signup");
  await evaluate(b, `(() => { const f = document.querySelector("#signup-form");
    f.firstName.value = "Demo"; f.lastName.value = ${JSON.stringify("Synthetic-" + RUN)};
    f.email.value = ${JSON.stringify(email)}; f.password.value = ${JSON.stringify(PASSWORD)};
    f.requestSubmit(); return true; })()`);
  await waitFor(b, `location.pathname === "/honey"`, "signup redirect");
}

// Clicks Logout on the honeypage and waits for the home page.
export async function logout(b) {
  await waitFor(b, `document.readyState === "complete" && !!document.querySelector("#logout")`, "logout button");
  await evaluate(b, `document.querySelector("#logout").click(), true`);
  await waitFor(b, `location.pathname === "/"`, "logout redirect");
}

// Persistent identifiers held by the browser (the cookie is HttpOnly: read
// through CDP). The session JWT cookie is never read.
export async function identifiers(b) {
  const { cookies } = await b.send("Network.getCookies", { urls: [BE] });
  const device = cookies.find((c) => c.name === "argus-device-id")?.value ?? null;
  const local = await evaluate(b, `localStorage.getItem("argus-local-id")`);
  return { device, local };
}

// The fingerprint the page sends (same module instance as the honeypage).
const SENT_FINGERPRINT = `import("/js/api.js").then((m) => m.sentFingerprint())`;

// Clicks Redeem on the given promotion and returns the backend's response.
// With fingerprinting enabled, waits first until the page has collected it.
export async function redeem(b, code) {
  const c = JSON.stringify(code);
  await waitFor(b, `[...document.querySelectorAll("#promotions .promo-code")].some((n) => n.textContent === ${c})`, "promotion " + code);
  if (b.fingerprint) await waitFor(b, SENT_FINGERPRINT, "FingerprintJS collection");
  const before = b.redeemResponses.length;
  await evaluate(b, `[...document.querySelectorAll("#promotions li")].find((li) => li.querySelector(".promo-code").textContent === ${c})
    .querySelector("button").click(), true`);
  await waitFor(b, `/\\b(ok|warn|bad)\\b/.test(document.querySelector("#redeem-message").className)`, "redemption result");
  const end = Date.now() + STEP_TIMEOUT_MS;
  while (b.redeemResponses.length === before && Date.now() < end) await sleep(100);
  await sleep(600); // the page scrolls smoothly to the result
  const body = b.redeemResponses[before];
  if (!body) throw new Error(`${b.name}: no response body for the redemption`);
  if (!body.detection) throw new Error("the backend returned no detection details: start it with APP_ENV=development");
  return body;
}

// The fingerprint visitor ID the page sent, or null when blocked.
export async function visitorId(b) {
  const header = await evaluate(b, SENT_FINGERPRINT);
  return header ? JSON.parse(header).visitorId : null;
}

// Opens the evidence of one correlated account (its row) and one technical
// section, then scrolls the row into view.
export async function expandEvidence(b, email, section) {
  const ok = await evaluate(b, `(() => {
    const row = [...document.querySelectorAll("#linked .account-row")].find((r) => r.querySelector(".acc-email").textContent === ${JSON.stringify(email)});
    const tech = [...document.querySelectorAll("#technical details.tech")].find((d) => d.querySelector("summary").textContent === ${JSON.stringify(section)});
    if (!row || !tech) return false;
    row.open = true;
    tech.open = true;
    row.scrollIntoView({ behavior: "smooth", block: "start" });
    return true;
  })()`);
  if (!ok) throw new Error(`evidence not found on the page (${email}, ${section})`);
  await sleep(600);
}

// Screenshot of the visible window (DEMO_SCREENSHOTS only).
async function screenshot(b) {
  mkdirSync(SHOTS, { recursive: true });
  const { data } = await b.send("Page.captureScreenshot", { format: "png" });
  writeFileSync(join(SHOTS, `${RUN}-${String(++shots).padStart(2, "0")}.png`), Buffer.from(data, "base64"));
}

// ---------- results (as returned by the backend) ----------
const DECISION = { approved: "APPROVED", pending_review: "PENDING REVIEW", denied: "DENIED" };

// Prints the decision, the risk score and the demo accounts correlated with
// this one; other correlated accounts (earlier runs) are only counted.
export function report(body, accounts = {}) {
  const d = body.detection;
  info(`Decision: ${DECISION[body.status] || body.status} · risk ${d.riskScore}/100 (review threshold 80)`);
  const linked = d.potentialLinkedAccounts || [];
  for (const [name, email] of Object.entries(accounts)) {
    const l = linked.find((x) => x.email === email);
    if (!l) { info(`Account ${name}: not correlated`); continue; }
    info(`Account ${name}: correlation ${l.correlationScore} (${l.correlationType}) via ${l.matchingSignals.join(", ")}`);
    info(`  previous redemption ${l.previousRedemptionStatus} → contribution ${l.riskContribution}`);
  }
  const others = linked.filter((x) => !Object.values(accounts).includes(x.email));
  if (others.length) info(`${others.length} other correlated account(s) from earlier runs, total contribution ${others.reduce((s, x) => s + (x.riskContribution || 0), 0)}`);
}

// Compares the persistent identifiers of two moments or two browsers.
export function compareIdentifiers(label1, ids1, label2, ids2) {
  for (const [key, name] of [["device", "Device cookie"], ["local", "Local storage ID"]]) {
    const same = ids1[key] === ids2[key];
    info(`${name.padEnd(17)} ${label1}: ${short(ids1[key])}   ${label2}: ${short(ids2[key])}   ${same ? "unchanged" : "different"}`);
  }
}

// ---------- scenario runner ----------
async function cleanup(code) {
  for (const b of browsers.splice(0)) await b.close();
  try { deactivatePromotion(code); } catch (e) { info(String(e.message)); }
}

// Runs one scenario with its own promotion. The browsers stay open until the
// final Enter (also after an error, for inspection), then close.
export async function runScenario(title, prefix, fn) {
  const code = `${prefix}-${RUN}`;
  console.log(`\n=== Argus live demo · ${title} ===`);
  // Ctrl+C: at a checkpoint prompt readline receives it, otherwise the process.
  const interrupt = async () => { await cleanup(code); process.exit(130); };
  process.on("SIGINT", interrupt);
  rl.on("SIGINT", interrupt);
  try {
    createPromotion(code, title);
    info(`Promotion ${code} created for this run`);
    await fn(code);
    const auto = ((Date.now() - started - pausedMs) / 1000).toFixed(1);
    await checkpoint(null, `Scenario complete (automated steps ${auto} s). The browser stays open: Enter closes it.`);
  } catch (e) {
    console.error(`\n✕ ${e.message}`);
    process.exitCode = 1;
    await checkpoint(null, "The browser is left open for inspection. Enter closes it.");
  } finally {
    await cleanup(code);
    rl.close();
    console.log(`Done in ${((Date.now() - started) / 1000).toFixed(1)} s (automated ${((Date.now() - started - pausedMs) / 1000).toFixed(1)} s).`);
  }
}
