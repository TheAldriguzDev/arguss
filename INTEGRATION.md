# Running the integrated Argus application

## Backend setup

From the repository root, with Python 3.11+:

```sh
python3 -m venv .venv
.venv/bin/python -m pip install -r backend/requirements.txt
```

If `backend/.env` does not already exist, copy `backend/.env.example` there. Preserve any existing local values. Configure:

```dotenv
SUPABASE_URL=https://your-project.supabase.co
SUPABASE_SECRET_KEY=your-server-only-sb_secret_key
ARGUS_PROMOTION_CODE=WELCOME20
COOKIE_SECURE=false
```

Never put Supabase secrets in frontend environment variables. Follow [database setup](database/README.md) to apply missing migrations in order; do not reapply existing migrations. The web-integration migration seeds promotion `WELCOME20`. `ARGUS_PROMOTION_CODE` must identify an existing offer. Missing or malformed promotion configuration returns 503 for address-only requests; unknown, inactive, or expired offers are rejected by the existing database workflow.

Start Flask:

```sh
.venv/bin/python -m backend.app
```

Flask listens on http://127.0.0.1:5000. If that port is occupied (for example by macOS AirPlay Receiver), start it with `.venv/bin/python -m flask --app backend.app:create_app run --port 5001` and change the proxy target in `fe/vite.config.ts` to `http://127.0.0.1:5001`. Restart Vite after that change. `/api/health` checks startup only, not database connectivity. Valid offers initially wait for backend checks or owner review; this integration does not invent approval rules or implement a new fraud engine. Database approval creates the issued code. Existing backend admin APIs remain available, but no admin pages are restored.

## Frontend setup

In another terminal:

```sh
cd fe
npm install
```

If `fe/.env.local` does not exist, copy `fe/.env.example` there. Set:

```dotenv
VITE_API_URL=/api
VITE_USE_MOCK_API=false
```

Then run `npm run dev` and open http://localhost:5173. Vite proxies `/api` to Flask on port 5000. The preview server on port 4173 uses the same proxy. Restart Vite after changing environment values. Build-time `VITE_` values are embedded in the client bundle; they must never contain secrets.

Keep API calls on the frontend origin: Flask's existing Origin check rejects cross-origin writes, and this integration intentionally retains that behavior. Production hosting needs a reverse proxy from `/api` to Flask and an SPA fallback to `index.html` for `/login`, `/signup`, and `/redeem`. Serve HTTPS and set `COOKIE_SECURE=true`. Vite's proxy config is not deployed with the static bundle.

## Data flow

1. `AuthPage.tsx` reads signup or login using `FormData`. `services/api.ts` sends JSON to Flask; signup includes name fields, login only email and password.
2. Flask validates credentials, hashes passwords, accesses Supabase, and returns `{ token, expiresAt, user }`. It also sets an HttpOnly `arguss_session` cookie for one hour.
3. `App.tsx` stores the user and bearer token in memory and opens the protected redemption page. After refresh it calls `/auth/me` with the cookie; the restored local token is null and later requests continue using the cookie. No password or token is put in local/session storage.
4. `Redeem.tsx` submits only the shipping address. Flask selects `ARGUS_PROMOTION_CODE` on the server and calls the existing Supabase redemption function. Older API clients may still submit a code explicitly.
5. The backend returns `decision`, `message`, `id`, `createdAt`, and the requested promotion as `couponCode`. Approved results additionally contain `grantedCode` and `expiresAt`. The UI displays only the granted code, with green/red/yellow decision styling.
6. Form failures preserve input and show backend error messages and validation details. An authenticated 401 clears the current UI session. Logout revokes the server session, deletes its cookie, and clears local state. If logout fails, the UI explains that server logout could not be confirmed; a later reload may restore an unrevoked cookie session.

The existing server-issued `arguss_browser` cookie and server-side IP/User-Agent observations are preserved. No frontend fingerprint collection is added. The browser cannot read HttpOnly cookies.

## UI preview without Flask

Set `VITE_USE_MOCK_API=true` in `fe/.env.local` and restart Vite. A visible banner identifies fixed preview responses from `src/services/mockApi.ts`. Any browser-valid auth input opens the fixed demo user; no account is created. `VITE_MOCK_DECISION=approved|rejected|review` selects a sample decision without analyzing form data. Mock sessions reset on refresh. Real failures never fall back to mocks.

## Check the integration

```sh
cd fe
npm run format
npm run build
npm run preview
```

Backend checks, from the repository root:

```sh
.venv/bin/python -m unittest discover -s backend/tests -v
```

Verify signup, logout, login, refresh restoration, shipping validation, and session expiration. Check the browser Network panel against [API_CONTRACTS.md](API_CONTRACTS.md). Check all three result states using backend-controlled responses or explicit mock fixtures. The frontend does not poll pending requests. No new frontend test framework is required.
