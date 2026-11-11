import type { Credentials, Session, SignupRequest } from "../types/auth";
import type { PublicUser, User } from "../types/accounts";
import type { ApiErrorBody, ListQuery, Page } from "../types/api";
import type { Analytics } from "../types/analytics";
import type { Correlation, RiskAssessment } from "../types/risk";
import type { CustomerRedemption, RedeemRequest, Redemption } from "../types/redemptions";

export class ApiError extends Error {
  constructor(public status: number, public body: ApiErrorBody) {
    super(body.error.message);
  }
}

// Tokens stay in memory. The HttpOnly cookie restores sessions after a reload.
let token: string | null = null;
if (typeof sessionStorage !== "undefined") sessionStorage.removeItem("argus-session");

async function request<T>(path: string, method = "GET", body?: unknown): Promise<T> {
  const response = await fetch(`/api${path}`, {
    method,
    credentials: "same-origin",
    headers: {
      ...(body === undefined ? {} : { "Content-Type": "application/json" }),
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  }).catch(() => { throw new Error("Cannot reach the backend. Check that Flask is running."); });
  if (response.status === 204) return undefined as T;
  const data = await response.json().catch(() => null);
  if (!response.ok) {
    const error: ApiErrorBody = data?.error ? data : {
      error: { code: "INTERNAL_ERROR", message: "Cannot load data from the backend. Please retry.", requestId: "" },
    };
    if (error.error.code === "UNAUTHENTICATED") {
      token = null;
      if (typeof window !== "undefined") window.dispatchEvent(new Event("argus:session-expired"));
    }
    throw new ApiError(response.status, error);
  }
  if (data === null) throw new Error("The backend returned an invalid response.");
  return data as T;
}

function search(q: ListQuery = {}) {
  const params = new URLSearchParams();
  Object.entries(q).forEach(([key, value]) => {
    if (value !== undefined && value !== "") params.set(key, String(value));
  });
  return params.size ? `?${params}` : "";
}
const id = encodeURIComponent;

export const api = {
  async login(body: Credentials) {
    const session = await request<Session>("/auth/login", "POST", { email: body.email, password: body.password });
    token = session.token;
    return session;
  },
  async signup(body: SignupRequest) {
    const session = await request<Session>("/auth/signup", "POST", body);
    token = session.token;
    return session;
  },
  me: () => request<PublicUser | User>("/auth/me"),
  async logout() {
    await request<void>("/auth/logout", "POST");
    token = null;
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
    if ("couponCode" in body)
      return fail(
        422,
        "VALIDATION_ERROR",
        "Do not supply a coupon code. Complete the shipping form to request one.",
      );
    const address = body.shippingAddress;
    const limits: Record<keyof typeof address, [number, number]> = {
      line1: [3, 120],
      city: [2, 80],
      region: [2, 80],
      postalCode: [3, 20],
      country: [2, 2],
    };
    if (
      !address ||
      Object.entries(limits).some(([key, [min, max]]) => {
        const value = address[key as keyof typeof address];
        return (
          typeof value !== "string" ||
          value.trim().length < min ||
          value.length > max
        );
      }) ||
      !/^[A-Z]{2}$/.test(address.country)
    )
      return fail(
        422,
        "VALIDATION_ERROR",
        "Enter a complete shipping address.",
      );
    const riskLevel = (user as User).riskLevel || "low";
    const decision =
      riskLevel === "high"
        ? "rejected"
        : riskLevel === "medium"
          ? "review"
          : "approved";
    const result: CustomerRedemption = {
      id: createMockId(),
      ...(decision === "approved"
        ? {
            couponCode:
              "ARGUS-" +
              createMockId().replace(/-/g, "").slice(0, 12).toUpperCase(),
          }
        : {}),
      decision,
      message:
        decision === "approved"
          ? "Your request was approved. Your coupon code is ready."
          : decision === "review"
            ? "Your redemption is pending review. No discount has been applied yet."
            : "This request is not eligible for a coupon. Contact support if you believe this is incorrect.",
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
