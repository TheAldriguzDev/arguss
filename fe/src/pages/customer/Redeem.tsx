import {
  ArrowRight,
  CheckCircle2,
  Clock,
  XCircle,
  Loader2,
  ShieldCheck,
  Ticket,
} from "lucide-react";
import { useState, type FormEvent } from "react";
import { api, ApiError } from "../../services/api";
import type { RedemptionResult } from "../../types";
import { Badge } from "../../components/shared";

interface RedeemProps {
  token: string | null;
  onSessionExpired: () => void;
}

export function Redeem({ token, onSessionExpired }: RedeemProps) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<RedemptionResult | null>(null);
  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    // Clear the previous decision so it cannot be mistaken for this request.
    setBusy(true);
    setError("");
    setResult(null);
    try {
      // Send the shipping address; only the backend determines the outcome.
      const response = await api.redeem(
        {
          shippingAddress: {
            line1: String(form.get("line1")).trim(),
            city: String(form.get("city")).trim(),
            region: String(form.get("region")).trim(),
            postalCode: String(form.get("postalCode")).trim(),
            country: String(form.get("country")),
          },
        },
        token,
      );
      // Display the response as received, without calculating a risk decision.
      setResult(response);
    } catch (error) {
      // A 401 invalidates this session; rejection is a normal decision, not an error.
      if (error instanceof ApiError && error.status === 401) {
        onSessionExpired();
        return;
      }
      setError(
        error instanceof Error
          ? error.message
          : "Unable to submit your request.",
      );
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <div className="page-heading">
        <div className="eyebrow">YOUR NEXT GREAT OFFER</div>
        <h1>Redeem a coupon</h1>
        <p>Enter your shipping information to request a coupon.</p>
      </div>
      <div className="redeem-layout">
        <section className="card">
          <div className="card-heading">
            <div>
              <h2>Redemption details</h2>
              <p>Complete the form to check your eligibility.</p>
            </div>
            <Ticket size={22} className="muted" />
          </div>
          <form
            className="redeem-form"
            onSubmit={handleSubmit}
            aria-busy={busy}
          >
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
            <button type="submit" className="button primary" disabled={busy}>
              {busy ? (
                <Loader2 size={16} className="spin" />
              ) : (
                <ShieldCheck size={16} />
              )}
              {busy ? "Checking eligibility…" : "Redeem coupon"}
              <ArrowRight size={15} />
            </button>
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
              <XCircle size={16} className="rejected-icon" />
              Rejected: no coupon code is issued
            </div>
            <div>
              <Clock size={16} className="review-icon" />
              Review required: a decision is pending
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
              {result.decision === "approved" && result.grantedCode && (
                <div className="issued-code">
                  <code aria-label="Your coupon code">
                    {result.grantedCode}
                  </code>
                </div>
              )}
              <small>Reference: {result.id}</small>
            </section>
          )}
        </aside>
      </div>
    </>
  );
}
