const ts = require("typescript");
const fs = require("node:fs");
const Module = require("node:module");
const assert = require("node:assert/strict");
const storage = new Map();
global.sessionStorage = {
  getItem: (k) => storage.get(k) ?? null,
  setItem: (k, v) => storage.set(k, v),
  removeItem: (k) => storage.delete(k),
};
const webcrypto = require("node:crypto").webcrypto;
const withoutRandomUUID = process.argv.includes("--without-random-uuid");
Object.defineProperty(globalThis, "crypto", {
  configurable: true,
  value: withoutRandomUUID
    ? { getRandomValues: webcrypto.getRandomValues.bind(webcrypto) }
    : webcrypto,
});
const uuidPattern =
  /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;
const compiled = ts.transpileModule(
  fs.readFileSync("src/services/api.ts", "utf8"),
  {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
    },
  },
).outputText;
const mod = new Module("argus-mock-test");
// Fixture identity helper exists only in this test module, never in the app.
mod._compile(compiled + "\nexports.__fixture = {save};", "argus-mock-test.cjs");
const { api } = mod.exports;
const adminCredentials = {
  email: "admin@argus.dev",
  password: "ArgusDemo123!",
};
(async () => {
  await assert.rejects(api.users(), (e) => e.status === 401);
  await assert.rejects(
    api.login({ ...adminCredentials, password: "wrong" }),
    (e) => e.body.error.code === "INVALID_CREDENTIALS",
  );
  const adminSession = await api.login(adminCredentials);
  assert.match(adminSession.token, uuidPattern);
  await assert.rejects(api.users({ page: 0 }), (e) => e.status === 422);
  const users = await api.users({ page: 1, pageSize: 24 });
  assert.equal(users.pagination.total, 24);
  assert.equal(
    (await api.users({ search: "Maya", riskLevel: "low" })).pagination.total,
    1,
  );
  const u = users.data[0];
  await api.updateUser(u.id, "suspended");
  assert.equal((await api.user(u.id)).status, "suspended");
  await api.updateUser(u.id, "active");
  const links = await api.correlations();
  await api.updateCorrelation(links.data[0].id, "dismissed");
  assert.equal((await api.correlations()).data[0].status, "dismissed");
  const baseline = await api.analytics();
  assert.equal(
    baseline.decisions.reduce((sum, d) => sum + d.value, 0),
    baseline.couponRedemptions,
  );
  await api.logout();
  await assert.rejects(
    api.signup({
      firstName: " ",
      lastName: "Lee",
      email: "invalid@example.com",
      password: "TestPass123!",
    }),
    (e) => e.status === 422,
  );
  const noMiddle = await api.signup({
    firstName: "Jordan",
    lastName: "Lee",
    email: "jordan@example.com",
    password: "TestPass123!",
  });
  assert.equal(noMiddle.user.name, "Jordan Lee");
  assert.ok(!("middleNames" in noMiddle.user));
  assert.deepEqual(
    Object.keys(noMiddle).sort(),
    ["token", "user", "expiresAt"].sort(),
    "Signup returns only a session, never a coupon",
  );
  await api.logout();
  const session = await api.signup({
    firstName: "Test",
    middleNames: "Morgan Taylor",
    lastName: "Customer",
    email: "test@example.com",
    password: "TestPass123!",
  });
  assert.match(session.user.id, uuidPattern);
  assert.equal(session.user.name, "Test Morgan Taylor Customer");
  assert.equal(session.user.middleNames, "Morgan Taylor");
  assert.ok(!("riskLevel" in session.user));
  assert.ok(!("riskLevel" in (await api.me())));
  assert.ok(!("discount" in session));
  await assert.rejects(api.users(), (e) => e.status === 403);
  await assert.rejects(api.correlations(), (e) => e.status === 403);
  const shippingAddress = {
    line1: "123 Oak Street",
    city: "Chicago",
    region: "IL",
    postalCode: "60607",
    country: "US",
  };
  await assert.rejects(
    api.redeem({ shippingAddress: { ...shippingAddress, city: "" } }),
    (e) => e.status === 422,
  );
  await assert.rejects(
    api.redeem({ shippingAddress, couponCode: "WELCOME20" }),
    (e) => e.status === 422,
  );
  // All outcomes are based on internal account fixtures, never customer-entered codes.
  for (const [riskLevel, decision] of [
    ["low", "approved"],
    ["medium", "review"],
    ["high", "rejected"],
    ["high", "rejected"],
  ]) {
    const user = users.data.find(
      (u) => u.riskLevel === riskLevel && u.status === "active",
    );
    assert.ok(user);
    mod.exports.__fixture.save(user);
    const result = await api.redeem({ shippingAddress });
    assert.match(result.id, uuidPattern);
    assert.equal(result.decision, decision);
    assert.equal("couponCode" in result, decision === "approved");
    if (decision === "approved")
      assert.match(result.couponCode, /^ARGUS-[A-F0-9]{12}$/);
    for (const field of ["riskLevel", "evidence", "confidence", "userId"])
      assert.ok(!(field in result));
  }
  await api.logout();
  await api.login(adminCredentials);
  const updated = await api.analytics();
  assert.equal(updated.couponRedemptions, baseline.couponRedemptions + 4);
  const today = new Date().toISOString().slice(0, 10);
  for (const [decision, count] of [
    ["approved", 1],
    ["review", 1],
    ["rejected", 2],
  ]) {
    assert.equal(
      updated.series.find((d) => d.date === today)[decision],
      baseline.series.find((d) => d.date === today)[decision] + count,
    );
    assert.equal(
      updated.decisions.find((d) => d.name === decision).value,
      baseline.decisions.find((d) => d.name === decision).value + count,
    );
  }
  await api.logout();
  await assert.rejects(api.me(), (e) => e.status === 401);
  await assert.rejects(
    api.redeem({ shippingAddress }),
    (e) => e.status === 401,
  );
  console.log(
    `[${withoutRandomUUID ? "without randomUUID" : "native crypto"}] PASS: auth, name fields, no coupon on signup, shipping-only redemption, all decisions, customer privacy, admin actions, filters, and analytics.`,
  );
})().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
