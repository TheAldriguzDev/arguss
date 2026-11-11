import type { Analytics } from "../types/analytics";
import type { ApiErrorBody, ListQuery, Page } from "../types/api";
import type { Correlation, RiskAssessment } from "../types/risk";
import type { Credentials, Session, SignupRequest } from "../types/auth";
import type {
  CustomerRedemption,
  RedeemRequest,
  Redemption,
} from "../types/redemptions";
import type { User } from "../types/accounts";
/** Demo IDs only. Real session tokens must be issued by the backend.
 * randomUUID is unavailable on some HTTP LAN origins; getRandomValues is supported there.
 */
function createMockId(): string {
  if (typeof globalThis.crypto.randomUUID === "function") {
    return globalThis.crypto.randomUUID();
  }
  const bytes = globalThis.crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = Array.from(bytes, (byte) =>
    byte.toString(16).padStart(2, "0"),
  ).join("");
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

export class ApiError extends Error {
  constructor(
    public status: number,
    public body: ApiErrorBody,
  ) {
    super(body.error.message);
  }
}
const fail = (
  status: number,
  code: ApiErrorBody["error"]["code"],
  message: string,
): never => {
  if (code === "UNAUTHENTICATED") {
    session = null;
    sessionStorage.removeItem("argus-session");
    if (typeof window !== "undefined")
      window.dispatchEvent(new Event("argus:session-expired"));
  }
  throw new ApiError(status, {
    error: { code, message, requestId: createMockId() },
  });
};
const wait = () => new Promise((r) => setTimeout(r, 350));
const names = [
  "Maya Chen",
  "James Wilson",
  "Jamie Wilson",
  "Olivia Martinez",
  "Noah Thompson",
  "Emma Davis",
  "Liam Anderson",
  "Sophia Kim",
  "Ethan Brooks",
  "Isabella Garcia",
  "Lucas Patel",
  "Amelia Wright",
  "Oliver Scott",
  "Ava Robinson",
  "William Clark",
  "Charlotte Lewis",
  "Benjamin Young",
  "Mia Walker",
  "Henry Hall",
  "Harper Allen",
  "Jack King",
  "Evelyn Green",
  "Leo Baker",
  "Abigail Adams",
];
let users: User[] = names.map((name, i) => ({
  id: `usr_${String(i + 1).padStart(3, "0")}`,
  name,
  firstName: name.split(" ")[0],
  lastName: name.split(" ").slice(1).join(" "),
  email:
    name.toLowerCase().replace(" ", ".") +
    "@" +
    (i % 3 ? "gmail.com" : "outlook.com"),
  role: "customer",
  status: i === 5 ? "suspended" : "active",
  createdAt: new Date(
    Date.UTC(2026, 10, 11 - Math.floor(i / 3), 9),
  ).toISOString(),
  redemptions: 3 + (i % 9),
  riskLevel: i % 5 === 1 ? "high" : i % 4 === 2 ? "medium" : "low",
}));
const admin: User = {
  id: "usr_admin",
  name: "Alex Morgan",
  firstName: "Alex",
  lastName: "Morgan",
  email: "admin@argus.dev",
  role: "admin",
  status: "active",
  createdAt: "2026-10-01T00:00:00.000Z",
  redemptions: 0,
  riskLevel: "low",
};
let redemptions: Redemption[] = users.map((u, i) => ({
  id: `rdm_${1048 - i}`,
  userId: u.id,
  userName: u.name,
  email: u.email,
  couponCode: ["WELCOME20", "FALL25", "FIRSTORDER", "SAVE15"][i % 4],
  decision:
    u.riskLevel === "high"
      ? "rejected"
      : u.riskLevel === "medium"
        ? "review"
        : "approved",
  riskLevel: u.riskLevel!,
  discount: [20, 25, 10, 15][i % 4],
  message: "Redemption processed.",
  createdAt: new Date(Date.UTC(2026, 10, 11, 16, 48 - i * 17)).toISOString(),
}));
let correlations: Correlation[] = [0, 1, 2, 3].map((n) => ({
  id: `cor_0${n + 1}`,
  accounts: users
    .slice(n * 3 + 1, n * 3 + 3)
    .map(({ id, name, email }) => ({ id, name, email })),
  riskLevel: n % 2 ? "medium" : "high",
  confidence: 96 - n * 7,
  evidence: [
    {
      type: "shipping_address",
      description: "Same normalized shipping address",
    },
    {
      type: "ip_address",
      description: `Shared network across ${4 + n} sessions`,
    },
    {
      type: "redemption_pattern",
      description: "Similar coupon redemption activity",
    },
  ],
  status: "open",
  createdAt: "2026-11-11T15:00:00.000Z",
}));
const passwords = new Map<string, string>([[admin.email, "ArgusDemo123!"]]);
let session: Session | null = null;
try {
  session = JSON.parse(sessionStorage.getItem("argus-session") || "null");
} catch {
  /* invalid saved state */
}
function current() {
  if (!session || Date.parse(session.expiresAt) < Date.now())
    return fail(
      401,
      "UNAUTHENTICATED",
      "Your session has expired. Please sign in.",
    );
  const user = users.find((u) => u.id === session!.user.id) || session.user;
  if (user.status === "suspended")
    return fail(403, "FORBIDDEN", "This account is suspended.");
  return user;
}
function guard() {
  if (current().role !== "admin")
    fail(403, "FORBIDDEN", "Administrator access required.");
}
function save(user: User): Session {
  const { riskLevel, ...publicUser } = user;
  session = {
    token: createMockId(),
    user: user.role === "admin" ? user : publicUser,
    expiresAt: new Date(Date.now() + 3600000).toISOString(),
  };
  sessionStorage.setItem("argus-session", JSON.stringify(session));
  return session;
}
function page<T>(items: T[], q: ListQuery = {}): Page<T> {
  const p = q.page ?? 1,
    size = q.pageSize ?? 10;
  if (
    !Number.isInteger(p) ||
    !Number.isInteger(size) ||
    p < 1 ||
    size < 1 ||
    size > 100 ||
    (q.search?.length ?? 0) > 120 ||
    (q.riskLevel && !["low", "medium", "high"].includes(q.riskLevel)) ||
    (q.decision && !["approved", "rejected", "review"].includes(q.decision)) ||
    (q.status && !["active", "suspended"].includes(q.status))
  )
    fail(422, "VALIDATION_ERROR", "Invalid pagination.");
  const filtered = [...items]
    .sort((a, b) => {
      const x = a as { createdAt: string; id: string },
        y = b as { createdAt: string; id: string };
      return y.createdAt.localeCompare(x.createdAt) || y.id.localeCompare(x.id);
    })
    .filter((x) => {
      const item = x as Record<string, unknown>;
      return (
        (!q.search ||
          JSON.stringify(x).toLowerCase().includes(q.search.toLowerCase())) &&
        (!q.riskLevel || item.riskLevel === q.riskLevel) &&
        (!q.status || item.status === q.status) &&
        (!q.decision || item.decision === q.decision)
      );
    });
  return {
    data: filtered.slice((p - 1) * size, p * size),
    pagination: {
      page: p,
      pageSize: size,
      total: filtered.length,
      totalPages: Math.ceil(filtered.length / size),
    },
  };
}
export const api = {
  async login(body: Credentials) {
    await wait();
    const user = [admin, ...users].find(
      (u) => u.email === body.email.trim().toLowerCase(),
    );
    if (!user || passwords.get(user.email) !== body.password)
      return fail(
        401,
        "INVALID_CREDENTIALS",
        "Email or password is incorrect.",
      );
    if (user.status === "suspended")
      return fail(403, "FORBIDDEN", "This account is suspended.");
    return save(user);
  },
  async signup(body: SignupRequest) {
    await wait();
    if (
      !body.firstName?.trim() ||
      body.firstName.trim().length > 80 ||
      !body.lastName?.trim() ||
      body.lastName.trim().length > 80 ||
      (body.middleNames?.trim().length ?? 0) > 160 ||
      body.email.length > 254 ||
      body.password.length > 128 ||
      !/^\S+@\S+\.\S+$/.test(body.email) ||
      body.password.length < 8
    )
      return fail(
        422,
        "VALIDATION_ERROR",
        "Enter your first and last name, a valid email, and a password of 8–128 characters.",
      );
    if (
      [admin, ...users].some((u) => u.email === body.email.trim().toLowerCase())
    )
      return fail(
        409,
        "EMAIL_EXISTS",
        "An account with this email already exists.",
      );
    const user: User = {
      id: createMockId(),
      name: [
        body.firstName.trim(),
        body.middleNames?.trim(),
        body.lastName.trim(),
      ]
        .filter(Boolean)
        .join(" "),
      firstName: body.firstName.trim(),
      lastName: body.lastName.trim(),
      ...(body.middleNames?.trim()
        ? { middleNames: body.middleNames.trim() }
        : {}),
      email: body.email.trim().toLowerCase(),
      role: "customer",
      status: "active",
      createdAt: new Date().toISOString(),
      redemptions: 0,
      riskLevel: "low",
    };
    users.unshift(user);
    passwords.set(user.email, body.password);
    return save(user);
  },
  async me() {
    await wait();
    const u = current();
    const { riskLevel, ...publicUser } = u as User;
    return u.role === "admin" ? u : publicUser;
  },
  async logout() {
    session = null;
    sessionStorage.removeItem("argus-session");
  },
  async users(q: ListQuery = {}) {
    await wait();
    guard();
    return page(users, q);
  },
  async user(id: string) {
    await wait();
    guard();
    return (
      users.find((u) => u.id === id) ||
      fail(404, "NOT_FOUND", "Account not found.")
    );
  },
  async updateUser(id: string, status: User["status"]) {
    await wait();
    guard();
    const u =
      users.find((u) => u.id === id) ||
      fail(404, "NOT_FOUND", "Account not found.");
    u.status = status;
    return { ...u };
  },
  async risk(id: string): Promise<RiskAssessment> {
    await wait();
    guard();
    const u =
      users.find((u) => u.id === id) ||
      fail(404, "NOT_FOUND", "Account not found.");
    return {
      userId: id,
      riskLevel: u.riskLevel!,
      assessedAt: new Date().toISOString(),
      summary:
        u.riskLevel === "low"
          ? "No unusual account activity detected."
          : "Multiple account associations require investigation.",
    };
  },
  async redemptions(q: ListQuery = {}) {
    await wait();
    guard();
    return page(redemptions, q);
  },
  async correlations(q: ListQuery = {}) {
    await wait();
    guard();
    return page(correlations, q);
  },
  async updateCorrelation(id: string, status: Correlation["status"]) {
    await wait();
    guard();
    const c =
      correlations.find((c) => c.id === id) ||
      fail(404, "NOT_FOUND", "Correlation not found.");
    const updated = { ...c, status };
    correlations = correlations.map((item) =>
      item.id === id ? updated : item,
    );
    return updated;
  },
  async redeem(body: RedeemRequest): Promise<CustomerRedemption> {
    await wait();
    const user = current();
    body = { ...body, couponCode: body.couponCode.trim().toUpperCase() };
    if (
      !/^[A-Z0-9-]{3,32}$/.test(body.couponCode) ||
      Object.values(body.shippingAddress).some((v) => !v.trim())
    )
      return fail(
        422,
        "VALIDATION_ERROR",
        "Enter a valid coupon code and complete shipping address.",
      );
    const decision = ["EXPIRED", "ABUSE"].includes(body.couponCode)
      ? "rejected"
      : body.couponCode === "REVIEW20"
        ? "review"
        : "approved";
    const result: CustomerRedemption = {
      id: createMockId(),
      couponCode: body.couponCode,
      decision,
      message:
        decision === "approved"
          ? "Your coupon has been applied successfully."
          : decision === "review"
            ? "Your redemption is pending review. No discount has been applied yet."
            : "This coupon cannot be applied. Please use another code or contact support.",
      createdAt: new Date().toISOString(),
    };
    redemptions.unshift({
      ...result,
      userId: user.id,
      userName: user.name,
      email: user.email,
      riskLevel:
        decision === "rejected"
          ? "high"
          : decision === "review"
            ? "medium"
            : "low",
      discount: 20,
    });
    const stored = users.find((u) => u.id === user.id);
    if (stored) stored.redemptions++;
    return result;
  },
  async analytics(): Promise<Analytics> {
    await wait();
    guard();
    const additions = redemptions.length - 24;
    return {
      totalUsers: 12846 + users.length - 24,
      activeUsers:
        10284 + users.filter((u) => u.status === "active").length - 23,
      couponRedemptions: 38291 + additions,
      suspectedAbuse: 148,
      rejectionRate: 4.8,
      series: Array.from({ length: 14 }, (_, i) => ({
        date: new Date(Date.now() - (13 - i) * 86400000)
          .toISOString()
          .slice(0, 10),
        approved: [
          760, 940, 810, 1160, 1030, 890, 1250, 1100, 1340, 1050, 1260, 1180,
          1410, 1290,
        ][i],
        rejected: 40 + i * 3,
        review: 18 + i * 2,
      })).map((day) => {
        const counts = { ...day };
        for (const redemption of redemptions.slice(0, additions)) {
          if (redemption.createdAt.slice(0, 10) === day.date)
            counts[redemption.decision]++;
        }
        return counts;
      }),
      decisions: [
        {
          name: "approved",
          value:
            35228 +
            redemptions
              .slice(0, additions)
              .filter((r) => r.decision === "approved").length,
        },
        {
          name: "rejected",
          value:
            1838 +
            redemptions
              .slice(0, additions)
              .filter((r) => r.decision === "rejected").length,
        },
        {
          name: "review",
          value:
            1225 +
            redemptions
              .slice(0, additions)
              .filter((r) => r.decision === "review").length,
        },
      ],
    };
  },
};
