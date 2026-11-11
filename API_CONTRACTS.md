# Argus customer API contracts

These customer contracts match the Flask handlers in `backend/api.py` and serializers in `backend/repository.py`. Supabase stores accounts, sessions, promotions, and claims. All real requests are in `fe/src/services/api.ts`; JSON types are in `fe/src/types.ts`.

## Common conventions

`VITE_API_URL` is the API base URL, including any prefix, normally `/api`. Paths below are appended to that URL. Requests and responses use JSON, with `Content-Type: application/json` for JSON request bodies. Production uses HTTPS. IDs and coupon codes are opaque backend-issued strings; timestamps are UTC ISO 8601 strings.

Authenticated requests use `Authorization: Bearer <token>` immediately after login/signup, or the `arguss_session` HttpOnly cookie after reload. A supplied Authorization header takes precedence over the cookie. The backend validates the token and account on every protected request. Signup and login return the user and token. The frontend keeps the bearer token and user in React state only. Flask also sets `arguss_session` for one hour with `HttpOnly`, `SameSite=Lax`, and path `/api`; `COOKIE_SECURE=true` adds `Secure` in production. On reload the frontend calls `/auth/me` with the cookie and keeps its local token as null, so subsequent calls continue using cookie authentication. No password or session token is written to local/session storage. Theme preference alone is saved in local storage.

The backend exclusively handles authentication, password hashing, account IDs, coupon generation, eligibility checks, fraud detection, and decisions. Customer responses contain no internal risk scores, account links, or detection evidence. Admin-authenticated user responses additionally include `riskLevel`; this frontend does not display it. Existing admin endpoints remain on the backend, but no admin pages or API methods are exposed by this frontend.

## Signup: POST /auth/signup

Public. Required fields: `firstName`, `lastName`, `email`, `password`. `middleNames` is optional and omitted by the frontend when blank. The frontend trims names and email, but never trims passwords.

```json
{
  "firstName": "Jordan",
  "middleNames": "Morgan Taylor",
  "lastName": "Lee",
  "email": "jordan@example.com",
  "password": "ExamplePass123!"
}
```

The backend validates first and last names as nonblank, 1–80 characters each; optional middle names up to 160 characters; email up to 254 characters; password 8–128 characters. Preserve Unicode names and normalize email on the backend. Never infer name components or accept a client-supplied role. The server creates a customer account.

Success: **201**, returning a session. Signup does not issue a coupon.

```json
{
  "token": "backend-issued-session-token",
  "expiresAt": "2026-11-11T18:00:00.000Z",
  "user": {
    "id": "usr_42",
    "firstName": "Jordan",
    "middleNames": "Morgan Taylor",
    "lastName": "Lee",
    "email": "jordan@example.com",
    "name": "Jordan Morgan Taylor Lee",
    "role": "customer",
    "status": "active",
    "createdAt": "2026-11-11T17:00:00.000Z",
    "redemptions": 0
  }
}
```

Omit `middleNames` when absent. The response never includes a password. Errors: 409 `EMAIL_EXISTS`, 422 `VALIDATION_ERROR`, 429 `RATE_LIMITED`, or 500 `INTERNAL_ERROR`, using the shared error shape below.

## Login: POST /auth/login

Public. Only email and password are sent.

```json
{
  "email": "jordan@example.com",
  "password": "ExamplePass123!"
}
```

Success: **200**, with exactly the session structure shown for signup. The backend checks credentials and issues the token. Errors: 401 `INVALID_CREDENTIALS`, 403 `FORBIDDEN` for a disabled account, 422, 429, or 500. Successful authentication opens `/redeem`.

## Profile: GET /auth/me

Authenticated; no request body. Success: **200**, returning the user object directly:

```json
{
  "id": "usr_42",
  "firstName": "Jordan",
  "middleNames": "Morgan Taylor",
  "lastName": "Lee",
  "email": "jordan@example.com",
  "name": "Jordan Morgan Taylor Lee",
  "role": "customer",
  "status": "active",
  "createdAt": "2026-11-11T17:00:00.000Z",
  "redemptions": 0
}
```

Errors: 401 `UNAUTHENTICATED`, 403, 429, or 500. Called on startup to restore a cookie-backed session. A 401 opens login; other startup failures are shown on the login page.

## Logout: POST /auth/logout

Authenticated; no request body. Success: **204** with an empty body. The backend revokes the token and deletes the session cookie. The frontend clears its session whether this call succeeds or fails; if it fails, the login page explains that server logout could not be confirmed. The HttpOnly cookie cannot be cleared by JavaScript, so a later reload may restore the session if server logout failed. Errors: 401, 403, 429, or 500.

## Redemption: POST /redemptions

Authenticated; the backend determines the user from the token. The simplified frontend sends only the shipping address, with no coupon code, user ID, risk score, or desired decision. Flask selects the existing promotion whose code is configured by server-only `ARGUS_PROMOTION_CODE` (for example `WELCOME20`, seeded by the web-integration migration). Missing or invalid server configuration returns 503. Older API clients may still provide an optional `couponCode` string (3–32 letters, digits, or hyphens, normalized to uppercase); that code overrides server selection. No database migration is required by this integration.

```json
{
  "shippingAddress": {
    "line1": "123 Oak Street, Apt 4",
    "city": "Chicago",
    "region": "IL",
    "postalCode": "60607",
    "country": "US"
  }
}
```

All five fields are required strings. Lengths after trimming: `line1` 3–120, `city` 2–80, `region` 2–80, `postalCode` 3–20. `country` is an uppercase ISO 3166-1 alpha-2 code. The current form offers US, CA, and GB. The backend validates supported countries and country-specific formats.

All three decisions are successful domain responses with **201**. The UI displays the backend message and decision; it never calculates eligibility. `couponCode` is the requested promotion code and appears for every decision. Only approved responses include `grantedCode` and `expiresAt`; the UI displays `grantedCode`, never the promotion code, as the issued coupon.

Approved (green):

```json
{
  "id": "rdm_1049",
  "decision": "approved",
  "message": "Your coupon request is approved.",
  "couponCode": "WELCOME20",
  "grantedCode": "ARGUSS-8c3e21a9-f240-4b9e-85bd-dfa49c125e17",
  "expiresAt": "2026-11-18T17:03:00.000Z",
  "createdAt": "2026-11-11T17:03:00.000Z"
}
```

Rejected (red):

```json
{
  "id": "rdm_1050",
  "couponCode": "WELCOME20",
  "decision": "rejected",
  "message": "This request is not eligible for a coupon. Contact support if you need help.",
  "createdAt": "2026-11-11T17:04:00.000Z"
}
```

Review required (yellow; wire value is `review`):

```json
{
  "id": "rdm_1051",
  "couponCode": "WELCOME20",
  "decision": "review",
  "message": "Your request is saved and pending review. No discount has been applied yet.",
  "createdAt": "2026-11-11T17:05:00.000Z"
}
```

Errors: 401, 403, 422, 429, 500, or 503. A rejected decision does not end the session. A 401 does: the frontend clears the session and returns to login. No redemption request is automatically retried. Input stays in the form on ordinary errors. There is no polling or review-resolution page in this scope. The existing database returns the existing claim for repeated account/promotion requests. Unknown, inactive, or expired promotions are rejected; valid offers initially wait for backend checks or owner review. Approval and coupon generation remain backend responsibilities; no automatic fraud engine is added here.

## Shared errors

Every non-2xx response returns this shape, with an appropriate status and a safe customer-facing message:

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "Check the highlighted fields.",
    "fields": { "shippingAddress.postalCode": "Enter a valid postal code for this country." },
    "requestId": "backend-generated-request-id"
  }
}
```

| Status | Code | Example message |
| --- | --- | --- |
| 401 | INVALID_CREDENTIALS | Email or password is incorrect. |
| 401 | UNAUTHENTICATED | Your session has expired. Please sign in. |
| 403 | FORBIDDEN | This account cannot submit a redemption. |
| 409 | EMAIL_EXISTS | An account with this email already exists. |
| 422 | VALIDATION_ERROR | Enter a complete shipping address. |
| 429 | RATE_LIMITED | Too many requests. Please try again shortly. |
| 500 | INTERNAL_ERROR | Something went wrong. Please try again. |

The frontend displays `error.message` and any field-message values near the form. Flask includes a `requestId` in errors and the `X-Request-ID` header; 429 includes `Retry-After: 60`. Backend setup failures may return 503 `INTERNAL_ERROR`. It uses HTTP status for session expiration, shows a readable message for network or invalid-JSON failures, and never substitutes a demo response for a failed backend call.

## Mock responses

`VITE_USE_MOCK_API=true` selects `fe/src/services/mockApi.ts`. These fixed fixtures use the same successful response shapes. Any browser-valid auth form opens the fixed Jordan Lee demo session; submitted names and credentials are not validated or retained by the mock. `VITE_MOCK_DECISION=approved|rejected|review` selects a fixed redemption response independently of the address. Demo IDs, dates, tokens, and coupon text are literal sample values. No account database, real authentication, coupon generation, or fraud detection is simulated.

## Same-origin configuration and server observations

Vite development and preview proxy `/api` to Flask at `http://127.0.0.1:5000`, keeping the original Host header. Flask rejects state-changing requests whose Origin host differs from the request host. Production therefore needs an equivalent reverse proxy on the frontend origin; direct cross-origin requests are not enabled by this integration.

The existing backend sets an HttpOnly `arguss_browser` identifier cookie (180 days, path `/`) and records server-observed IP and User-Agent information. This behavior is preserved. The frontend does not collect a browser fingerprint or generate tracking identifiers.
