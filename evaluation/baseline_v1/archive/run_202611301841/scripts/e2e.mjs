// End-to-end scenarios A-G: real Chrome + real frontend + real backend + Supabase.
// Each scenario runs in its own fresh Chrome profile (isolated cookies and
// local storage). Usage: node e2e.mjs <outDir> [scenario letters]
import { spawn } from "node:child_process";
import { mkdtempSync, readFileSync, writeFileSync, existsSync, rmSync } from "node:fs";
import { join } from "node:path";
import { tmpdir } from "node:os";

const CHROME = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const FE = "http://localhost:5173";
const BE = "http://localhost:3000";
const OUT = process.argv[2];
const ONLY = process.argv[3] || "ABCDEFG";
const RUN = new Date().toISOString().replace(/[-:T.Z]/g, "").slice(0, 12);
// Random per run: the scenarios never log in again, so no reusable password
// for the synthetic accounts is stored anywhere.
const PASSWORD = "Pw-" + crypto.randomUUID();
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// ---------- minimal CDP client ----------
async function launch() {
  const profile = mkdtempSync(join(OUT, "profile-"));
  const proc = spawn(CHROME, ["--headless=new", "--remote-debugging-port=0", `--user-data-dir=${profile}`,
    "--no-first-run", "--no-default-browser-check", "--window-size=1000,900", "about:blank"], { stdio: "ignore" });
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

  // Record the bodies of /api/redeem responses (customer-facing data).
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

  const close = async () => {
    try { await send("Browser.close"); } catch { proc.kill(); }
    await sleep(300);
    rmSync(profile, { recursive: true, force: true });
  };
  return { send, close, redeemResponses };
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

const FINAL = ["Promotion successfully redeemed.", "Your redemption is pending review.", "Promotion redemption denied."];

async function redeem(b, code) {
  await waitFor(b, `[...document.querySelectorAll("#promotions li")].some(li => li.querySelector("strong").textContent === ${JSON.stringify(code)})`, "promotion list");
  const before = b.redeemResponses.length;
  // Double-click on purpose: the page must send only one request.
  await evaluate(b, `(() => { const li = [...document.querySelectorAll("#promotions li")].find(l => l.querySelector("strong").textContent === ${JSON.stringify(code)});
    const btn = li.querySelector("button"); btn.click(); btn.click(); return true; })()`);
  const message = await waitFor(b, `(() => { const m = document.querySelector("#redeem-message").textContent; return ${JSON.stringify(FINAL)}.includes(m) ? m : null; })()`, "redeem message");
  await sleep(500);
  const responses = b.redeemResponses.slice(before);
  return { message, requests: responses.length, response: responses[0] };
}

async function snapshot(b, name) {
  const { data } = await b.send("Page.captureScreenshot", { format: "png" });
  writeFileSync(join(OUT, `${name}.png`), Buffer.from(data, "base64"));
  return await evaluate(b, `({ promotions: [...document.querySelectorAll("#promotions li")].map(li => li.innerText.replace(/\\n+/g, " | ")),
    status: document.querySelector("#promotions-status")?.textContent ?? null })`);
}

const email = (s, who) => `e2e-${s.toLowerCase()}-${who.toLowerCase()}-${RUN}@argus.test`;

// ---------- scenarios ----------
const scenarios = {
  async A(b, log) {
    await signup(b, email("A", "A"));
    log.ids.A = await identifiers(b);
    log.page = await snapshot(b, "A-honey");
    log.redeem.A = await redeem(b, "WELCOME20");
    await snapshot(b, "A-after-redeem");
  },
  async B(b, log) {
    for (const who of ["A", "B", "C"]) {
      await signup(b, email("B", who));
      log.ids[who] = await identifiers(b);
      if (who !== "C") await logout(b);
    }
    log.redeem.C = await redeem(b, "WELCOME20");
  },
  async C(b, log) {
    await signup(b, email("C", "A"));
    log.ids.A = await identifiers(b);
    log.redeem.A = await redeem(b, "WELCOME20");
    await logout(b);
    await signup(b, email("C", "B"));
    log.ids.B = await identifiers(b);
    log.redeem.B = await redeem(b, "WELCOME20");
    await snapshot(b, "C-pending");
  },
  async D(b, log) { await deletionScenario(b, log, "D", { cookie: true }); },
  async E(b, log) { await deletionScenario(b, log, "E", { local: true }); },
  async F(b, log) { await deletionScenario(b, log, "F", { cookie: true, local: true }); },
  async G(b, log) {
    await signup(b, email("G", "A"));
    log.ids.A = await identifiers(b);
    log.redeem.first = await redeem(b, "WELCOME20");
    log.redeem.second = await redeem(b, "WELCOME20");
    await snapshot(b, "G-denied");
  },
};

// A redeems, logs out, deletes identifiers, lets /browser/init issue new
// ones, then B signs up and redeems.
async function deletionScenario(b, log, s, del) {
  await signup(b, email(s, "A"));
  log.ids.A = await identifiers(b);
  log.redeem.A = await redeem(b, "WELCOME20");
  await logout(b);
  if (del.cookie) await b.send("Network.deleteCookies", { name: "argus-device-id", url: BE });
  if (del.local) await evaluate(b, `localStorage.removeItem("argus-local-id"), true`);
  log.afterDeletion = await identifiers(b);
  await signup(b, email(s, "B")); // /signup runs /browser/init first
  log.ids.B = await identifiers(b);
  log.redeem.B = await redeem(b, "WELCOME20");
}

const results = {};
for (const s of ONLY) {
  const b = await launch();
  const log = { run: RUN, ids: {}, redeem: {} };
  try { await scenarios[s](b, log); log.ok = true; }
  catch (e) { log.ok = false; log.error = String(e.stack || e); }
  finally { await b.close(); }
  results[s] = log;
  console.log(s, JSON.stringify(log));
}
writeFileSync(join(OUT, `results-${RUN}.json`), JSON.stringify(results, null, 2));
