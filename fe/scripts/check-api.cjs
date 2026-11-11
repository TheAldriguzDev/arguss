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
const source = fs.readFileSync("src/services/api.ts", "utf8");
const compiled = ts.transpileModule(source, {
  compilerOptions: {
    module: ts.ModuleKind.CommonJS,
    target: ts.ScriptTarget.ES2022,
  },
}).outputText;
const mod = new Module("argus-mock-test");
mod._compile(compiled, "argus-mock-test.cjs");
const { api } = mod.exports;
(async () => {
  await assert.rejects(api.users(), (e) => e.status === 401);
  await assert.rejects(
    api.login({ email: "admin@argus.dev", password: "wrong" }),
    (e) => e.body.error.code === "INVALID_CREDENTIALS",
  );
  const adminSession = await api.login({
    email: "admin@argus.dev",
    password: "ArgusDemo123!",
  });
  assert.match(adminSession.token, uuidPattern);
  await assert.rejects(api.users({ page: 0 }), (e) => e.status === 422);
  const users = await api.users({ page: 1, pageSize: 8 });
  assert.equal(users.data.length, 8);
  assert.equal(users.pagination.total, 24);
  const filtered = await api.users({ search: "Maya", riskLevel: "low" });
  assert.equal(filtered.pagination.total, 1);
  const u = users.data[0];
  await api.updateUser(u.id, "suspended");
  assert.equal((await api.user(u.id)).status, "suspended");
  await api.updateUser(u.id, "active");
  const links = await api.correlations();
  await api.updateCorrelation(links.data[0].id, "dismissed");
  assert.equal((await api.correlations()).data[0].status, "dismissed");
  const a = await api.analytics();
  assert.equal(
    a.decisions.reduce((n, d) => n + d.value, 0),
    a.couponRedemptions,
  );
  await api.logout();
  await assert.rejects(
    api.signup({
      firstName: " ",
      lastName: "Lee",
      email: "invalid-name@example.com",
      password: "TestPass123!",
    }),
    (e) => e.status === 422,
  );
  const noMiddle = await api.signup({
    firstName: "Jordan",
    lastName: "Lee",
    email: "no-middle@example.com",
    password: "TestPass123!",
  });
  assert.equal(noMiddle.user.name, "Jordan Lee");
  assert.ok(!("middleNames" in noMiddle.user));
  await api.logout();
  const session = await api.signup({
    firstName: "Test",
    lastName: "Customer",
    middleNames: "Morgan Taylor",
    email: "test@example.com",
    password: "TestPass123!",
  });
  assert.match(session.user.id, uuidPattern);
  assert.equal(session.user.name, "Test Morgan Taylor Customer");
  assert.equal(session.user.middleNames, "Morgan Taylor");
  assert.equal(session.user.firstName, "Test");
  assert.equal(session.user.lastName, "Customer");
  assert.equal(session.user.role, "customer");
  assert.ok(!("riskLevel" in session.user));
  assert.ok(!("riskLevel" in (await api.me())));
  await assert.rejects(api.users(), (e) => e.status === 403);
  await assert.rejects(api.correlations(), (e) => e.status === 403);
  const shippingAddress = {
    line1: "123 Oak Street",
    city: "Chicago",
    region: "IL",
    postalCode: "60607",
    country: "US",
  };
  for (const [couponCode, decision] of [
    ["WELCOME20", "approved"],
    ["REVIEW20", "review"],
    ["EXPIRED", "rejected"],
    ["ABUSE", "rejected"],
  ]) {
    const r = await api.redeem({ couponCode, shippingAddress });
    assert.match(r.id, uuidPattern);
    assert.equal(r.decision, decision);
    assert.deepEqual(
      Object.keys(r).sort(),
      ["id", "couponCode", "decision", "message", "createdAt"].sort(),
    );
  }
  await assert.rejects(
    api.redeem({ couponCode: "!", shippingAddress }),
    (e) => e.status === 422,
  );
  await api.logout();
  await api.login({ email: "admin@argus.dev", password: "ArgusDemo123!" });
  const updated = await api.analytics();
  assert.equal(updated.couponRedemptions, a.couponRedemptions + 4);
  const today = new Date().toISOString().slice(0, 10);
  const before = a.series.find((day) => day.date === today);
  const after = updated.series.find((day) => day.date === today);
  assert.ok(before && after, "Analytics includes the current UTC day");
  for (const [decision, count] of [
    ["approved", 1],
    ["rejected", 2],
    ["review", 1],
  ]) {
    assert.equal(
      after[decision],
      before[decision] + count,
      `${decision} daily chart updates`,
    );
    assert.equal(
      updated.decisions.find((d) => d.name === decision).value,
      a.decisions.find((d) => d.name === decision).value + count,
    );
  }
  await api.logout();
  await assert.rejects(api.me(), (e) => e.status === 401);
  console.log(
    (withoutRandomUUID ? "[without randomUUID] " : "[native crypto] ") +
      "PASS: auth, roles, customer privacy, pagination, filters, account actions, correlations, analytics, all redemption decisions, and validation.",
  );
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
