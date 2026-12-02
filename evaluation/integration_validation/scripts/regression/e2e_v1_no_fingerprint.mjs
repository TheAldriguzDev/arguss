// COPY of evaluation/baseline_v1/scripts/e2e.mjs for the integration validation regression, with ONE change:
// Chrome resolves cdn.jsdelivr.net to nothing (--host-resolver-rules), so FingerprintJS cannot
// load and no fingerprint is collected. Isolates the non-fingerprint behaviour of the merged code.
// Everything else (scenarios, helpers, output format) is unchanged.
// End-to-end scenarios A-G against the honeypage with detection details:
// real Chrome + real frontend + real backend + Supabase.
// Each scenario runs in its own fresh Chrome profile (isolated cookies and
// local storage), deleted afterwards.
//
// Usage: node e2e.mjs <outDir> [scenario letters]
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
const ONLY = process.argv[3] || "ABCDEFG";
const RUN = new Date().toISOString().replace(/[-:T.Z]/g, "").slice(0, 12); // UTC, minute precision
// Random per run and never written to disk: no reusable credential for the
// synthetic accounts is stored anywhere.
const PASSWORD = "Pw-" + crypto.randomUUID();
const PROMOTION = "WELCOME20";

// Fixed rendering setup, identical for every screenshot.
const VIEWPORT = { width: 1280, height: 900, deviceScaleFactor: 2 };
// Screenshot = the "Redemption result" section: a fixed 1280x760 CSS px clip
// starting 24 px above the section (2560x1520 PNG at deviceScaleFactor 2).
const CLIP = { marginTop: 24, height: 760 };

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
if (!OUT) throw new Error("usage: node e2e.mjs <outDir> [scenarios]");
mkdirSync(join(OUT, "screenshots"), { recursive: true });

// ---------- minimal CDP client ----------
async function launch() {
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

  // Record status and body of every POST /api/redeem (the CORS preflight
  // OPTIONS has no body and is ignored).
  const redeemResponses = [];
  const requests = new Map();
  listeners.push(async (msg) => {
    const { requestId } = msg.params || {};
    if (msg.method === "Network.requestWillBeSent" && msg.params.request.url === BE + "/api/redeem" && msg.params.request.method === "POST") {
      requests.set(requestId, {});
    }
    if (msg.method === "Network.responseReceived" && requests.has(requestId)) {
      requests.get(requestId).status = msg.params.response.status;
    }
    if (msg.method === "Network.loadingFinished" && requests.has(requestId)) {
      try {
        const { body } = await send("Network.getResponseBody", { requestId });
        redeemResponses.push({ status: requests.get(requestId).status, body });
      } catch (e) {
        redeemResponses.push({ status: requests.get(requestId).status, error: String(e) });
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
  return { send, close, redeemResponses, product };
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
  // Wait for /browser/init to store the local identifier.
  await waitFor(b, `!!localStorage.getItem("argus-local-id")`, "browser init");
}

// Identifiers currently held by Chrome (the cookie is read through CDP
// because it is HttpOnly).
async function identifiers(b) {
  const { cookies } = await b.send("Network.getCookies", { urls: [BE] });
  const device = cookies.find((c) => c.name === "argus-device-id");
  const local = await evaluate(b, `localStorage.getItem("argus-local-id")`);
  return { device: device?.value ?? null, deviceHttpOnly: device?.httpOnly ?? null, local };
}

async function signup(b, email) {
  await open(b, "/signup");
  await evaluate(b, `(() => {
    const f = document.querySelector("#signup-form");
    f.firstName.value = "E2E"; f.lastName.value = "Synthetic";
    f.email.value = ${JSON.stringify(email)}; f.password.value = ${JSON.stringify(PASSWORD)};
    f.requestSubmit(); return true; })()`);
  await waitFor(b, `location.pathname === "/honey"`, "signup redirect for " + email);
  return email;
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
    linked: [...document.querySelectorAll("#linked tr")].slice(1).map((tr) => ({
      ...account(tr.querySelector(".account")),
      signals: [...tr.querySelectorAll(".chip")].map(text),
      promotion: text(tr.querySelector(".badge")),
    })),
    reasonsEmpty: text(document.querySelector("#reasons .empty")),
    reasons: [...document.querySelectorAll("#reasons li.reason")].map((li) => ({
      label: text(li.querySelector(".badge")),
      code: text(li.querySelector(".chips .mono")),
      description: text(li.querySelector(":scope > p")),
      matched: account(li.querySelector("dd .account")),
      signals: [...li.querySelectorAll("dl .chip")].map(text),
    })),
  };
})()`;

// Clicks Redeem (twice on purpose: the page must send a single request),
// waits for the final banner, reads the rendered result and screenshots it.
async function redeem(b, name) {
  const code = JSON.stringify(PROMOTION);
  await waitFor(b, `[...document.querySelectorAll("#promotions li")].some(li => li.querySelector(".promo-code").textContent === ${code})`, "promotion list");
  const before = b.redeemResponses.length;
  await evaluate(b, `(() => { const li = [...document.querySelectorAll("#promotions li")].find(l => l.querySelector(".promo-code").textContent === ${code});
    const btn = li.querySelector("button"); btn.click(); btn.click(); return true; })()`);
  // Final state: a coloured banner that is not "Redeeming…", buttons re-enabled.
  await waitFor(b, `(() => { const m = document.querySelector("#redeem-message");
    return /\\b(ok|warn|bad)\\b/.test(m.className) && !document.querySelector("#promotions button").disabled; })()`, "redeem result");
  await sleep(900); // smooth scroll and late responses
  const ui = await evaluate(b, READ_RESULT);
  const responses = b.redeemResponses.slice(before);
  ui.screenshot = await screenshot(b, name);
  return { ui, requests: responses.length, response: responses[0] };
}

// Fixed-size clip of the result section. Records whether it had to be cut.
async function screenshot(b, name) {
  const box = await evaluate(b, `(() => { const r = document.querySelector("#result").getBoundingClientRect();
    return { top: r.top + scrollY, height: r.height }; })()`);
  const y = Math.max(0, Math.round(box.top) - CLIP.marginTop);
  const { data } = await b.send("Page.captureScreenshot", { format: "png", captureBeyondViewport: true,
    clip: { x: 0, y, width: VIEWPORT.width, height: CLIP.height, scale: 1 } });
  const file = `screenshots/${name}.png`;
  writeFileSync(join(OUT, file), Buffer.from(data, "base64"));
  return { file, resultHeight: Math.round(box.height), clipped: box.height + CLIP.marginTop > CLIP.height };
}

const email = (s, who) => `e2e-${s.toLowerCase()}-${who.toLowerCase()}-${RUN}@argus.test`;

// ---------- scenarios ----------
// log.redeem keys are "<ACCOUNT>#<ATTEMPT>"; screenshots "<S>-<ACCOUNT>-<ATTEMPT>.png".
const scenarios = {
  async A(b, log) {
    await signup(b, email("A", "A"));
    log.ids.A = await identifiers(b);
    log.redeem["A#1"] = await redeem(b, "A-A-1");
  },
  async B(b, log) {
    for (const who of ["A", "B", "C"]) {
      await signup(b, email("B", who));
      log.ids[who] = await identifiers(b);
      if (who !== "C") await logout(b);
    }
    log.redeem["C#1"] = await redeem(b, "B-C-1");
  },
  async C(b, log) {
    await signup(b, email("C", "A"));
    log.ids.A = await identifiers(b);
    log.redeem["A#1"] = await redeem(b, "C-A-1");
    await logout(b);
    await signup(b, email("C", "B"));
    log.ids.B = await identifiers(b);
    log.redeem["B#1"] = await redeem(b, "C-B-1");
  },
  async D(b, log) { await deletionScenario(b, log, "D", { cookie: true }); },
  async E(b, log) { await deletionScenario(b, log, "E", { local: true }); },
  async F(b, log) { await deletionScenario(b, log, "F", { cookie: true, local: true }); },
  async G(b, log) {
    await signup(b, email("G", "A"));
    log.ids.A = await identifiers(b);
    log.redeem["A#1"] = await redeem(b, "G-A-1");
    log.redeem["A#2"] = await redeem(b, "G-A-2");
  },
};

// A redeems, logs out, identifiers are deleted, /browser/init issues new
// ones when /signup loads, then B signs up and redeems.
async function deletionScenario(b, log, s, del) {
  await signup(b, email(s, "A"));
  log.ids.A = await identifiers(b);
  log.redeem["A#1"] = await redeem(b, `${s}-A-1`);
  await logout(b);
  // The cookie is HttpOnly: page JavaScript cannot delete it, CDP can.
  if (del.cookie) await b.send("Network.deleteCookies", { name: "argus-device-id", url: BE });
  if (del.local) await evaluate(b, `localStorage.removeItem("argus-local-id"), true`);
  log.deleted = { deviceCookie: !!del.cookie, localStorage: !!del.local };
  log.afterDeletion = await identifiers(b);
  await signup(b, email(s, "B"));
  log.ids.B = await identifiers(b);
  log.redeem["B#1"] = await redeem(b, `${s}-B-1`);
}

const results = {};
for (const s of ONLY) {
  const b = await launch();
  const log = { run: RUN, browser: b.product, viewport: VIEWPORT, startedAt: new Date().toISOString(), deleted: { deviceCookie: false, localStorage: false }, ids: {}, redeem: {} };
  try { await scenarios[s](b, log); log.ok = true; }
  catch (e) { log.ok = false; log.error = String(e.stack || e); }
  finally { await b.close(); }
  results[s] = log;
  console.log(s, log.ok ? "ok" : "FAILED " + log.error);
}
writeFileSync(join(OUT, `results-${RUN}.json`), JSON.stringify(results, null, 2));
console.log("run", RUN);
