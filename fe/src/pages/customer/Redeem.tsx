import {
  ArrowRight,
  CheckCircle2,
  Loader2,
  ShieldCheck,
  Ticket,
} from "lucide-react";
import { useContext, useState, type FormEvent } from "react";
import { Button } from "../../components/ui/button";
import { api } from "../../services/api";
import type { CustomerRedemption } from "../../types/redemptions";
import { Badge, PageHeading } from "../../components/shared";
import { Toast } from "../../context";

export function Redeem() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<CustomerRedemption | null>(null);
  const notify = useContext(Toast);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setBusy(true);
    setError("");
    setResult(null);
    try {
      const response = await api.redeem({
        shippingAddress: {
          line1: String(form.get("line1")).trim(),
          city: String(form.get("city")).trim(),
          region: String(form.get("region")).trim(),
          postalCode: String(form.get("postalCode")).trim(),
          country: String(form.get("country")),
        },
      });
      setResult(response);
      notify("Redemption decision received");
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <PageHeading
        eyebrow="YOUR NEXT GREAT OFFER"
        title="Redeem a coupon"
        description="Enter your shipping information to request a coupon."
      />
      <div className="redeem-layout">
        <section className="card">
          <div className="card-heading">
            <div>
              <h2>Redemption details</h2>
              <p>Complete the form to check your eligibility.</p>
            </div>
            <Ticket size={22} className="muted" />
          </div>
          <form className="redeem-form" onSubmit={submit}>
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
              )}
              {busy ? "Checking eligibility…" : "Redeem coupon"}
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
            <p>Your request is checked when you submit this form.</p>
            <div>
              <CheckCircle2 size={16} />
              Approved: your coupon code is returned
            </div>
            <div>
              <CheckCircle2 size={16} />
              Rejected: no coupon code is issued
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
                  ? "Your coupon code is ready"
                  : result.decision === "review"
                    ? "Your request is under review"
                    : "Coupon request rejected"}
              </h2>
              <p>{result.message}</p>
              {result.couponCode && (
                <div className="issued-code">
                  <code aria-label="Your coupon code">{result.couponCode}</code>
                </div>
              )}
              <small>Reference: {result.id.slice(0, 13)}</small>
            </section>
          )}
        </aside>
      </div>
    </>
  );
}
