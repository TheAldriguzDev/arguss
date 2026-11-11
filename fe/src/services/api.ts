import { mockApi } from "./mockApi";
import type {
  ApiErrorBody,
  LoginRequest,
  RedeemRequest,
  RedemptionResult,
  Session,
  SignupRequest,
  User,
} from "../types";

// Use the Vite/reverse proxy so Flask's session cookie stays on this origin.
// VITE_API_URL includes the /api prefix; backend secrets never belong here.
const apiUrl = (import.meta.env.VITE_API_URL || "/api").replace(/\/+$/, "");
export const isMockMode = import.meta.env.VITE_USE_MOCK_API === "true";

// Keep the HTTP status so the redemption page can handle an expired session.
export class ApiError extends Error {
  constructor(
    public status: number,
    public body: ApiErrorBody,
  ) {
    // Include validation details because Flask's summary asks users to check fields.
    const fieldMessages = Object.values(body.error.fields || {});
    super([body.error.message, ...fieldMessages].join(" "));
    this.name = "ApiError";
  }
}

// This small helper handles the shared HTTP steps. Endpoint bodies stay below
// so students can find exactly what each form sends to the backend.
async function request(path: string, options: RequestInit): Promise<unknown> {
  let response: Response;
  try {
    // Only this file makes network requests. A failed request never uses mocks.
    response = await fetch(`${apiUrl}${path}`, {
      ...options,
      // Flask sets an HttpOnly cookie on login/signup and accepts it after reload.
      credentials: "same-origin",
    });
  } catch {
    throw new Error(
      "Unable to reach the server. Check your connection and try again.",
    );
  }

  // Logout succeeds with an empty body; other endpoints return JSON.
  if (response.status === 204) return undefined;

  let data;
  try {
    data = await response.json();
  } catch {
    throw new ApiError(response.status, {
      error: {
        code: "INTERNAL_ERROR",
        message: "The server returned an unexpected response.",
      },
    });
  }
  if (!response.ok) {
    throw new ApiError(
      response.status,
      data?.error?.message
        ? data
        : {
            error: {
              code: "INTERNAL_ERROR",
              message: "The request failed. Please try again.",
            },
          },
    );
  }
  if (data === null || typeof data !== "object") {
    throw new ApiError(response.status, {
      error: {
        code: "INTERNAL_ERROR",
        message: "The server returned an unexpected response.",
      },
    });
  }
  return data;
}

export const api = {
  async signup(input: SignupRequest): Promise<Session> {
    if (isMockMode) return mockApi.signup();

    // The backend creates the account and issues the session token.
    return request("/auth/signup", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
    }) as Promise<Session>;
  },

  async login(input: LoginRequest): Promise<Session> {
    if (isMockMode) return mockApi.login();

    // Credentials go directly to the backend and are never stored here.
    return request("/auth/login", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
    }) as Promise<Session>;
  },

  async me(token: string | null = null): Promise<User> {
    if (isMockMode) return mockApi.me();

    return request("/auth/me", {
      method: "GET",
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    }) as Promise<User>;
  },

  async logout(token: string | null): Promise<void> {
    if (isMockMode) return mockApi.logout();
    // The backend revokes the token; App also clears its in-memory session.
    await request("/auth/logout", {
      method: "POST",
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
  },

  async redeem(
    input: RedeemRequest,
    token: string | null,
  ): Promise<RedemptionResult> {
    if (isMockMode) return mockApi.redeem();
    // Send only the address. The backend owns IDs, coupons, and all decisions.
    return request("/redemptions", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      body: JSON.stringify(input),
    }) as Promise<RedemptionResult>;
  },
};
