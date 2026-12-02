// Live demo 03: browser fingerprint correlation.
//
// Account A redeems; account B signs up in an ISOLATED browser (fresh
// profile) on the same machine, with an unrelated email, and redeems the
// same promotion. Persistent identifiers and emails differ; FingerprintJS is
// enabled in both browsers, so the visitor ID and the device hash match.
//
// Fingerprint evidence alone stays below the review threshold by design.
// Expected: approved, risk ≈ 67, A correlated through the fingerprint.
// Accounts of earlier runs on this machine share the fingerprint too: they
// are listed, but add no risk (they never redeemed this run's promotion).
//
// Usage: node demo/03_fingerprint_correlation.mjs
import { runScenario, launch, signup, redeem, identifiers, compareIdentifiers, visitorId,
  expandEvidence, report, checkpoint, step, info, emailOf } from "./lib.mjs";

await runScenario("03 Fingerprint correlation", "DEMO03", async (promo) => {
  const A = emailOf();
  const B = emailOf();

  const browser1 = await launch("Browser 1");
  step(`Account A (${A}) signs up and redeems ${promo}`);
  await signup(browser1, A);
  report(await redeem(browser1, promo));
  await checkpoint(browser1, `A was approved. Next: an isolated browser, account B with an unrelated email.`);

  const browser2 = await launch("Browser 2 (isolated profile)", { position: "160,80" });
  step(`Account B (${B}) signs up in the isolated browser and redeems ${promo}`);
  await signup(browser2, B);
  compareIdentifiers("A", await identifiers(browser1), "B", await identifiers(browser2));
  const result = await redeem(browser2, promo);
  const [v1, v2] = [await visitorId(browser1), await visitorId(browser2)];
  info(`FingerprintJS visitor ID      A: ${v1?.slice(0, 8)}…   B: ${v2?.slice(0, 8)}…   ${v1 === v2 ? "same" : "different"}`);
  report(result, { A });
  await checkpoint(browser2, "B was approved, but correlated with A. Next: expand the fingerprint evidence.");

  step("Expanding account A's evidence and the Browser fingerprint components section");
  await expandEvidence(browser2, A, "Browser fingerprint components");
  info("Shown: matching signals Browser fingerprint + Device profile, the correlation model and the components sent.");
  await checkpoint(browser2, "Evidence expanded.");
});
