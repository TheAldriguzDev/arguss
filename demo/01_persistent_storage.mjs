// Live demo 01: persistent storage correlation.
//
// Account A redeems, logs out; account B signs up in the SAME browser and
// redeems the same promotion. The device cookie and the local storage ID
// survive the logout, so B is correlated with A and sent to review.
//
// Isolation: FingerprintJS is blocked (no fingerprint evidence), the emails
// are random and unrelated, no shipping address is sent, and the IP address
// is not stored on localhost. Expected: pending review, risk ≈ 98.
//
// Usage: node demo/01_persistent_storage.mjs
import { runScenario, launch, signup, logout, redeem, identifiers, compareIdentifiers,
  expandEvidence, report, checkpoint, step, info, emailOf } from "./lib.mjs";

await runScenario("01 Persistent storage", "DEMO01", async (promo) => {
  const browser = await launch("Browser", { fingerprint: false });
  const A = emailOf();
  const B = emailOf();

  step(`Account A (${A}) signs up and redeems ${promo}`);
  await signup(browser, A);
  report(await redeem(browser, promo));
  await checkpoint(browser, "A was approved. Next: log out and sign up account B in the same browser.");

  step("A logs out");
  const before = await identifiers(browser);
  await logout(browser);
  compareIdentifiers("before logout", before, "after logout", await identifiers(browser));

  step(`Account B (${B}) signs up in the same browser and redeems ${promo}`);
  await signup(browser, B);
  const result = await redeem(browser, promo);
  report(result, { A });
  await checkpoint(browser, "B was sent to review. Next: expand the persistent identifier evidence.");

  step("Expanding account A's evidence and the Persistent identifiers section");
  await expandEvidence(browser, A, "Persistent identifiers");
  info("Shown: matching signals Device cookie + Local storage, the correlation model and this browser's local storage ID.");
  await checkpoint(browser, "Evidence expanded.");
});
