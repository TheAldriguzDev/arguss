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
  users: (q: ListQuery = {}) => request<Page<User>>(`/admin/users${search(q)}`),
  user: (value: string) => request<User>(`/admin/users/${id(value)}`),
  updateUser: (value: string, status: User["status"]) => request<User>(`/admin/users/${id(value)}`, "PATCH", { status }),
  risk: (value: string) => request<RiskAssessment>(`/admin/users/${id(value)}/risk`),
  redemptions: (q: ListQuery = {}) => request<Page<Redemption>>(`/admin/redemptions${search(q)}`),
  redeem: (body: RedeemRequest) => request<CustomerRedemption>("/redemptions", "POST", body),
  correlations: (q: ListQuery = {}) => request<Page<Correlation>>(`/admin/correlations${search(q)}`),
  updateCorrelation: (value: string, status: Correlation["status"]) => request<Correlation>(`/admin/correlations/${id(value)}`, "PATCH", { status }),
  analytics: () => request<Analytics>("/admin/analytics"),
};
