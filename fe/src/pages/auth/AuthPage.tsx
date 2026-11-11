import { AlertTriangle, ArrowRight, Loader2, ShieldCheck } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { api } from "../../services/api";
import { Logo } from "../../components/shared";
import type { Session } from "../../types";

interface AuthPageProps {
  signup?: boolean;
  onAuthenticated: (session: Session) => void;
  notice?: string;
}

export function AuthPage({
  signup = false,
  onAuthenticated,
  notice,
}: AuthPageProps) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    // Clear the previous error and disable submission until this request finishes.
    setBusy(true);
    setError("");
    try {
      const credentials = {
        email: String(form.get("email")).trim(),
        password: String(form.get("password")),
      };
      let session: Session;
      // Send only the fields required by the selected authentication endpoint.
      if (signup) {
        const middleNames = String(form.get("middleNames") || "").trim();
        session = await api.signup({
          ...credentials,
          firstName: String(form.get("firstName")).trim(),
          lastName: String(form.get("lastName")).trim(),
          ...(middleNames ? { middleNames } : {}),
        });
      } else {
        session = await api.login(credentials);
      }
      // App stores the returned session in memory and opens the protected page.
      onAuthenticated(session);
    } catch (error) {
      setError(
        error instanceof Error
          ? error.message
          : "Unable to sign in. Please try again.",
      );
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="auth-page">
      <div className="auth-story">
        <Logo />
        <div>
          <span className="eyebrow">
            ACCOUNT CORRELATION & DISCOUNT CODE ABUSE
          </span>
          <h1>
            Understand account connections.
            <br />
            Identify discount abuse.
          </h1>
          <p>
            Secure account access and fair coupon redemption, with eligibility
            checked when you submit your request.
          </p>
          <div className="auth-orbit">
            <ShieldCheck size={82} />
            <span className="orbit one" />
            <span className="orbit two" />
          </div>
        </div>
      </div>
      <div className="auth-form">
        <span className="mobile-logo">
          <Logo />
        </span>
        <div className="auth-inner">
          <span className="eyebrow">WELCOME TO ARGUS</span>
          <h1>{signup ? "Create your account" : "Welcome back"}</h1>
          <p>
            {signup
              ? "Create an account to request a coupon."
              : "Sign in to your account to continue."}
          </p>
          {notice && (
            <p className="session-notice" role="status">
              {notice}
            </p>
          )}
          <form onSubmit={handleSubmit} aria-busy={busy}>
            {signup && (
              <>
                <div className="form-row">
                  <label>
                    First name
                    <input
                      name="firstName"
                      placeholder="Jordan"
                      required
                      minLength={1}
                      maxLength={80}
                      autoComplete="given-name"
                    />
                  </label>
                  <label>
                    Last name
                    <input
                      name="lastName"
                      placeholder="Lee"
                      required
                      minLength={1}
                      maxLength={80}
                      autoComplete="family-name"
                    />
                  </label>
                </div>
                <label>
                  Middle names <span className="field-optional">Optional</span>
                  <input
                    name="middleNames"
                    placeholder="Enter any middle names"
                    maxLength={160}
                    autoComplete="additional-name"
                  />
                </label>
              </>
            )}
            <label>
              Email address
              <input
                name="email"
                type="email"
                placeholder="you@company.com"
                required
                autoComplete="username"
                maxLength={254}
              />
            </label>
            <label>
              Password
              <input
                name="password"
                type="password"
                placeholder="Enter your password"
                required
                minLength={signup ? 8 : undefined}
                maxLength={128}
                autoComplete={signup ? "new-password" : "current-password"}
              />
            </label>
            {error && (
              <p className="form-error" role="alert">
                <AlertTriangle size={15} />
                {error}
              </p>
            )}
            <button
              type="submit"
              disabled={busy}
              className="button primary full"
            >
              {busy ? <Loader2 className="spin" size={16} /> : null}
              {signup ? "Create account" : "Sign in"}
              <ArrowRight size={16} />
            </button>
          </form>
          <p className="auth-switch">
            {signup ? "Already have an account?" : "New to Argus?"}{" "}
            <Link to={signup ? "/login" : "/signup"}>
              {signup ? "Sign in" : "Create an account"}
            </Link>
          </p>
        </div>
      </div>
    </div>
  );
}
