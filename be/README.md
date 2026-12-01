# Argus Backend
The argus backend is responsible for:
- Expose all the REST APIs
- Handle authentication and authorization
- Interact with Supabase
- Receive and validate the data coming from the browser
- Retrieve the previous data to analyze
- Request an evaluation to the detection engine
- Save the result and handle the redemption

## Detection engine (V2: weighted signals)

`src/detection` is pure Go: no GORM, Fiber, database queries or HTTP. The
redemption handler retrieves the data, the engine returns a deterministic result.

| File             | Responsibility                                              |
|------------------|-------------------------------------------------------------|
| `correlation.go` | Signals and matchers: `FindLinkedAccounts`, `LinkedAccountIDs` |
| `address.go`     | `NormalizeAddress` and fuzzy address matching               |
| `scoring.go`     | Signal weights, per-account score, redemption decision      |
| `detector.go`    | Risk assessment: `AssessRedemption`, result types           |

```go
FindLinkedAccounts(current models.Observation, history []models.Observation) []LinkedAccount
LinkedAccountIDs(linked []LinkedAccount) []uuid.UUID
NormalizeAddress(a models.Address) models.Address
AssessRedemption(attempt RedemptionAttempt) Result
```

**Signals.** Every observation (signup, login, redeem) records:

| Signal             | Source                                                          | Weight |
|--------------------|-----------------------------------------------------------------|-------:|
| `device_cookie_id` | HttpOnly cookie `argus-device-id`                               |     80 |
| `local_storage_id` | `X-Argus-Local-ID` header                                       |     80 |
| `fingerprint_id`   | FingerprintJS visitor ID (`X-Argus-Fingerprint` header)         |     50 |
| `device_hash`      | SHA-256 of the device components (screen, CPU cores, timezone…) |     30 |
| `shipping_address` | Redeem body; same country, postal code, number, similar street  |     40 |
| `ip_address`       | `c.IP()` (supporting)                                           |     15 |
| `http_headers`     | Same `User-Agent` and `Accept-Language` (supporting)            |     10 |

The fingerprint and address are optional: a missing or invalid one is not
recorded. The address is stored as submitted (`address`) and normalized
(`normalized_address`: lowercase, no accents or punctuation, abbreviations
expanded, so "P.zza" and "piazza" match); streets match when their
Levenshtein similarity is at least 0.85. `device_hash` survives a change of
browser on the same machine, while the visitor ID survives deleting cookies and
local storage, incognito and new profiles of the same browser.

**Account correlation.** An account is *potentially linked* when any of its
observations shares a **linking** signal (all but IP and headers) with the
current observation. Supporting signals are common among unrelated users
(shared networks, popular browsers): they add weight to a linked account but
never link one alone. The current account is excluded, missing values never
match, and signals are aggregated per account: repeated observations never add
strength. Only direct matches are considered (no transitive links). Linked
accounts are sorted by account ID; signals follow the order of the table.

**Promotion abuse.** Being linked is not abuse. A linked account adds risk only
if it already has an **approved** redemption of the **same** promotion
(pending, denied and other promotions are ignored). Its score is the **sum of
the weights** of the signals it shares, capped at 100. Examples:

| Shared with an account that redeemed                   | Score | Decision |
|--------------------------------------------------------|------:|----------|
| one persistent identifier                              |    80 | review   |
| fingerprint + device + IP + headers (storage deleted)  |   100 | review   |
| fingerprint + device + headers (also changed network)  |    90 | review   |
| device + IP (another browser, same machine)            |    45 | approve  |
| device + address + IP                                  |    85 | review   |

The final score is the **maximum** over linked accounts (never summed across
accounts). Scores are heuristic indicators, not probabilities. Weights live in
`scoring.go`.

**Decision.** `denied` if the current account already has an approved
redemption of the promotion (policy violation, takes precedence); otherwise
`pending_review` if score ≥ 80; otherwise `approved`. The score, reasons and
linked accounts are always computed and stored, even when denied.

**Result** (always stored; returned only in development, see `POST /api/redeem`).
Arrays are never `null`:

```json
{
  "riskScore": 100,
  "status": "pending_review",
  "reasons": [{
    "code": "linked_account_previous_redemption",
    "description": "A potentially linked account has already redeemed this promotion.",
    "matchedAccountId": "…",
    "matchingSignals": ["device_cookie_id", "local_storage_id"]
  }],
  "potentialLinkedAccounts": [
    { "accountId": "…", "matchingSignals": ["device_cookie_id", "local_storage_id"] }
  ]
}
```

Reason codes: `duplicate_redemption` (no account or signals), then one
`linked_account_previous_redemption` per linked account that already redeemed.

## API

All `/api` routes require `EnableJWT()` (`argus-id` cookie) and
`EnableBrowserIdentification()` (`argus-device-id` cookie and `X-Argus-Local-ID`
header). Errors are `{"error": "…"}`.

### `GET /api/promotions`
`200` with the active promotions, `[]` if none:
`[{"id", "code", "description", "active", "createdAt"}]`.

### `POST /api/redeem`
Body `{"code": "WELCOME20", "address": {"street", "number", "postalCode", "city", "country"}}`.
The address is optional; when present every field is required and `country`
is an ISO 3166-1 alpha-2 code. The account and identifiers come from the
middleware, never from the body.

| Status | Meaning                                                        |
|--------|----------------------------------------------------------------|
| `201`  | `{"redemptionId", "code", "status"}`, status is `approved`, `pending_review` or `denied`; plus `detection` in development (below) |
| `400`  | Invalid JSON, missing/blank code (max 64 chars), invalid address, or missing/invalid browser identifiers |
| `401`  | Missing/invalid session, or the session's account no longer exists |
| `404`  | Unknown or inactive promotion code (nothing is stored)          |
| `415`  | Content-Type is not JSON                                       |
| `500`  | Database failure: the transaction is rolled back, nothing is approved |

Every valid attempt (including `denied`) stores a `redeem` observation and a
redemption with its `risk_score`, `reasons`, `potential_linked_accounts` and
`status`.

**Detection details (development only).** When `APP_ENV=development` (the
default, `config.ExposeDetection`), the response also contains the assessment
for the honeypage, with the email of each linked account:

```json
"detection": {
  "riskScore": 100,
  "reasons": [{ "code": "linked_account_previous_redemption", "description": "…",
                "matchedAccountId": "…", "matchingSignals": ["device_cookie_id", "local_storage_id"] }],
  "potentialLinkedAccounts": [{ "accountId": "…", "email": "a@example.com",
                                "matchingSignals": ["device_cookie_id", "local_storage_id"] }]
}
```

With `APP_ENV=production` the field is omitted: telling a user which
identifiers linked their accounts would show an abuser what to delete, and other
accounts' emails are personal data.

### Transactions and concurrency
The handler (`src/server/handler/service/redeem.go`) runs in one transaction:

1. `SELECT … FOR UPDATE` the promotion by code (reject unknown/inactive).
2. Load observations sharing a linking signal → `FindLinkedAccounts`.
3. `HasApprovedRedemption` for the current account.
4. `GetApprovedRedemptionsByAccounts` for the linked accounts.
5. `AssessRedemption`, then insert the observation and the redemption.

The row lock serializes attempts on the same promotion; under PostgreSQL's
default READ COMMITTED, every query after the lock sees the redemptions
committed by earlier attempts. Concurrent requests by one account yield one
`approved` and `denied` for the rest; two accounts sharing identifiers yield one
`approved` and one `pending_review`. The `redemptions_single_approval_idx`
unique index remains the last line of defense. The transaction has a 10 s
timeout (attempts may wait for the lock); any error rolls everything back.

## Tests

```sh
cd be && go test ./...
```

- `src/detection`: pure unit tests (no database or network).
- DAO and `src/server/route` tests use Supabase (`be/.env`), each inside a
  rolled-back transaction; skipped without `DATABASE_URL`. The two concurrency
  tests commit real transactions on a temporary promotion and delete their own
  records afterwards.

## Schema
The schema is managed on Supabase, not migrated by the code.
`migrations/signals.sql` adds the V2 signal columns to `observations`
(additive and nullable).

## Known limitations
- Another browser on the same machine shares only the device profile and the
  network: without other evidence it stays below the review threshold.
- Identical machines (same model, OS and browser) may share the visitor ID and
  the device profile; on a shared network they reach the threshold.
- Identifiers and the fingerprint are client-controlled and can be forged or
  shared; `c.IP()` is the proxy's address unless Fiber's `ProxyHeader` is set.
- No transitive correlation (A–B and B–C does not link A–C).
- The promotion lock serializes all redemptions of a promotion; fine for a
  prototype, a bottleneck at high volume.
- `GetMatchingObservations` is unbounded: a widely shared signal (a common
  device profile or postal code) returns many rows.
- Scores are hand-set heuristics, not calibrated.
