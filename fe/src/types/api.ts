import type { User } from "./accounts";
import type { Decision } from "./redemptions";
import type { RiskLevel } from "./risk";

export interface ListQuery {
  riskLevel?: RiskLevel;
  page?: number;
  pageSize?: number;
  search?: string;
  status?: User["status"];
  decision?: Decision;
}

export interface Page<T> {
  data: T[];
  pagination: {
    page: number;
    pageSize: number;
    total: number;
    totalPages: number;
  };
}

export interface ApiErrorBody {
  error: {
    code:
      | "UNAUTHENTICATED"
      | "FORBIDDEN"
      | "VALIDATION_ERROR"
      | "INVALID_CREDENTIALS"
      | "EMAIL_EXISTS"
      | "NOT_FOUND"
      | "RATE_LIMITED"
      | "INTERNAL_ERROR";
    message: string;
    fields?: Record<string, string>;
    requestId: string;
  };
}
