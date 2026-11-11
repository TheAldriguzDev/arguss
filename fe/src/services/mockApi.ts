import type { Decision, RedemptionResult, Session } from "../types";

// Fixed fixtures preview the UI only. They do not validate credentials, save
// accounts, generate coupons, or decide eligibility from personal information.
const demoSession: Session = {
  token: "demo-session-only",
  expiresAt: "2026-11-11T18:00:00.000Z",
  user: {
    id: "demo-user",
    firstName: "Jordan",
    lastName: "Lee",
    email: "jordan@example.com",
    name: "Jordan Lee",
    role: "customer",
    status: "active",
    createdAt: "2026-11-11T17:00:00.000Z",
    redemptions: 0,
  },
};

const redemptionResults: Record<Decision, RedemptionResult> = {
  approved: {
    id: "demo-redemption-approved",
    decision: "approved",
    message: "Your request was approved. Your coupon code is ready.",
    couponCode: "DEMO-PROMOTION",
    grantedCode: "ARGUS-DEMO-ONLY",
    expiresAt: "2026-11-18T17:00:00.000Z",
    createdAt: "2026-11-11T17:00:00.000Z",
  },
  rejected: {
    id: "demo-redemption-rejected",
    couponCode: "DEMO-PROMOTION",
    decision: "rejected",
    message: "This request is not eligible for a coupon.",
    createdAt: "2026-11-11T17:00:00.000Z",
  },
  review: {
    id: "demo-redemption-review",
    couponCode: "DEMO-PROMOTION",
    decision: "review",
    message: "Your request requires review. No coupon has been issued yet.",
    createdAt: "2026-11-11T17:00:00.000Z",
  },
};

export const mockApi = {
  async login(): Promise<Session> {
    return demoSession;
  },
  async signup(): Promise<Session> {
    return demoSession;
  },
  async me() {
    return demoSession.user;
  },
  async logout(): Promise<void> {
    // There is no real session to revoke in the UI preview.
  },
  async redeem(): Promise<RedemptionResult> {
    // Choose a fixture through configuration, never through fraud rules.
    const decision: string = import.meta.env.VITE_MOCK_DECISION || "approved";
    if (
      decision !== "approved" &&
      decision !== "rejected" &&
      decision !== "review"
    ) {
      throw new Error(
        "VITE_MOCK_DECISION must be approved, rejected, or review.",
      );
    }
    return redemptionResults[decision];
  },
};
