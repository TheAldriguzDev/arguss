import type { RiskLevel } from "./risk";

export type Decision = "approved" | "rejected" | "review";

export interface ShippingAddress {
  line1: string;
  city: string;
  region: string;
  postalCode: string;
  country: string;
}

export interface RedeemRequest {
  couponCode: string;
  shippingAddress: ShippingAddress;
}

export interface CustomerRedemption {
  id: string;
  couponCode: string;
  decision: Decision;
  message: string;
  createdAt: string;
}

export interface Redemption extends CustomerRedemption {
  userId: string;
  userName: string;
  email: string;
  riskLevel: RiskLevel;
  discount: number;
}
