# Argus frontend

A local React + TypeScript dashboard with Vite, Tailwind CSS, a shadcn/ui-style Radix Button, React Router, and Recharts. Frontend only.

The Flask backend lives in `backend/`; see [backend setup](backend/README.md).
SQL migrations and database tests live in [`database/`](database/README.md).

## Run locally

```sh
cd fe
npm install
npm run dev
```

Open http://localhost:5173. Sign in with `admin@argus.dev` / `ArgusDemo123!`. Sign up, then complete the redemption form to request a coupon. Registered passwords and all data changes last until page reload; the active session lasts one hour and survives reload within the tab. No real credentials or addresses are needed.

```sh
npm run build   # TypeScript check and production bundle
npm run preview # Serve production bundle
npm test        # Mock service integration checks
```

Routes: `/login`, `/signup`, `/`, `/users`, `/redemptions`, `/correlations`, `/redeem` (`/discount` redirects here). Admin routes require the demo admin; customers submit the redemption form to request a coupon. The customer submits shipping information without entering a coupon code. Approved submissions return a code; rejected or pending-review submissions do not. Theme preference persists in local storage.

All npm commands below run from the `fe` directory. The server must remain running in your terminal while you use the site. Stop it with Ctrl+C. Port 5173 is fixed; if it is occupied, Vite reports an error instead of silently moving to another address.

## Structure and backend handoff

- `fe/src/App.tsx`: application state and routing; `fe/src/main.tsx` bootstraps React
- `fe/src/hooks/`: reusable state and lifecycle hooks
- `fe/src/pages/admin/`: administrator overview, users, redemption history, and correlations
- `fe/src/pages/customer/`: customer coupon redemption form and decisions
- `fe/src/pages/auth/`: shared sign-in and registration screens
- `fe/src/components/`: layout and shared controls; `ui/button.tsx` follows the shadcn/ui Button pattern
- `fe/src/context.tsx`: authentication and notifications
- `fe/src/types/`: wire types and enums grouped by domain
- `fe/src/services/api.ts`: all simulated API operations, authentication guards, latency, and fixtures
- [`API_CONTRACTS.md`](API_CONTRACTS.md): endpoint-by-endpoint backend integration agreement, defined before the mock implementation

Replace service implementations with REST requests while preserving method signatures. Keep role enforcement and safe customer responses on the real backend. Mock analytics include a synthetic historical baseline; the directory and history contain representative records. Comparison percentages are omitted until historical comparison data is available. Demo writes update current-session records and headline totals. The frontend is not connected to the Flask backend yet; fingerprinting and Docker are not implemented. Google Fonts are optional; system sans-serif fallbacks work offline.


### Type families

`fe/src/types/` contains six focused modules: `accounts.ts`, `auth.ts`, `redemptions.ts`, `risk.ts`, `analytics.ts`, and `api.ts`. Import types directly from their domain module. Keep related request/response types together rather than adding a file per interface.

## Development network traffic

`npm run dev` uses Vite’s WebSocket connection for hot module replacement (HMR): it tells the browser when source files change. Connect, ping, update, and reload messages are development tooling traffic. The Argus application itself does not open a WebSocket, collect browser fingerprints, or send mock form data to a backend.

For a local production build without the development HMR connection, use:

```sh
npm run build
npm run preview
```

Open the preview URL printed in the terminal (normally http://localhost:4173). Mock IDs support HTTP LAN access using `crypto.getRandomValues()` when `crypto.randomUUID()` is unavailable. Production authentication tokens must come from the backend.

## Original project research notes

# Argus


# Techinques
What data we should collect and process:
- Hashed password: it's not the primary signal, but when we suspect a duplicated account, the same user may use the same password.
- Browser data
- "Permanent cookie" or "local storage value"
- Email normalization and alias detection
  - Store both provided and normalized email
- Shipping address
- Phone number -> To be valid should be validated with OPT (discard)

Admin dashboard should be able to create coupon codes and decide the level of "security" they need. 


For addresses:
1. Parse the address: Extract house number, directional, street name, street type, apartment/unit, city, state, ZIP, and country.
2. Normalize each component Standardize abbreviations (STREET → ST, NORTH → N), case, whitespace, and known regional formats.
3. Perform exact matching: Compare standardized delivery-point information, including apartment numbers.
4. Perform fuzzy matching on uncertain components: Allow typos in names of streets and cities, while respecting meaningful disagreements in house numbers and units.
--> Fuzzy matching


While doing this process we want to have both account linking and promotion abuse score
```js
{
  "account_id": "acc_102",
  "linked_accounts": [
    {
      "account_id": "acc_018",
      "link_score": 0.91,
      "evidence": [
        "same_canonical_email",
        "same_browser_id"
      ]
    }
  ],
  "risk": {
    "tier": "high",
    "reasons": [
      "linked_account_redeemed_promotion"
    ]
  },
  "recommended_action": "review_promotion"
}
```
We want three possible outcomes:
Risk	Action
- Low	Permit promotion
- Medium	Request lightweight verification or flag for review
- High	Hold promotion redemption for review under a defined policy -> Run higher and more complex verification

Scenarios that we can use to evaluate the system:
- Same browser, new email	Cookie-based recognition
- Same browser, cookie cleared	Fingerprint robustness
- Different browser, same device	Reduced browser linkage
- Different device, Gmail alias	Email normalization
- Different device, modified shipping address	Address matching
- Different device and entirely new email	Reliance on other shared evidence
- Repeated registrations through one IP	Velocity detection
- Two legitimate users in one household	False-positive resistance
- Many legitimate users on university Wi-Fi	Shared-IP false positives
- Repeated self-referrals	Behavioral/graph detection



Registration creates an account only. Coupon eligibility is checked after the customer submits the shipping-address form at `/redeem`. The request contains no coupon code. Only an approved response includes a system-issued code.
