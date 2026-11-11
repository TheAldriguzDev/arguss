# Argus frontend

Three customer routes: `/signup`, `/login`, and authenticated `/redeem`. Unknown routes redirect to login or redemption according to session state.

```sh
npm install
cp .env.example .env.local
npm run dev
```

Open http://localhost:5173. The example uses the real backend through `/api`, proxied to Flask on port 5000. Follow the [integration guide](../INTEGRATION.md) to configure and start it. For a UI-only preview, set `VITE_USE_MOCK_API=true`; `VITE_MOCK_DECISION=approved|rejected|review` selects a fixed response, independent of form data. Restart Vite after environment changes.

Keep `VITE_API_URL=/api` for the same-origin cookie/proxy setup. All real requests live in `src/services/api.ts`. Demo fixtures are separate in `src/services/mockApi.ts`. Bearer tokens stay in memory; Flask’s HttpOnly session cookie restores access on refresh. Only theme preference is stored in local storage. The shipping form sends no coupon code; the backend selects its configured promotion, and only an approved `grantedCode` is displayed.

```sh
npm run format
npm run build
npm run preview
```

See the [repository overview](../README.md), [integration guide](../INTEGRATION.md), and [API contracts](../API_CONTRACTS.md) for file locations, configuration, and the complete data flow. No test framework is included.
