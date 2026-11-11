import { ChevronRight, LogOut, Menu, Moon, Sun, Ticket, X } from "lucide-react";
import { useState, type ReactNode } from "react";
import { NavLink } from "react-router-dom";
import { api } from "../services/api";
import type { Session } from "../types";
import { Logo } from "./shared";

interface ShellProps {
  session: Session;
  dark: boolean;
  onToggleTheme: () => void;
  onSessionEnded: (message?: string) => void;
  children: ReactNode;
}

export function Shell({
  session,
  dark,
  onToggleTheme,
  onSessionEnded,
  children,
}: ShellProps) {
  const [menuOpen, setMenuOpen] = useState(false);
  const [signingOut, setSigningOut] = useState(false);
  const user = session.user;
  const displayName = [user.firstName, user.middleNames, user.lastName]
    .filter(Boolean)
    .join(" ");

  async function handleLogout() {
    // Prevent repeated logout requests while the server revokes this session.
    setSigningOut(true);
    try {
      await api.logout(session.token);
      onSessionEnded();
    } catch {
      // Always clear local access, even when the server cannot be reached.
      onSessionEnded(
        "You are signed out locally. Server logout could not be confirmed.",
      );
    }
  }

  return (
    <div className="app">
      <aside
        id="customer-navigation"
        className={menuOpen ? "sidebar open" : "sidebar"}
      >
        <Logo />
        <button
          type="button"
          className="close-menu"
          aria-label="Close navigation"
          onClick={() => setMenuOpen(false)}
        >
          <X size={20} />
        </button>
        <div className="workspace">
          <span className="workspace-icon">A</span>
          <div>
            <strong>Argus</strong>
            <small>Customer account</small>
          </div>
        </div>
        <div className="nav-caption">YOUR ACCOUNT</div>
        <nav aria-label="Customer navigation">
          <NavLink to="/redeem" onClick={() => setMenuOpen(false)}>
            <Ticket size={18} />
            Redeem coupon
          </NavLink>
        </nav>
        <div className="sidebar-bottom">
          <button
            type="button"
            className="theme-button"
            onClick={onToggleTheme}
            aria-label={dark ? "Switch to light mode" : "Switch to dark mode"}
          >
            {dark ? <Sun size={17} /> : <Moon size={17} />}
            {dark ? "Light appearance" : "Dark appearance"}
            <span className="toggle">
              <i />
            </span>
          </button>
          <div className="profile">
            <span className="avatar">
              {user.firstName[0]}
              {user.lastName[0]}
            </span>
            <div>
              <strong>{displayName}</strong>
              <small>Customer account</small>
            </div>
            <button
              type="button"
              aria-label="Sign out"
              disabled={signingOut}
              onClick={handleLogout}
            >
              <LogOut size={17} />
            </button>
          </div>
        </div>
      </aside>
      {menuOpen && (
        <button
          type="button"
          className="scrim"
          aria-label="Close navigation"
          onClick={() => setMenuOpen(false)}
        />
      )}
      <div className="main">
        <header className="topbar">
          <div>
            <button
              type="button"
              className="mobile-menu"
              aria-label="Open navigation"
              aria-expanded={menuOpen}
              aria-controls="customer-navigation"
              onClick={() => setMenuOpen(!menuOpen)}
            >
              <Menu size={20} />
            </button>
            <span className="breadcrumb">
              My account <ChevronRight size={13} />
              <strong>Redeem a coupon</strong>
            </span>
          </div>
          <span className="topbar-right">My account</span>
        </header>
        <main>{children}</main>
        <footer>
          <span>© 2026 Argus.</span>
          <span>Coupon abuse prevention</span>
        </footer>
      </div>
    </div>
  );
}
