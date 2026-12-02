// Compares a regression rerun with an earlier run of the same driver, attempt
// by attempt (scenario + attempt key), and attributes every change of
// decision or risk score to the evidence that appears in the rerun:
//   fingerprint  - fingerprint_id / device_hash links (Giovanni's
//                  fingerprinting; every profile runs on one physical device)
//   headers      - only the +10 http_headers support of a linked account
//                  (Giovanni's weighted scoring)
//   ip           - ip_address evidence (must not happen: no reliable IP locally)
//   unexplained  - none of the above: a possible regression
// Signal-only changes (same decision and score, new supporting signals) are
// counted separately.
// Usage: node classify_regression.mjs <original.json> <rerun.json>
import { readFileSync } from "node:fs";

const [origFile, rerunFile] = process.argv.slice(2);
const orig = JSON.parse(readFileSync(origFile, "utf8"));
const rerun = JSON.parse(readFileSync(rerunFile, "utf8"));

// Decision, score and every signal (direct and path) of an attempt.
function outcome(attempt) {
  let body = null;
  try { body = JSON.parse(attempt.response.body); } catch { /* none */ }
  const d = body?.detection;
  const signals = new Set();
  for (const l of d?.potentialLinkedAccounts || []) {
    l.matchingSignals.forEach((s) => signals.add(s));
    (l.pathEvidence || []).forEach((step) => step.matchingSignals.forEach((s) => signals.add(s)));
  }
  return { status: body?.status ?? `http ${attempt.response?.status}`, score: d?.riskScore ?? null, linked: d?.potentialLinkedAccounts?.length ?? 0, signals };
}

const counts = { attempts: 0, unchanged: 0, fingerprint: 0, headers: 0, ip: 0, unexplained: 0, signalOnly: 0, missing: 0 };
for (const [s, log] of Object.entries(orig)) {
  for (const [key, attempt] of Object.entries(log.redeem || {})) {
    counts.attempts++;
    const again = rerun[s]?.redeem?.[key];
    if (!again) { counts.missing++; console.log(`MISSING ${s} ${key}`); continue; }
    const a = outcome(attempt), b = outcome(again);
    const newSignals = [...b.signals].filter((x) => !a.signals.has(x));
    if (a.status === b.status && a.score === b.score) {
      if (newSignals.length) counts.signalOnly++;
      else counts.unchanged++;
      continue;
    }
    const cause = b.signals.has("fingerprint_id") || b.signals.has("device_hash") ? "fingerprint"
      : b.signals.has("ip_address") ? "ip"
      : newSignals.length && newSignals.every((x) => x === "http_headers") ? "headers" : "unexplained";
    counts[cause]++;
    console.log(`CHANGED ${s} ${key}: ${a.status}/${a.score} -> ${b.status}/${b.score} (linked ${a.linked} -> ${b.linked}; new signals ${newSignals.join("+") || "none"}) => ${cause}`);
  }
}
console.log(JSON.stringify(counts));
