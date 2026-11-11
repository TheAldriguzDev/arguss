# Argus frontend

From this directory:

```sh
npm install
npm run dev
```

Open **http://localhost:5173/login** and sign in. Local administrator credentials: `admin@argus.dev` / `ArgusDemo123!`.

Keep the terminal running while using the site. Ctrl+C stops the website. The development server uses port 5173 with strict port checking. If the port is occupied, stop the existing process or use its running instance.

```sh
npm run build
npm test
```

To view the production bundle without development WebSocket traffic, run `npm run build` followed by `npm run preview`, then open http://localhost:4173.

## Organization

- `src/main.tsx`: React entry point
- `src/App.tsx`: application providers, authentication restoration, and routing
- `src/pages/admin/`: overview, user directory, redemption history, and account correlations (administrator-only routes)
- `src/pages/customer/`: coupon redemption form and decisions
- `src/pages/auth/`: sign-in and registration screens, shared by both roles
- `src/components/`: shared presentation and layout components
- `src/components/ui/`: foundational controls
- `src/hooks/`: reusable data-loading lifecycle
- `src/types/`: accounts, authentication, redemptions, risk/correlations, analytics, and API utilities
- `src/services/api.ts`: centralized mock API adapter
- `scripts/check-api.cjs`: integration checks, including browsers without randomUUID

Types are grouped by domain and imported directly; no file-per-type convention or catch-all type module is used. Backend integration contracts remain in [API_CONTRACTS.md](../API_CONTRACTS.md) at the repository root.

Mock registrations and writes last until reload; the current session survives within the tab for one hour. All data and credentials are demo-only. See the [repository README](../README.md) for details.

Registration creates an account only. Coupon eligibility is checked after the customer submits the shipping-address form at `/redeem`. The request contains no coupon code. Only an approved response includes a system-issued code.
