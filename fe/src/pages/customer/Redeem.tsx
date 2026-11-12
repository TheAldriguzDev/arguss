import {
  ArrowRight,
  CheckCircle2,
  Loader2,
  ShieldCheck,
  Ticket,
} from "lucide-react";
import React, { useContext, useState } from "react";
import { Button } from "../../components/ui/button";
import { api } from "../../services/api";
import type { CustomerRedemption } from "../../types/redemptions";
import { Badge, PageHeading } from "../../components/shared";
import { Toast } from "../../context";
export function Redeem() {
  const [busy, sb] = useState(false),
    [error, se] = useState(""),
    [result, sr] = useState<CustomerRedemption | null>(null);
  const toast = useContext(Toast);
  async function submit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    sb(true);
    se("");
    sr(null);
    try {
      const r = await api.redeem({
        couponCode: String(f.get("couponCode")).trim().toUpperCase(),
        shippingAddress: {
          line1: String(f.get("line1")),
          city: String(f.get("city")),
          region: String(f.get("region")),
          postalCode: String(f.get("postalCode")),
          country: String(f.get("country")),
        },
      });
      sr(r);
      toast("Redemption decision received");
    } catch (e) {
      se((e as Error).message);
    } finally {
      sb(false);
    }
  }
  return (
    <>
      <PageHeading
        eyebrow="YOUR NEXT GREAT OFFER"
        title="Redeem a coupon"
        description="Apply your offer securely in just a few steps."
      />
      <div className="redeem-layout">
        <section className="card">
          <div className="card-heading">
            <div>
              <h2>Coupon details</h2>
              <p>Enter your code and shipping information.</p>
            </div>
            <Ticket size={22} className="muted" />
          </div>
          <form className="redeem-form" onSubmit={submit}>
            <label>
              Coupon code
              <input
                name="couponCode"
                placeholder="e.g. WELCOME20"
                required
                pattern="[A-Za-z0-9-]{3,32}"
                maxLength={32}
              />
            </label>
            <div className="form-divider" />
            <h3>Shipping address</h3>
            <label>
              Street address
              <input
                name="line1"
                placeholder="123 Oak Street"
                required
                minLength={3}
                maxLength={120}
                autoComplete="address-line1"
              />
            </label>
            <div className="form-row">
              <label>
                City
                <input
                  name="city"
                  placeholder="Chicago"
                  required
                  minLength={2}
                  maxLength={80}
                  autoComplete="address-level2"
                />
              </label>
              <label>
                State / region
                <input
                  name="region"
                  placeholder="IL"
                  required
                  minLength={2}
                  maxLength={80}
                  autoComplete="address-level1"
                />
              </label>
            </div>
            <div className="form-row">
              <label>
                Postal code
                <input
                  name="postalCode"
                  placeholder="60607"
                  required
                  minLength={3}
                  maxLength={20}
                  autoComplete="postal-code"
                />
              </label>
              <label>
                Country
                <select name="country" autoComplete="country">
                  <option value="US">United States</option>
                  <option value="CA">Canada</option>
                  <option value="GB">United Kingdom</option>
                </select>
              </label>
            </div>
            {error && (
              <p className="form-error" role="alert">
                {error}
              </p>
            )}
            <Button disabled={busy}>
              {busy ? (
                <Loader2 size={16} className="spin" />
              ) : (
                <ShieldCheck size={16} />
              )}{" "}
              {busy ? "Checking your coupon…" : "Redeem coupon"}
              <ArrowRight size={15} />
            </Button>
          </form>
        </section>
        <aside>
          <section className="card redemption-info">
            <div className="large-icon">
              <ShieldCheck size={28} />
            </div>
            <h2>Redemption decisions</h2>
            <p>
              Your coupon request can be approved, rejected, or referred for
              review.
            </p>
            <div>
              <CheckCircle2 size={16} />
              Approved: the coupon can be applied
            </div>
            <div>
              <CheckCircle2 size={16} />
              Rejected: the coupon cannot be applied
            </div>
            <div>
              <CheckCircle2 size={16} />
              In review: a decision is pending
            </div>
          </section>
          {result && (
            <section className={`card result ${result.decision}`} role="status">
              <Badge value={result.decision} />
              <h2>
                {result.decision === "approved"
                  ? "You’re all set!"
                  : result.decision === "review"
                    ? "We’re taking a closer look"
                    : "Coupon not applied"}
              </h2>
              <p>{result.message}</p>
              <small>Reference: {result.id.slice(0, 13)}</small>
            </section>
          )}
        </aside>
      </div>
    </>
  );
}
