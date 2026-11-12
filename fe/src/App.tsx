import { Sun, Moon } from "lucide-react";
import { CheckCircle2, X } from "lucide-react";
import React, { useEffect, useState } from "react";
import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom";
import { Loading } from "./components/shared";
import { Shell } from "./components/Shell";
import { Auth, Toast } from "./context";
import { AuthPage } from "./pages/auth/AuthPage";
import { api } from "./services/api";
import type { PublicUser } from "./types/accounts";
export function App() {
  useEffect(() => {
    const expired = () => setUser(null);
    window.addEventListener("argus:session-expired", expired);
    return () => window.removeEventListener("argus:session-expired", expired);
  }, []);
  const [user, setUser] = useState<PublicUser | null>(null),
    [ready, setReady] = useState(false),
    [toast, setToast] = useState("");
  const [dark, setDark] = useState(
    () => localStorage.getItem("argus-theme") === "dark",
  );
  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark);
    localStorage.setItem("argus-theme", dark ? "dark" : "light");
  }, [dark]);
  useEffect(() => {
    api
      .me()
      .then(setUser)
      .catch(() => {})
      .finally(() => setReady(true));
  }, []);
  useEffect(() => {
    if (toast) {
      const timer = setTimeout(() => setToast(""), 4200);
      return () => clearTimeout(timer);
    }
  }, [toast]);
  if (!ready) return <Loading />;
  return (
    <Auth.Provider value={{ user, setUser }}>
      <Toast.Provider value={setToast}>
        <BrowserRouter>
          <Routes>
            <Route path="/login" element={<AuthPage />} />
            <Route path="/signup" element={<AuthPage signup />} />
            <Route
              path="/*"
              element={
                user ? (
                  <Shell dark={dark} toggle={() => setDark(!dark)} />
                ) : (
                  <Navigate to="/login" replace />
                )
              }
            />
          </Routes>
        </BrowserRouter>
        {!user && (
          <button
            className="auth-theme"
            aria-label={dark ? "Switch to light mode" : "Switch to dark mode"}
            onClick={() => setDark(!dark)}
          >
            {dark ? <Sun size={19} /> : <Moon size={19} />}
          </button>
        )}
        {toast && (
          <div className="toast" role="status">
            <CheckCircle2 size={18} />
            {toast}
            <button
              aria-label="Dismiss notification"
              onClick={() => setToast("")}
            >
              <X size={16} />
            </button>
          </div>
        )}
      </Toast.Provider>
    </Auth.Provider>
  );
}
