export type RiskLevel = "low" | "medium" | "high";

export interface Correlation {
  id: string;
  accounts: {
    id: string;
    name: string;
    email: string;
  }[];
  riskLevel: RiskLevel;
  confidence: number;
  evidence: {
    type: "shipping_address" | "ip_address" | "redemption_pattern";
    description: string;
  }[];
  status: "open" | "dismissed";
  createdAt: string;
}

export interface RiskAssessment {
  userId: string;
  riskLevel: RiskLevel;
  assessedAt: string;
  summary: string;
}
