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
        └── signals/     browser signal collection (storage.js: persistent identifiers,
                         fingerprint.js: FingerprintJS)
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
identification and, at most `FINGERPRINT_TIMEOUT_MS` (2 s), for the optional
fingerprint before sending (see [Browser fingerprint](#browser-fingerprint)).

## Promotions (`/honey`)

All pages share one layout: a site header (brand + navigation) and a content
column (`style.css`); there are no floating cards.

`js/pages/honey.js` loads the active promotions as a grid of cards (code,
description, **Redeem**), or shows "No promotions are available right now.".
While a redemption is in progress every Redeem button is disabled, so double
clicks send a single request. The result appears below the promotions:

The result is organized from the decision down to the technical evidence
(details are collapsed by default, `<details>` elements, no library):

1. **Decision banner**: green "Approved", amber "Pending review" (possible
   promotion abuse, sent to manual review), red "Denied" (duplicate
   redemption).
2. **Summary**: the **promotion abuse risk** (0–100) with a bar and the review
   threshold (80); the **primary reason** in one line (the duplicate
   redemption, the reason of the account with the strongest contribution, or
   why no risk was added); the number of correlated accounts and of those with
   an approved or pending-review redemption of this promotion.
3. **Risk score breakdown** (`detection.scoring`): strongest contribution +
   multiplicity bonus = final risk, a note that correlation strength is not
   abuse risk and that scores are heuristic (not probabilities), and an
   expandable "How the score is computed" (the four formulas, then this
   redemption's numbers).
4. **Correlated accounts**, sorted by descending risk contribution, the first
   10 visible and the rest behind "Show N more accounts". Each row shows the
   email, the main evidence (signal families, or "Graph path via …"), the
   previous redemption and the risk contribution (correlation × status
   weight); expanding it shows the account ID, correlation type and strength,
   status weight, its role in the score (base, multiplicity bonus, none), the
   **graph path** of indirect accounts (this account → intermediate account →
   linked account, each edge labeled with its shared evidence and edge
   strength, then 0.9^(depth − 1) × weakest edge), the matching signals, the
   **correlation model** (value, weight and value × weight per family, bias,
   weighted sum z, direct strength 100 · sigmoid(z), graph path strength, the
   kept value), the email evidence and the reason codes. Truncation warnings
   (graph exploration, candidate retrieval row limits, email retrieval limit)
   stay visible above the list.
5. **Technical details**, one collapsed section each: email analysis,
   persistent identifiers (this browser's local storage ID, shortened),
   browser fingerprint components (as sent by this browser, from
   `sentFingerprint()` in `api.js`), network metadata, shipping address (as
   sent), graph exploration, scoring parameters (policy, bias and weights as
   returned with each correlated account, edges, status weights, multiplicity
   parameters) and candidate retrieval and performance. Each evidence section
   lists the correlated accounts sharing that family directly.

The detection panels are shown only when the backend returns `detection`
(development mode, synthetic demonstration accounts); in production the page
shows the decision banner only. Errors use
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

## Browser fingerprint

`js/signals/fingerprint.js` loads FingerprintJS **5.3.0** (pinned) from
jsDelivr with monitoring disabled and sends, in the `X-Argus-Fingerprint`
header, the visitor ID, the library version and seven device components
(screen resolution, color depth, color gamut, CPU threads, timezone,
platform, touch support). It never throws: a blocked CDN, a failed import or
a failed collection give no fingerprint.

Collection starts once per page load, in parallel with `/browser/init`.
Requests wait for it at most **2 s** (`FINGERPRINT_TIMEOUT_MS` in `api.js`):
after that they are sent without the header, so a slow or unreachable CDN
never blocks signup, login, logout, promotions or redemption by more than
2 s. Collection keeps running, and later requests of the same page carry the
fingerprint once it is available. The persistent identifiers are unaffected.
The values are client-reported: the backend validates them, compares visitor
IDs only between identical library versions, and treats them as correlation
signals, never as authenticated identifiers.

Requests use `credentials: "include"` so the browser stores and sends the HttpOnly
`argus-id` JWT cookie. The frontend never reads the token.

Known backend limitations, visible in the UI:

- Validation failures return only `"Invalid payload"`. The forms validate fields in
  the browser using the same rules, so users see specific messages first.
- A duplicate email at signup returns a generic 500, so the user sees
  "Something went wrong".
- There is no session-check endpoint, so `/honey` can't tell whether the visitor is
  signed in and doesn't redirect anonymous visitors.
