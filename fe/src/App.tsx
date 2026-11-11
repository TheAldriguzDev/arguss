import { Moon, Sun } from "lucide-react";
import { useEffect, useState } from "react";
import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom";
import { Shell } from "./components/Shell";
import { AuthPage } from "./pages/auth/AuthPage";
import { Redeem } from "./pages/customer/Redeem";
import { api, ApiError, isMockMode } from "./services/api";
import type { Session } from "./types";

export function App() {
  // User data and bearer tokens stay in memory. The backend's HttpOnly cookie
  // restores access after reload without exposing its value to JavaScript.
  const [session, setSession] = useState<Session | null>(null);
  const [sessionMessage, setSessionMessage] = useState("");
  const [restoringSession, setRestoringSession] = useState(!isMockMode);
  const [dark, setDark] = useState(
    () => localStorage.getItem("argus-theme") === "dark",
  );

  useEffect(() => {
    if (isMockMode) return;
    let cancelled = false;
    // Ask Flask to verify the HttpOnly session cookie before choosing a route.
    api
      .me()
      .then((user) => {
        if (!cancelled) setSession({ user, token: null });
      })
      .catch((error) => {
        if (cancelled) return;
        // A 401 simply means this visitor needs to sign in. Surface other failures.
        if (!(error instanceof ApiError && error.status === 401)) {
          setSessionMessage(
            error instanceof Error
              ? error.message
              : "Unable to restore your session.",
          );
        }
      })
      .finally(() => {
        if (!cancelled) setRestoringSession(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  // Theme preference is the only application data saved in local storage.
  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark);
    localStorage.setItem("argus-theme", dark ? "dark" : "light");
  }, [dark]);

  function handleAuthenticated(newSession: Session) {
    // Both auth forms receive a backend-issued session and open redemption.
    setSessionMessage("");
    setSession(newSession);
  }

  function handleSessionEnded(message = "") {
    // Clearing the session immediately protects the redemption route again.
    setSession(null);
    setSessionMessage(message);
  }

  if (restoringSession) {
    return (
      <div className="session-loading" role="status">
        Checking your session…
      </div>
    );
  }

  return (
    <BrowserRouter>
      {isMockMode && (
        <div className="demo-banner" role="status">
          Demo mode · Fixed sample responses · No account is created
        </div>
      )}
      <Routes>
        <Route
          path="/login"
          element={
            session ? (
              <Navigate to="/redeem" replace />
            ) : (
              <AuthPage
                key="login"
                onAuthenticated={handleAuthenticated}
                notice={sessionMessage}
              />
            )
          }
        />
        <Route
          path="/signup"
          element={
            session ? (
              <Navigate to="/redeem" replace />
            ) : (
              <AuthPage
                key="signup"
                signup
                onAuthenticated={handleAuthenticated}
              />
            )
          }
        />
        <Route
          path="/redeem"
          element={
            session ? (
              <Shell
                session={session}
                dark={dark}
                onToggleTheme={() => setDark(!dark)}
                onSessionEnded={handleSessionEnded}
              >
                <Redeem
                  token={session.token}
                  onSessionExpired={() =>
                    handleSessionEnded(
                      "Your session has expired. Please sign in again.",
                    )
                  }
                />
              </Shell>
            ) : (
              <Navigate to="/login" replace />
            )
          }
        />
        <Route
          path="*"
          element={<Navigate to={session ? "/redeem" : "/login"} replace />}
        />
      </Routes>
      {!session && (
        <button
          type="button"
          className="auth-theme"
          aria-label={dark ? "Switch to light mode" : "Switch to dark mode"}
          onClick={() => setDark(!dark)}
        >
          {dark ? <Sun size={19} /> : <Moon size={19} />}
        </button>
      )}
    </BrowserRouter>
  );
}
