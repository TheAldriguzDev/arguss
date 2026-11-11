import {
  ChevronRight,
  LayoutDashboard,
  LogOut,
  Menu,
  Moon,
  Network,
  Sun,
  Ticket,
  Users,
} from "lucide-react";
import { useContext, useState } from "react";
import {
  Link,
  NavLink,
  Navigate,
  Route,
  Routes,
  useLocation,
} from "react-router-dom";
import { Correlations } from "../pages/admin/Correlations";
import { Directory } from "../pages/admin/Directory";
import { History } from "../pages/admin/History";
import { Overview } from "../pages/admin/Overview";
import { Redeem } from "../pages/customer/Redeem";
import { api } from "../services/api";
import { Avatar, Denied, Logo } from "../components/shared";
import { Auth } from "../context";
export const navigation = [
  { to: "/", label: "Overview", icon: LayoutDashboard },
  { to: "/users", label: "Users", icon: Users },
  { to: "/redemptions", label: "Redemptions", icon: Ticket },
  { to: "/correlations", label: "Account correlations", icon: Network },
];
export function Shell({ dark, toggle }: { dark: boolean; toggle: () => void }) {
  const { user, setUser } = useContext(Auth),
    [open, setOpen] = useState(false);
  const location = useLocation();
  const admin = user?.role === "admin";
  const title =
    navigation.find((n) => n.to === location.pathname)?.label ||
    "Redeem a coupon";
  return (
    <div className="app">
      <aside className={open ? "sidebar open" : "sidebar"}>
        <Logo />
        <div className="workspace">
          <span className="workspace-icon">A</span>
          <div>
            <strong>Argus workspace</strong>
            <small>{admin ? "Admin workspace" : "Customer workspace"}</small>
          </div>
        </div>
        <div className="nav-caption">WORKSPACE</div>
        <nav>
          {(admin ? navigation : []).map(({ to, label, icon: Icon }) => (
            <NavLink
              end={to === "/"}
              to={to}
              key={to}
              onClick={() => setOpen(false)}
            >
              <Icon size={18} />
              {label}
            </NavLink>
          ))}
          {!admin && (
            <NavLink to="/redeem" onClick={() => setOpen(false)}>
              <Ticket size={18} />
              Redeem coupon
            </NavLink>
          )}
        </nav>
        <div className="sidebar-bottom">
          <button
            className="theme-button"
            aria-label={dark ? "Switch to light mode" : "Switch to dark mode"}
            onClick={toggle}
          >
            {dark ? <Sun size={17} /> : <Moon size={17} />}{" "}
            {dark ? "Light appearance" : "Dark appearance"}
            <span className="toggle">
              <i />
            </span>
          </button>
          <div className="profile">
            <Avatar name={user!.name} />
            <div>
              <strong>{user!.name}</strong>
              <small>{admin ? "Workspace admin" : "Customer account"}</small>
            </div>
            <button
              aria-label="Sign out"
              onClick={async () => {
                await api.logout();
                setUser(null);
              }}
            >
              <LogOut size={17} />
            </button>
          </div>
        </div>
      </aside>
      {open && <div className="scrim" onClick={() => setOpen(false)} />}
      <div className="main">
        <header className="topbar">
          <div>
            <button
              className="mobile-menu"
              aria-label="Open navigation"
              onClick={() => setOpen(!open)}
            >
              <Menu size={20} />
            </button>
            <span className="breadcrumb">
              Workspace <ChevronRight size={13} /> <strong>{title}</strong>
            </span>
          </div>
          <div className="topbar-right">
            <span>{admin ? "Administration" : "My account"}</span>
          </div>
        </header>
        <main>
          <Routes>
            <Route
              path="/"
              element={admin ? <Overview /> : <Navigate to="/redeem" replace />}
            />
            <Route path="/users" element={admin ? <Directory /> : <Denied />} />
            <Route
              path="/redemptions"
              element={admin ? <History /> : <Denied />}
            />
            <Route
              path="/correlations"
              element={admin ? <Correlations /> : <Denied />}
            />
            <Route path="/redeem" element={<Redeem />} />
            <Route
              path="/discount"
              element={<Navigate to="/redeem" replace />}
            />
            <Route
              path="*"
              element={
                <div className="empty">
                  <h1>Page not found</h1>
                  <Link to="/">Back to workspace</Link>
                </div>
              }
            />
          </Routes>
        </main>
        <footer>
          <span>© 2026 Argus. Account intelligence, made clear.</span>
          <span>Account correlation · Discount code abuse</span>
        </footer>
      </div>
    </div>
  );
}
