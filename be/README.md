# Argus Backend
The argus backend is responsible for:
- Expose all the REST APIs
- Handle authentication and authorization
- Interact with Supabase
- Receive and validate the data coming from the browser
- Retrieve the previous data to analyze
- Request an evaluation to the detection engine
- Save the result and handle the redemption

## Detection engine (V1: persistent browser identifiers)

`src/detection` is pure Go: no GORM, Fiber, database queries or HTTP. The
redemption handler retrieves the data, the engine returns a deterministic result.

| File             | Responsibility                                              |
|------------------|-------------------------------------------------------------|
| `correlation.go` | Account correlation: `FindLinkedAccounts`, `LinkedAccountIDs` |
| `scoring.go`     | Score constants, per-account score, redemption decision     |
| `detector.go`    | Risk assessment: `AssessRedemption`, result types           |

```go
FindLinkedAccounts(current models.Observation, history []models.Observation) []LinkedAccount
LinkedAccountIDs(linked []LinkedAccount) []uuid.UUID
AssessRedemption(attempt RedemptionAttempt) Result
```

**Account correlation.** An account is *potentially linked* when any of its
observations (signup, login or redeem) shares the device cookie ID **or** the
local storage ID with the current observation. The current account is
excluded, missing and nil UUIDs never match, and signals are aggregated per
account: repeated observations never add strength, and both signals may come
from different observations of the same account. Only direct matches are
considered (no transitive links). Linked accounts are sorted by account ID;
signals are always `device_cookie_id`, then `local_storage_id`.

**Promotion abuse.** Being linked is not abuse. A linked account adds risk only
if it already has an **approved** redemption of the **same** promotion
(pending, denied and other promotions are ignored):

| Signals shared with that account | Score |
|----------------------------------|------:|
| none                             |     0 |
| device cookie only               |    80 |
| local storage only               |    80 |
| both                             |   100 |

The final score is the **maximum** individual score (never a sum): a cookie
matching one account and a local storage ID matching another stay at 80.
Scores are heuristic indicators, not probabilities. Constants live in `scoring.go`.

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
Body `{"code": "WELCOME20"}`. The account and identifiers come from the
middleware, never from the body.

| Status | Meaning                                                        |
|--------|----------------------------------------------------------------|
| `201`  | `{"redemptionId", "code", "status"}`, status is `approved`, `pending_review` or `denied`; plus `detection` in development (below) |
| `400`  | Invalid JSON, missing/blank code (max 64 chars), or missing/invalid browser identifiers |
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
2. Load observations matching either identifier → `FindLinkedAccounts`.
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

## Known limitations (V1)
- Only the two persistent identifiers are used: deleting both (or using another
  browser/profile/incognito window) defeats detection.
- Identifiers are client-controlled and can be forged or shared.
- No transitive correlation (A–B and B–C does not link A–C).
- The promotion lock serializes all redemptions of a promotion; fine for a
  prototype, a bottleneck at high volume.
- `GetMatchingObservations` is unbounded: a widely shared identifier returns
  many rows.
- Scores are hand-set heuristics, not calibrated.
