import {
  AlertTriangle,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clock,
  Loader2,
  Lock,
  Search,
  ShieldCheck,
  Ticket,
  X,
  XCircle,
} from "lucide-react";
import React from "react";
import { Link } from "react-router-dom";
import { Button } from "../components/ui/button";
import type { Page } from "../types/api";
import type { Redemption } from "../types/redemptions";
export const fmt = (n: number) => n.toLocaleString();
export function Badge({ value }: { value: string }) {
  const Icon =
    value === "approved" || value === "active"
      ? CheckCircle2
      : value === "rejected" || value === "high" || value === "suspended"
        ? XCircle
        : value === "review" || value === "medium"
          ? Clock
          : ShieldCheck;
  return (
    <span className={`badge ${value}`}>
      <Icon size={12} />
      {(
        {
          review: "In review",
          low: "Low risk",
          medium: "Medium risk",
          high: "High risk",
        } as Record<string, string>
      )[value] || value.charAt(0).toUpperCase() + value.slice(1)}
    </span>
  );
}
export function Avatar({ name }: { name: string }) {
  return (
    <span className={"avatar tone" + (name.length % 4)}>
      {name
        .split(" ")
        .map((n) => n[0])
        .slice(0, 2)
        .join("")}
    </span>
  );
}
export function Empty() {
  return (
    <div className="empty">
      <Search size={28} />
      <h3>No matching results</h3>
      <p>Try another search or adjust your filters.</p>
    </div>
  );
}
export function Loading() {
  return (
    <div className="loading" role="status">
      <Loader2 className="spin" /> Loading account intelligence…
    </div>
  );
}
export function ErrorState({
  message,
  retry,
}: {
  message: string;
  retry: () => void;
}) {
  return (
    <div className="empty">
      <AlertTriangle />
      <h3>Unable to load data</h3>
      <p>{message}</p>
      <Button onClick={retry}>Try again</Button>
    </div>
  );
}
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
export function Denied() {
  return (
    <div className="empty">
      <Lock />
      <h2>Administrator access required</h2>
      <Link to="/redeem">Go to coupon redemption</Link>
    </div>
  );
}
export function PageHeading({
  eyebrow,
  title,
  description,
  children,
}: {
  eyebrow: string;
  title: string;
  description: string;
  children?: React.ReactNode;
}) {
  return (
    <div className="page-heading">
      <div>
        <div className="eyebrow">{eyebrow}</div>
        <h1>{title}</h1>
        <p>{description}</p>
      </div>
      <div className="heading-actions">{children}</div>
    </div>
  );
}
export function RedemptionTable({ rows }: { rows: Redemption[] }) {
  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr>
            <th>ACCOUNT</th>
            <th>COUPON CODE</th>
            <th>RISK LEVEL</th>
            <th>DECISION</th>
            <th>REDEEMED AT</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.id}>
              <td>
                <div className="account-cell">
                  <Avatar name={r.userName} />
                  <div>
                    <strong>{r.userName}</strong>
                    <small>{r.email}</small>
                  </div>
                </div>
              </td>
              <td>
                {r.couponCode ? (
                  <span className="coupon">
                    <Ticket size={12} />
                    {r.couponCode}
                  </span>
                ) : (
                  <span className="muted">Not issued</span>
                )}
              </td>
              <td>
                <Badge value={r.riskLevel} />
              </td>
              <td>
                <Badge value={r.decision} />
              </td>
              <td className="muted">
                {new Date(r.createdAt).toLocaleDateString("en-US", {
                  month: "short",
                  day: "numeric",
                })}
                ,{" "}
                <span className="time">
                  {new Date(r.createdAt).toLocaleTimeString("en-US", {
                    hour: "2-digit",
                    minute: "2-digit",
                  })}
                </span>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {!rows.length && <Empty />}
    </div>
  );
}
export function Filters({
  search,
  setSearch,
  risk,
  setRisk,
  children,
}: {
  search: string;
  setSearch: (s: string) => void;
  risk: string;
  setRisk: (s: string) => void;
  children?: React.ReactNode;
}) {
  return (
    <div className="filters">
      <div className="search-box">
        <Search size={16} />
        <input
          aria-label="Search records"
          placeholder="Search by name, email or coupon…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
        {search && (
          <button aria-label="Clear search" onClick={() => setSearch("")}>
            <X size={14} />
          </button>
        )}
      </div>
      <select
        aria-label="Filter by risk level"
        value={risk}
        onChange={(e) => setRisk(e.target.value)}
      >
        <option value="">All risk levels</option>
        <option value="low">Low risk</option>
        <option value="medium">Medium risk</option>
        <option value="high">High risk</option>
      </select>
      {children}
    </div>
  );
}
export function Pagination({
  pagination: p,
  onChange,
}: {
  pagination: Page<unknown>["pagination"];
  onChange: (n: number) => void;
}) {
  return (
    <div className="pagination">
      <span>
        {p.total
          ? `${(p.page - 1) * p.pageSize + 1}–${Math.min(p.page * p.pageSize, p.total)}`
          : "0"}{" "}
        of {p.total} results
      </span>
      <div>
        <Button
          variant="outline"
          size="sm"
          disabled={p.page <= 1}
          onClick={() => onChange(p.page - 1)}
        >
          <ChevronLeft size={14} />
          Previous
        </Button>
        <span>
          Page {p.page} of {p.totalPages || 1}
        </span>
        <Button
          variant="outline"
          size="sm"
          disabled={p.page >= p.totalPages}
          onClick={() => onChange(p.page + 1)}
        >
          Next
          <ChevronRight size={14} />
        </Button>
      </div>
    </div>
  );
}
