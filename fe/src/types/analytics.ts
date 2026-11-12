import type { Decision } from "./redemptions";

export interface Analytics {
  totalUsers: number;
  activeUsers: number;
  couponRedemptions: number;
  suspectedAbuse: number;
  rejectionRate: number;
  series: {
    date: string;
    approved: number;
    rejected: number;
    review: number;
  }[];
  decisions: {
    name: Decision;
    value: number;
  }[];
}
