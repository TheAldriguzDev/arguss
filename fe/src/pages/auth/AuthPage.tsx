import { AlertTriangle, ArrowRight, Loader2, ShieldCheck } from "lucide-react";
import React, { useContext, useState } from "react";
import { Link, Navigate, useNavigate } from "react-router-dom";
import { Button } from "../../components/ui/button";
import { api } from "../../services/api";
import { Logo } from "../../components/shared";
import { Auth } from "../../context";
export function AuthPage({ signup = false }: { signup?: boolean }) {
  const { user, setUser } = useContext(Auth);
  const navigate = useNavigate();
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  if (user)
    return <Navigate to={user.role === "admin" ? "/" : "/redeem"} replace />;
  async function submit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    setBusy(true);
    setError("");
    try {
      const input = {
        firstName: String(f.get("firstName") || ""),
        middleNames: String(f.get("middleNames") || ""),
        lastName: String(f.get("lastName") || ""),
        email: String(f.get("email")),
        password: String(f.get("password")),
      };
      const s = await (signup ? api.signup(input) : api.login(input));
      setUser(s.user);
      navigate(s.user.role === "admin" ? "/" : "/redeem");
    } catch (e) {
      setError((e as Error).message);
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
            Review linked accounts and coupon redemption activity to investigate
            potential discount-code abuse.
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
              ? "Create an account to redeem your discount codes."
              : "Sign in to your account to continue."}
          </p>
          <form onSubmit={submit}>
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
                autoComplete="email"
              />
            </label>
            <label>
              Password
              <input
                name="password"
                type="password"
                placeholder="Enter your password"
                required
                minLength={8}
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
            <Button disabled={busy} className="full">
              {busy ? <Loader2 className="spin" size={16} /> : null}
              {signup ? "Create account" : "Sign in"}
              <ArrowRight size={16} />
            </Button>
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
