// Checks that the honeypage shows, for every directly linked account, exactly
// the browser signals of the API response, mapping every chip label of
// fe/src/js/pages/honey.js (the V1 and graph CSV builders only know "Device
// cookie" and "Local storage", so they flag the new chips as mismatches).
// Also checks the rendered risk score. Works on the V1 and graph driver output.
// Usage: node check_ui_signals.mjs <results.json>
import { readFileSync } from "node:fs";

const LABELS = {
  "Device cookie": "device_cookie_id", "Local storage": "local_storage_id", "Browser fingerprint": "fingerprint_id",
  "Device profile": "device_hash", "Shipping address": "shipping_address", "IP address": "ip_address",
  "User agent and language": "http_headers",
};
const BROWSER = new Set(Object.values(LABELS));

const results = JSON.parse(readFileSync(process.argv[2], "utf8"));
let attempts = 0, consistent = 0;
for (const [s, log] of Object.entries(results)) {
  for (const [key, attempt] of Object.entries(log.redeem || {})) {
    attempts++;
    const api = JSON.parse(attempt.response.body);
    const failures = [];
    if (api.detection && attempt.ui.riskScore !== api.detection.riskScore) failures.push(`score ui ${attempt.ui.riskScore} api ${api.detection.riskScore}`);
    for (const l of api.detection?.potentialLinkedAccounts || []) {
      if (l.correlationType !== "direct") continue;
      const row = (attempt.ui.linked || []).find((u) => u.id === l.accountId || (u.email && u.email === l.email));
      const want = l.matchingSignals.filter((x) => BROWSER.has(x)).sort().join("+");
      const got = (row?.signals || []).map((c) => LABELS[c]).filter(Boolean).sort().join("+");
      if (!row || want !== got) failures.push(`${l.email || l.accountId}: ui ${got || "-"} api ${want}`);
    }
    if (failures.length) console.log(`MISMATCH ${s} ${key}: ${failures.join("; ")}`);
    else consistent++;
  }
}
console.log(`attempts ${attempts}, UI consistent with the API (all chip labels mapped): ${consistent}`);
