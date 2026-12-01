# Argus Backend
The argus backend is responsible for:
- Expose all the REST APIs
- Handle authentication and authorization
- Interact with Supabase
- Receive and validate the data coming from the browser
- Retrieve the previous data to analyze
- Request an evaluation to the detection engine
- Save the result and handle the redemption

## Detection engine (persistent browser identifiers + graph correlation)

`src/detection` is pure Go: no GORM, Fiber, database queries or HTTP. The
redemption handler retrieves the data, the engine returns a deterministic result.

| File             | Responsibility                                              |
|------------------|-------------------------------------------------------------|
| `correlation.go` | Direct correlation: `FindLinkedAccounts`, `LinkedAccountIDs`, linked account types |
| `graph.go`       | Indirect correlation: bounded BFS `ExploreLinkedAccounts`, limits |
| `scoring.go`     | Score constants, per-account score, redemption decision     |
| `detector.go`    | Risk assessment: `AssessRedemption`, result and reason types |

```go
FindLinkedAccounts(current models.Observation, history []models.Observation) []LinkedAccount
ExploreLinkedAccounts(current models.Observation, history []models.Observation, lookup GraphLookup) ([]LinkedAccount, Exploration, error)
LinkedAccountIDs(linked []LinkedAccount) []uuid.UUID
AssessRedemption(attempt RedemptionAttempt) Result
```

`GraphLookup` is a pair of functions (observations by account IDs, observations
by identifiers) supplied by the redemption handler through the observation DAO,
so the engine never touches the database.

**Account correlation.** An account is *potentially linked* when any of its
observations (signup, login or redeem) shares the device cookie ID **or** the
local storage ID with the current observation. The current account is
excluded, missing and nil UUIDs never match, and signals are aggregated per
account: repeated observations never add strength, and both signals may come
from different observations of the same account. Signals are always
`device_cookie_id`, then `local_storage_id`.

**Graph correlation.** Observations implicitly form an account graph: two
accounts are adjacent when they used the same identifier. `ExploreLinkedAccounts`
runs a bounded breadth-first search from the **current redemption's**
identifiers (not all historical identifiers of the account):

1. Depth 1 (direct): `FindLinkedAccounts` on the observations matching the
   current identifiers, unchanged.
2. Depth 2 (indirect): load every observation of the depth-1 accounts (one
   batch query), take their identifiers not looked up yet, load every
   observation using them (one batch query), and link each unvisited account
   found through an intermediate account.

Visited accounts (the current one included) and looked-up identifiers are sets;
identifiers are keyed by kind, so a UUID used as a cookie never matches the same
UUID used as a local storage ID. Missing and nil UUIDs are never evidence.
An account reachable both directly and indirectly stays direct, with all its
direct signals. Each account appears once, at its shortest depth; with several
parents at that depth, the one with the smallest account ID is kept, so the path
is deterministic. Output order: depth, then account ID.

| Limit (constant in `graph.go`) | Value | When reached |
|---|---:|---|
| `MaxCorrelationDepth` | 2 | Deeper accounts are not explored (by design, not truncation) |
| `MaxLinkedAccounts` | 100 | No more indirect accounts are added; direct accounts are always all kept |
| `MaxIdentifierLookups` | 100 | Identifiers beyond the current two; the first 100 in a fixed order (cookies, then local IDs, by UUID) are looked up |
| `MaxGraphQueries` | 2 | 2 batch queries per level beyond depth 1 |

When a limit truncates the exploration, `Exploration.Truncated`/`TruncatedBy`
are set, the handler logs a warning stating that the linked accounts are not
exhaustive, and the honeypage shows a note.

```json
{ "accountId": "A", "correlationType": "direct", "depth": 1,
  "matchingSignals": ["device_cookie_id", "local_storage_id"], "path": ["C", "A"] }
{ "accountId": "B", "correlationType": "indirect", "depth": 2, "matchingSignals": [],
  "path": ["C", "A", "B"],
  "pathEvidence": [
    { "fromAccountId": "C", "toAccountId": "A", "matchingSignals": ["device_cookie_id", "local_storage_id"] },
    { "fromAccountId": "A", "toAccountId": "B", "matchingSignals": ["device_cookie_id", "local_storage_id"] } ] }
```

`matchingSignals` are only the identifiers shared with the **current** account,
so they are always empty for indirect accounts: the evidence of each step is in
`pathEvidence`. Graph connectivity is not proof that accounts belong to the same
person (shared computers, households).

**Promotion abuse.** Being linked is not abuse. A linked account adds risk only
if it already has an **approved** redemption of the **same** promotion
(pending, denied and other promotions are ignored):

| Evidence for that account         | Score |
|-----------------------------------|------:|
| none                              |     0 |
| indirect correlation (any path)   |    50 |
| direct: device cookie only        |    80 |
| direct: local storage only        |    80 |
| direct: both                      |   100 |

The final score is the **maximum** individual score (never a sum across
accounts, observations, paths or edges): a cookie matching one account and a
local storage ID matching another stay at 80, and an indirect account stays at
50 whatever the signals along its path. An indirect link alone is therefore
below the review threshold and approved, but its reason is still stored.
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
  }, {
    "code": "indirectly_linked_account_previous_redemption",
    "description": "An indirectly linked account has already redeemed this promotion.",
    "matchedAccountId": "…", "depth": 2, "path": ["…", "…", "…"]
  }],
  "potentialLinkedAccounts": [ /* direct and indirect entries, as above */ ]
}
```

Reason codes: `duplicate_redemption` (no account or signals), then, in linked
account order, `linked_account_previous_redemption` (direct: account and
signals) or `indirectly_linked_account_previous_redemption` (indirect: account,
depth and path, no signals) per linked account that already redeemed.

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
  "potentialLinkedAccounts": [{ "accountId": "…", "email": "a@example.com", "correlationType": "direct",
                                "depth": 1, "matchingSignals": ["device_cookie_id", "local_storage_id"], "path": ["…", "…"] }],
  "exploration": { "queries": 2, "identifierLookups": 2, "truncated": false, "elapsedMs": 121.3 }
}
```

`exploration` is the cost of the graph exploration (development only, not
stored); it is also logged for every redemption.

With `APP_ENV=production` the field is omitted: telling a user which
identifiers linked their accounts would show an abuser what to delete, and other
accounts' emails are personal data.

### Transactions and concurrency
The handler (`src/server/handler/service/redeem.go`) runs in one transaction:

1. `SELECT … FOR UPDATE` the promotion by code (reject unknown/inactive).
2. Load observations matching either identifier → `ExploreLinkedAccounts`
   (direct accounts, then at most 2 batch queries for depth 2:
   `GetObservationsByAccountIDs`, `GetObservationsByIdentifiers`).
3. `HasApprovedRedemption` for the current account.
4. `GetApprovedRedemptionsByAccounts` for the direct and indirect linked accounts.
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

- `src/detection`: pure unit tests (no database or network); `graph_test.go`
  drives the graph exploration with an in-memory `GraphLookup` that counts queries.
- DAO and `src/server/route` tests use Supabase (`be/.env`), each inside a
  rolled-back transaction; skipped without `DATABASE_URL`. The two concurrency
  tests commit real transactions on a temporary promotion and delete their own
  records afterwards.

## Known limitations
- Only the two persistent identifiers are used: deleting both (or using another
  browser/profile/incognito window) defeats detection, unless an account used
  in both browsers connects them (graph correlation).
- Identifiers are client-controlled and can be forged or shared.
- Graph exploration starts from the current redemption's identifiers only: an
  account redeeming from a new browser is not connected to its own other
  browsers' accounts (it finds nothing until another account shares this browser).
- Depth is capped at 2; longer chains are not detected.
- Graph connectivity is not identity: shared or public computers create
  indirect links between unrelated people. Indirect evidence alone never
  exceeds 50 and is never sent to review.
- The two graph queries run inside the redemption transaction, while the
  promotion row is locked (measured ≈ 60 ms per query against Supabase), so
  they lengthen the serialized section.
- The promotion lock serializes all redemptions of a promotion; fine for a
  prototype, a bottleneck at high volume.
- `GetMatchingObservations` and the graph batch queries are not row-limited:
  a widely shared identifier returns many rows (the limits bound accounts and
  identifiers, not rows).
- Scores are hand-set heuristics, not calibrated.
