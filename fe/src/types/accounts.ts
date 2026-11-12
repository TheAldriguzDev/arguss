import type { RiskLevel } from "./risk";

export type Role = "admin" | "customer";

export interface PublicUser {
  id: string;
  name: string;
  firstName: string;
  lastName: string;
  middleNames?: string;
  email: string;
  role: Role;
  status: "active" | "suspended";
  createdAt: string;
  redemptions: number;
}

export interface User extends PublicUser {
  riskLevel: RiskLevel;
}
