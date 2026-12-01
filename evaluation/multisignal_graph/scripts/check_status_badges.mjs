// The V1/graph builders check that the "Already redeemed" badge marks exactly
// the linked accounts named by a reason. The honeypage now shows the previous
// redemption status instead ("Previously redeemed (approved)", "Previous
// attempt pending review", ...); this applies the same invariant to the new
// labels: a contributing status badge <=> the account is named by a reason.
// Usage: node check_status_badges.mjs <driver results JSON>
import { readFileSync } from "node:fs";

const results = JSON.parse(readFileSync(process.argv[2], "utf8"));
const attempts = [];
const walk = (o) => { if (o && typeof o === "object") { if (o.ui?.linked) attempts.push(o); Object.values(o).forEach(walk); } };
walk(results);
let ok = 0;
for (const a of attempts) {
  const badge = (l) => l.previous ?? l.promotion;
  const consistent = a.ui.linked.every((l) =>
    /^Previously redeemed|^Previous attempt pending review/.test(badge(l)) === a.ui.reasons.some((r) => r.matched?.id === l.id));
  if (consistent) ok++;
  else console.log("inconsistent:", JSON.stringify(a.ui.linked.map(badge)));
}
console.log(`${ok}/${attempts.length} attempts consistent with the new status badges`);
