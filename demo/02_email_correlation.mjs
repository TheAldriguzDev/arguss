// Live demo 02: email correlation.
//
// Account A redeems with a synthetic Gmail address; account B signs up in an
// ISOLATED browser (fresh profile) with a canonically equivalent Gmail
// address (dots removed, "+promo" suffix) and redeems the same promotion.
//
// Isolation: separate profiles, so the persistent identifiers differ;
// FingerprintJS is blocked in both (same machine, same fingerprint
// otherwise); no shipping address; the IP address is not stored on
// localhost. Expected: pending review, risk ≈ 95.
//
// Usage: node demo/02_email_correlation.mjs
import { runScenario, launch, signup, redeem, identifiers, compareIdentifiers,
  expandEvidence, report, checkpoint, step, info, tagOf } from "./lib.mjs";

await runScenario("02 Email correlation", "DEMO02", async (promo) => {
  const stem = tagOf(10); // random, so no other account shares it
  const A = `${stem.slice(0, 4)}.${stem.slice(4)}@gmail.com`;
  const B = `${stem}+promo@gmail.com`;

  const browser1 = await launch("Browser 1", { fingerprint: false });
  step(`Account A (${A}) signs up and redeems ${promo}`);
  await signup(browser1, A);
  report(await redeem(browser1, promo));
  await checkpoint(browser1, `A was approved. Next: an isolated browser, account B with ${B}.`);

  const browser2 = await launch("Browser 2 (isolated profile)", { fingerprint: false, position: "160,80" });
  step(`Account B (${B}) signs up in the isolated browser and redeems ${promo}`);
  await signup(browser2, B);
  compareIdentifiers("A", await identifiers(browser1), "B", await identifiers(browser2));
  const result = await redeem(browser2, promo);
  report(result, { A });
  info(`Original emails: A ${A} · B ${B}`);
  info(`Canonical email of B (backend): ${result.detection.email?.features?.canonicalEmail}`);
  await checkpoint(browser2, "B was sent to review. Next: expand the email evidence.");

  step("Expanding account A's evidence and the Email analysis section");
  await expandEvidence(browser2, A, "Email analysis");
  info("Shown: canonical email match, email score, B's canonical email and its features.");
  await checkpoint(browser2, "Evidence expanded.");
});
