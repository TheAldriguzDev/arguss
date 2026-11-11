import { CheckCircle2, Clock, ShieldCheck, XCircle } from "lucide-react";
import type { Decision } from "../types";

// Small visual elements shared by the auth and redemption layouts.
export function Logo() {
  return (
    <div className="logo">
      <span>
        <ShieldCheck size={24} />
      </span>
      argus<span className="logo-dot">.</span>
    </div>
  );
}

export function Badge({ value }: { value: Decision }) {
  const labels = {
    approved: "Approved",
    rejected: "Rejected",
    review: "Review required",
  };
  const Icon =
    value === "approved"
      ? CheckCircle2
      : value === "rejected"
        ? XCircle
        : Clock;
  return (
    <span className={`badge ${value}`}>
      <Icon size={14} />
      {labels[value]}
    </span>
  );
}
