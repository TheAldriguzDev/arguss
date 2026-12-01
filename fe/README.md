# Argus Frontend

Plain HTML, CSS and vanilla JavaScript. No frameworks, no build step, no dependencies.

## Run locally

1. Start the backend (listens on `http://localhost:3000`):

   ```sh
   cd be && go run main.go
   ```

2. Start the frontend (requires Python 3):

   ```sh
   python3 fe/server.py
   ```

3. Open **http://localhost:5173**. Use `localhost`, not `127.0.0.1`: the backend's
   CORS allow-list and the session cookie are bound to `localhost`.

## Pages

| URL       | File          | Script               |
|-----------|---------------|----------------------|
| `/`       | `index.html`  | –                    |
| `/login`  | `login.html`  | `js/pages/login.js`  |
| `/signup` | `signup.html` | `js/pages/signup.js` |
| `/honey`  | `honey.html`  | `js/pages/honey.js`  |

`server.py` serves `src/` and maps clean URLs (`/login`) to `login.html`.

## Structure

```
fe/
├── server.py            dev server (port 5173)
└── src/
    ├── *.html           one file per page
    ├── style.css        shared styles
    └── js/
        ├── shared.js    runs on every page
        ├── api.js       backend helper (fetch + cookies, error messages)
        ├── pages/       page-specific logic
        └── signals/     browser signal collection (storage.js: persistent identifiers)
```

## Custom JavaScript

All scripts are ES modules (`<script type="module">`), which run deferred and in order.

- **On every page:** import the file from `js/shared.js` (`import "./my-script.js";`).
  Every page already loads `shared.js`, so no HTML changes are needed.
- **On one page:** add `<script type="module" src="/js/..."></script>` to that page's
  `<head>`, or import it from the page's script in `js/pages/`.

## Backend integration

- `POST /auth/signup`: `firstName`, `lastName`, `email`, `password` (min 8 chars) are
  required; `middleNames` and `phoneNumber` (E.164, e.g. `+15551234567`) are optional.
- `POST /auth/login`: `email`, `password`.
- `POST /auth/logout`: clears the session cookie only.
- `POST /browser/init`: no body; returns `{ "localStorageId": "<uuid>" }`.
- `GET /api/promotions`: active promotions, `[{ "code", "description", … }]`.
- `POST /api/redeem`: `{ "code" }`; returns `{ "redemptionId", "code", "status" }`,
  plus `detection` when the backend runs in development mode.

`api.js` exports `post(path, body)` and `get(path)`; both wait for browser
identification before sending.

## Promotions (`/honey`)

All pages share one layout: a site header (brand + navigation) and a content
column (`style.css`); there are no floating cards.

`js/pages/honey.js` loads the active promotions as a grid of cards (code,
description, **Redeem**), or shows "No promotions are available right now.".
While a redemption is in progress every Redeem button is disabled, so double
clicks send a single request. The result appears below the promotions:

- **Banner** with the outcome: green "No suspicious activity found" (or "No
  promotion abuse detected" when correlated accounts exist but none has an
  approved or pending redemption of the promotion), amber "Possible promotion
  abuse" (`pending_review`), red "Redemption denied".
- **Risk score** (0–100) with a bar and the review threshold (80).
- **Correlated accounts**: email, short ID and a "Correlation and risk" column:
  the correlation (Direct / Indirect · mixed-signal / Email · depth 1
  (canonical, graph edge) / Email only (pairwise), "+ email" when both apply)
  with its **correlation strength**, then, separately, the account's
  **previous redemption** of this promotion ("Previously redeemed (approved)",
  "Previous attempt pending review", "Previous attempt denied", "No previous
  redemption") and its **risk contribution** = correlation × status weight
  (1.0 / 0.9 / 0). The evidence column groups the families: Browser
  identifiers, Graph or **Mixed-signal graph** path (accounts, each step's
  signals and edge strength, the resulting indirect strength and its rule),
  and Email signals. A note under the panel title explains that correlation
  is not abuse, that only previous redemptions add risk, and that a pending
  review is a previous suspicious attempt, not confirmed abuse.
- **Email analysis**: whether the account's email uses a disposable provider,
  its extracted features (canonical email, handle, stem, tokens, numbers,
  token key) and how many accounts were retrieved by email and linked.
- **Promotion abuse reasons**: reason (approved / pending review and direct /
  indirect / mixed-signal / email family), code, description, matched account,
  correlation path with the evidence and strength of each step, signals,
  email evidence, correlation strength, previous redemption, status weight and
  risk contribution. Pending-review reasons add a note that the earlier
  attempt is weighted 0.9 as a suspicious attempt, not as confirmed abuse.

The detection panels are shown only when the backend returns `detection`
(development mode, synthetic demonstration accounts); in production the page
shows the banner only. Errors use
`errorMessage()`; a `401` asks the user to log in again. Backend strings are
rendered with `textContent` only.

## Browser identifiers

The backend generates and validates both identifiers:

- `argus-device-id`: HttpOnly cookie, managed entirely by the backend.
- `argus-local-id`: local storage key (`js/signals/storage.js`).

Importing `api.js` (done by `shared.js` on every page) calls `/browser/init` once.
Every other `post()` waits for it to complete and sends the local identifier in
the `X-Argus-Local-ID` header; the cookie is sent automatically. Request bodies
never contain identifiers.

Signup, login and `/api/*` reject requests (400) unless both identifiers are
valid, so they need cookies and local storage enabled. Logout does not.

Requests use `credentials: "include"` so the browser stores and sends the HttpOnly
`argus-id` JWT cookie. The frontend never reads the token.

Known backend limitations, visible in the UI:

- Validation failures return only `"Invalid payload"`. The forms validate fields in
  the browser using the same rules, so users see specific messages first.
- A duplicate email at signup returns a generic 500, so the user sees
  "Something went wrong".
- There is no session-check endpoint, so `/honey` can't tell whether the visitor is
  signed in and doesn't redirect anonymous visitors.
