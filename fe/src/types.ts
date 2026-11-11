// These types describe the JSON exchanged with the backend.
export interface User {
  id: string;
  firstName: string;
  middleNames?: string;
  lastName: string;
  email: string;
  name: string;
  role: "customer" | "admin";
  status: "active" | "suspended";
  createdAt: string;
  redemptions: number;
  riskLevel?: "unassessed" | "low" | "medium" | "high";
}

export interface LoginRequest {
  email: string;
  password: string;
}

export interface SignupRequest extends LoginRequest {
  firstName: string;
  middleNames?: string;
  lastName: string;
}

export interface Session {
  // Login/signup return a token. Cookie restoration uses null locally because
  // the HttpOnly cookie is intentionally unavailable to JavaScript.
  token: string | null;
  expiresAt?: string;
  user: User;
}

export interface RedeemRequest {
  shippingAddress: {
    line1: string;
    city: string;
    region: string;
    postalCode: string;
    country: string;
  };
}

export type Decision = "approved" | "rejected" | "review";

export interface RedemptionResult {
  id: string;
  decision: Decision;
  message: string;
  // couponCode identifies the requested promotion; only grantedCode is issued.
  couponCode: string;
  grantedCode?: string;
  expiresAt?: string;
  createdAt: string;
}

export interface ApiErrorBody {
  error: {
    code: string;
    message: string;
    fields?: Record<string, string>;
    requestId?: string;
  };
}
