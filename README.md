# Argus

A university project frontend for coupon abuse prevention. React, Vite, TypeScript, Tailwind CSS, and React Router provide three customer pages: signup, login, and authenticated coupon redemption. The interface supports light and dark themes and responsive layouts.

## Run locally

```sh
cd fe
npm install
cp .env.example .env.local
npm run dev
```

Open http://localhost:5173. The example configuration uses the real Flask API. Start the backend as described in [INTEGRATION.md](INTEGRATION.md). Login/signup establish a server session; its HttpOnly cookie restores access after refresh. For a UI-only preview, explicitly set `VITE_USE_MOCK_API=true` and restart Vite.

The backend owns authentication, IDs, coupon generation, and fraud decisions. This frontend only collects forms, calls APIs, and displays results. The Flask backend is in `backend/`, with Supabase migrations in `database/`. Existing backend admin APIs are preserved, while the frontend contains only customer pages and no browser fingerprint collection.

## Files to know

- `fe/src/App.tsx`: session state, theme preference, and the three routes.
- `fe/src/pages/auth/AuthPage.tsx`: signup and login fields and submission handlers.
- `fe/src/pages/customer/Redeem.tsx`: shipping form and decision display.
- `fe/src/components/Shell.tsx`: customer navigation, theme control, and logout.
- `fe/src/components/shared.tsx`: logo and decision badge.
- `fe/src/services/api.ts`: all real HTTP requests and shared error handling.
- `fe/src/services/mockApi.ts`: fixed, explicitly enabled UI preview responses.
- `fe/src/types.ts`: request and response types.
- `fe/src/styles.css`: existing visual design, trimmed to customer pages.

[INTEGRATION.md](INTEGRATION.md) explains configuration and the form-to-backend data flow. [API_CONTRACTS.md](API_CONTRACTS.md) defines exact endpoint bodies, responses, and errors. [Backend setup](backend/README.md) and [database setup](database/README.md) describe the existing server. Research notes in `docs/` describe broader future backend ideas, outside the current frontend scope.

## Development commands

Run from `fe/`:

```sh
npm run dev     # Development server on port 5173
npm run format  # Format source and frontend configuration
npm run build   # TypeScript check and production build
npm run preview # Serve the build on port 4173
```

Keep the server running while using the site. Ports are fixed; stop an existing server if the port is occupied. Vite uses a development WebSocket for source updates. The application uses ordinary fetch requests. Google Fonts are optional; system font fallbacks work offline.
