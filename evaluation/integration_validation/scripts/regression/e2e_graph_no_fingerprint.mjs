// COPY of evaluation/email_correlation/scripts/regression/graph/e2e_graph.mjs for the integration validation regression, with ONE change:
// Chrome resolves cdn.jsdelivr.net to nothing (--host-resolver-rules), so FingerprintJS cannot
// load and no fingerprint is collected. Isolates the non-fingerprint behaviour of the merged code.
// Everything else (scenarios, helpers, output format) is unchanged.
// End-to-end graph correlation scenarios A-E against the honeypage:
// real Chrome + real frontend + real backend + Supabase.
// Every browser of a scenario is its own fresh Chrome profile (isolated
// cookies and local storage), deleted when the scenario ends.
//
// Usage: node e2e_graph.mjs <outDir> [scenario letters]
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
const ONLY = process.argv[3] || "ABCDE";
const RUN = new Date().toISOString().replace(/[-:T.Z]/g, "").slice(0, 12); // UTC, minute precision
// Random per run and never written to disk.
const PASSWORD = "Pw-" + crypto.randomUUID();
const PROMOTION = "WELCOME20";
const VIEWPORT = { width: 1280, height: 900, deviceScaleFactor: 2 };

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
if (!OUT) throw new Error("usage: node e2e_graph.mjs <outDir> [scenarios]");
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
    f.firstName.value = "Graph"; f.lastName.value = "Synthetic";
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

const email = (s, who) => `gr-${s.toLowerCase()}-${who.toLowerCase()}-${RUN}@argus.test`;

// ---------- scenarios ----------
// Each receives fresh browsers (one profile each) and records, per account,
// the identifiers of each browser it used and every redemption attempt.
// log.redeem keys are "<ACCOUNT>#<ATTEMPT>".
const scenarios = {
  // A: A and B share browser 1, B redeems; A and C share browser 2, C redeems.
  async A(browsers, log) { await crossBrowser(browsers, log, "A", true); },
  // B: same graph, but B never redeems.
  async B(browsers, log) { await crossBrowser(browsers, log, "B", false); },
  // C: B redeems in browser 1, A redeems in browser 2, then C redeems there.
  async C([b1, b2], log) {
    const s = "C";
    await signup(b1, email(s, "A")); log.ids.push({ account: "A", ...(await identifiers(b1)) }); await logout(b1);
    await signup(b1, email(s, "B")); log.ids.push({ account: "B", ...(await identifiers(b1)) });
    log.redeem["B#1"] = await redeem(b1, `${s}-B-1`); await logout(b1);
    await login(b2, email(s, "A")); log.ids.push({ account: "A", ...(await identifiers(b2)) });
    log.redeem["A#1"] = await redeem(b2, `${s}-A-1`); await logout(b2);
    await signup(b2, email(s, "C")); log.ids.push({ account: "C", ...(await identifiers(b2)) });
    log.redeem["C#1"] = await redeem(b2, `${s}-C-1`);
  },
  // D: chain C-A-B-E over three browsers; E (depth 3) redeemed.
  async D([b1, b2, b3], log) {
    const s = "D";
    await signup(b1, email(s, "E")); log.ids.push({ account: "E", ...(await identifiers(b1)) });
    log.redeem["E#1"] = await redeem(b1, `${s}-E-1`); await logout(b1);
    await signup(b1, email(s, "B")); log.ids.push({ account: "B", ...(await identifiers(b1)) }); await logout(b1);
    await login(b2, email(s, "B")); log.ids.push({ account: "B", ...(await identifiers(b2)) }); await logout(b2);
    await signup(b2, email(s, "A")); log.ids.push({ account: "A", ...(await identifiers(b2)) }); await logout(b2);
    await login(b3, email(s, "A")); log.ids.push({ account: "A", ...(await identifiers(b3)) }); await logout(b3);
    await signup(b3, email(s, "C")); log.ids.push({ account: "C", ...(await identifiers(b3)) });
    log.redeem["C#1"] = await redeem(b3, `${s}-C-1`);
  },
  // E: two unrelated browsers, one account each, both redeem.
  async E([b1, b2], log) {
    const s = "E";
    await signup(b1, email(s, "A")); log.ids.push({ account: "A", ...(await identifiers(b1)) });
    log.redeem["A#1"] = await redeem(b1, `${s}-A-1`);
    await signup(b2, email(s, "B")); log.ids.push({ account: "B", ...(await identifiers(b2)) });
    log.redeem["B#1"] = await redeem(b2, `${s}-B-1`);
  },
};
const BROWSERS = { A: 2, B: 2, C: 2, D: 3, E: 2 };

// Browser 1: A signs up, B signs up (and redeems). Browser 2: A logs in,
// C signs up and redeems.
async function crossBrowser([b1, b2], log, s, bRedeems) {
  await signup(b1, email(s, "A")); log.ids.push({ account: "A", ...(await identifiers(b1)) }); await logout(b1);
  await signup(b1, email(s, "B")); log.ids.push({ account: "B", ...(await identifiers(b1)) });
  if (bRedeems) log.redeem["B#1"] = await redeem(b1, `${s}-B-1`);
  await logout(b1);
  await login(b2, email(s, "A")); log.ids.push({ account: "A", ...(await identifiers(b2)) }); await logout(b2);
  await signup(b2, email(s, "C")); log.ids.push({ account: "C", ...(await identifiers(b2)) });
  log.redeem["C#1"] = await redeem(b2, `${s}-C-1`);
}

const results = {};
for (const s of ONLY) {
  const browsers = [];
  const log = { run: RUN, startedAt: new Date().toISOString(), ids: [], redeem: {} };
  try {
    for (let i = 1; i <= BROWSERS[s]; i++) browsers.push(await launch(`browser${i}`));
    log.browser = browsers[0].product;
    await scenarios[s](browsers, log);
    log.ok = true;
  } catch (e) { log.ok = false; log.error = String(e.stack || e); }
  finally { for (const b of browsers) await b.close(); }
  results[s] = log;
  console.log(s, log.ok ? "ok" : "FAILED " + log.error);
}
writeFileSync(join(OUT, `results-${RUN}.json`), JSON.stringify(results, null, 2));
console.log("run", RUN);
