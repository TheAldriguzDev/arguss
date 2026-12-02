# Argus — Fixing and validating the fingerprinting integration

**Base revision** `702c8b1` (`v2`, merge of Giovanni's fingerprinting work),
reviewed in [`../integration_review/TECHNICAL_REPORT.md`](../integration_review/TECHNICAL_REPORT.md).
**Scope** fix the problems that review found in signal collection,
validation and retrieval, then validate the integrated system. Scoring
weights, aggregation, graph traversal and decision policy are unchanged.
Nothing is committed.

Throughout, **verified** means executed and observed in this session (tests,
E2E runs, Supabase queries); **assumption** marks what was not verified.

## 1. Summary

| Area | Problem (review / found here) | Fix |
|---|---|---|
| Fingerprint validation | Component values, types, visitor ID/version only loosely checked; a malformed version or a mistyped component was stored and compared | Strict per-component validation (types, ranges, enums), unsupported components ignored, canonical re-encoding; visitor ID stored only with a valid `major.minor.patch` version; parts validated independently |
| Device hash | A hash from **one** component (e.g. only the timezone) | ≥ 5 of 7 valid components, screen resolution required, every group (display, hardware, system); versioned hash scheme |
| Version compatibility | `fingerprint_version` stored and ignored | Visitor IDs compared only between identical known versions, in SQL retrieval and in the matcher; device hash version-independent |
| Frontend | Every request waited for FingerprintJS, without a deadline | 2 s bound (`FINGERPRINT_TIMEOUT_MS`); collection continues for later requests |
| Network metadata | `c.IP()` = socket peer = possibly the reverse proxy; locally always loopback; unbounded headers | Client = TCP peer, or rightmost untrusted `X-Forwarded-For` entry behind a configured `TRUSTED_PROXIES`; only public unicast addresses stored; bounded printable headers |
| Shipping address | Validated before normalization: `"..."` or `"  "` accepted and stored empty | Re-validated after normalization (400 before any write); incomplete addresses never match |
| Candidate retrieval | Unbounded `OR` query, oldest first; unbounded graph batch queries | One tiered query (identifiers 500, fingerprint 100, address 100 rows, newest first, deterministic); graph batch queries 1000 rows; truncation reported (API, log, honeypage) |
| Database | Only `signals.sql` checked in | `baseline.sql` and `email_features.sql` reconstruct the live schema; verified in a temporary local cluster; no live change needed |
| Security | Connection errors could print connection details | `database.SanitizeError` on every connection error |
| **Found here** | Tier query precedence bug (`A OR B AND NOT C`), exposed by E2E scenario M | Parenthesized disjunction; test strengthened and shown to fail on the old query |

**Results.** All Go packages pass (full suite against Supabase), `gofmt` and
`go vet` clean. E2E: 13 scenarios, 37 attempts, 12/12 checked scenarios
(21/21 checked attempts) as expected. Regression: see
[§13](#13-regression-testing).

## 2. Files created and modified

Backend (`be/`):

| File | Change |
|---|---|
| `src/server/handler/browser/fingerprint.go` | **new**: `ParseFingerprint`, component validators, `deviceHash` and its requirements |
| `src/server/handler/browser/network.go` | **new**: `clientIP` (trusted proxies, right-to-left `X-Forwarded-For`, public-address check), `headerValue` |
| `src/server/handler/browser/signals.go` | `AddSignals` now only assembles validated signals |
| `src/config/config.go` | `TRUSTED_PROXIES` → `config.TrustedProxies` (`parseTrustedProxies`) |
| `src/detection/correlation.go` | `sameFingerprint` (visitor ID and same version) |
| `src/detection/address.go` | `CompleteAddress`; `sameAddress` requires both addresses complete |
| `src/detection/graph.go` | Retrieval limit constants; batch lookups return a truncation flag; `TruncatedByObservations` |
| `src/database/DAO/observation/observation.go` | Tiered `GetMatchingObservations` (`MatchLimits`, truncated tiers); limited batch queries (`newest`) |
| `src/server/handler/service/redeem.go` | Address re-validation after normalization; retrieval limits, `ObservationRetrieval` in the response and log |
| `src/database/db.go` | `SanitizeError` on connection errors |
| `src/database/testdb/testdb.go` | Comment: errors already sanitized |
| `migrations/baseline.sql`, `migrations/email_features.sql` | **new**: reproducible schema |
| Tests (new) | `browser/network_test.go`, `config/config_test.go`, `database/db_test.go`, `detection/validation_test.go`, `DAO/observation/signals_test.go`, `route/redeem_signals_test.go` |
| Tests (updated) | `browser/signals_test.go` (rewritten for the new rules), `DAO/observation/observation_test.go` (signatures), `detection/detector_test.go`, `detection/graph_test.go` (version in fixtures, fake lookup signature), `route/redeem_test.go`, `route/redeem_email_test.go` (IP expectations, see §10) |
| `README.md`, `src/detection/detection.md` | Signal validation, compatibility, IP attribution, limits, schema, tests |

Frontend (`fe/`): `src/js/api.js` (fingerprint timeout),
`src/js/signals/fingerprint.js` (comments), `src/js/pages/honey.js` (retrieval
truncation note, text only), `README.md`.

Evaluation: `evaluation/README.md` (index) and this directory. Earlier
evaluation directories are unchanged.

## 3. Database verification

**Method (verified).** `scripts/schema_inspect.sql` read the live catalog
through `safe_psql.mjs` (`raw/schema-inspection.txt`); `scripts/data_profile.sql`
profiled the signal columns (`raw/data-profile-pre-run.txt`).

| Item | Live Supabase | Repository before | Status |
|---|---|---|---|
| Observation columns `fingerprint_id`, `fingerprint_version`, `fingerprint_components`, `device_hash`, `ip_address`, `user_agent`, `accept_language`, `address`, `normalized_address` | present, nullable, expected types | `signals.sql` | ✅ compatible |
| `observations_fingerprint_id_idx`, `observations_device_hash_idx`, `observations_postal_code_idx` (country, postal code) | present | `signals.sql` | ✅ |
| Identifier and account indexes on `observations` | present | **missing** | migration added |
| `account_email_features` (12 columns, PK/FK cascade), 4 B-tree + 2 GIN trigram indexes | present | **missing** | migration added |
| Constraints: event type, status, risk 0–100, normalized email, role, status; FKs (observations and features cascade, redemptions not); `redemptions_single_approval_idx` | present | **missing** | migration added |
| Extensions: `pg_trgm` 1.6 in `extensions` (required); `pgcrypto`, `uuid-ossp`, `pg_stat_statements`, `supabase_vault` (Supabase defaults, unused: `gen_random_uuid()` is built in since PostgreSQL 13) | present | **missing** | `email_features.sql` creates `pg_trgm` |
| Row-level security enabled, **no policies** (Data API denied; the backend connects as owner) | all 5 tables | **missing** | migration added |
| Legacy `accounts.canonical_email`, `accounts.password_reuse_tag` (+ indexes), unused by the code | present | **missing** | reproduced and documented as legacy |
| Triggers | none | — | — |

**Missing migrations (fixed in the repository, not applied).**
`be/migrations/baseline.sql` and `be/migrations/email_features.sql` reconstruct
the live schema; order `baseline` → `email_features` → `signals`; all
idempotent. **Verified** in a temporary local PostgreSQL 14 cluster (scratch
directory, deleted afterwards): applied twice without errors, then the same
inspection was diffed against Supabase (`raw/migration-reproduction-check.txt`):
columns, indexes, constraint definitions, triggers and RLS are identical. The
only differences are the order of constraint rows (by table creation order)
and Supabase's `pgcrypto` copy of `gen_random_uuid`.

**Live data before the experiments (verified).** 813 observations: 4 with a
fingerprint (all version 5.3.0, 7 components, hence still valid), 8 with a
(loopback) IP, 2 with an address, all complete. Historical device hashes use
the unversioned scheme and never equal a new hash (§5); loopback IPs cannot
match because new observations never store loopback.

**Database changes requiring approval: none required.** The fixes need no
schema change. Optional, for your decision:

1. Apply nothing to Supabase: the two new files are no-ops there.
2. *(optional, not needed at current volume)* composite indexes for the
   ordered tiers at scale, e.g. `(fingerprint_id, created_at DESC)`,
   `(device_hash, created_at DESC)`: today the plan is a bitmap scan plus sort
   executing in 1 ms for 209 rows (`raw/explain-retrieval.txt`).
3. *(optional)* persist retrieval truncation with the redemption (today it is
   in the API response and the log only); this needs a column or a change of
   the stored JSON, so it was not done.

No GORM AutoMigrate was used.

## 4. Browser fingerprint validation

Implemented in `browser/fingerprint.go`; the backend README has the table.
Rules:

- The header must be ≤ 4,096 bytes and a JSON object; otherwise nothing is
  recorded. Each part is then validated **independently**, so a broken visitor
  ID does not discard valid components and vice versa.
- `visitorId`: 32 lowercase hex characters, and `version`:
  `major.minor.patch` (digits only). Both or neither are stored.
- Components (the seven supported ones; others ignored):
  `screenResolution` `[w, h]` integers 1–20000 (FingerprintJS allows `null`
  elements: rejected); `colorDepth` integer 1–64; `colorGamut`
  `srgb|p3|rec2020`; `hardwareConcurrency` integer 1–1024; `touchSupport`
  exactly `{maxTouchPoints 0–256, touchEvent bool, touchStart bool}`;
  `timezone` IANA name or `UTC±N`, ≤ 64; `platform` printable ASCII, ≤ 64, not
  blank. JSON `null`, strings for numbers, non-integers and out-of-range values
  are invalid. Value types follow the FingerprintJS sources (`src/sources/*.ts`).
- Valid components are re-encoded canonically (`8.0` → `8`, fixed key order).
- Invalid data never produces evidence: invalid parts are not stored, so they
  are neither retrieved nor matched (verified: F3 stored nothing; verify.sql
  §2–4).
- Persistent identifiers are validated separately by the middleware and are
  unaffected (verified: `TestRedeemInvalidFingerprintKeepsIdentifiers`,
  scenario E).
- The values remain client-reported: a client can send any valid-looking
  fingerprint (F/G simulate exactly that). They are correlation signals, never
  authenticated identifiers.

## 5. Device hash requirements

| Rule | Rationale |
|---|---|
| ≥ 5 of the 7 components valid (`MinDeviceHashComponents`) | Each component has low entropy (most desktops: color depth 24, no touch, `MacIntel`/`Win32`, a common timezone); few components collide across unrelated devices |
| `screenResolution` required | The most distinctive component of the set |
| One component per group: display (resolution, depth, gamut), hardware (threads, touch), system (timezone, platform) | Diversity: five display-only or system-heavy values still describe little of the device |
| SHA-256 of `argus-device-hash-v1\n` + canonical JSON (sorted keys) | Deterministic; order and formatting independent (verified: `TestDeviceHashDeterministic`); the scheme prefix versions the encoding/algorithm |
| No fuzzy/component-level matching | Out of scope |

Hashes of the earlier scheme (no prefix, any number of components) cannot
equal a new hash: old one-component hashes can no longer link new
observations. Even with these rules the hash identifies a **device profile**,
not a device: two identical laptops in the same timezone share it. It keeps
its weight (30) and is never a graph edge.

## 6. Fingerprint version compatibility

FingerprintJS's version policy states that it "tries to keep visitor
identifiers the same within a minor version" and that "some visitor
identifiers may change within a minor version due to stability fixes". The
conservative policy is therefore **exact version equality**:

- Visitor IDs are compared only when both observations carry the **same,
  known** version. Missing or malformed versions are never compatible (and a
  visitor ID without a valid version is not stored).
- Retrieval: `fingerprint_id = ? AND fingerprint_version = ?`; matcher:
  `sameFingerprint` requires both equal. Verified to agree on the same rows
  (`TestGetMatchingObservationsFingerprint` compares DAO retrieval and
  `FindLinkedAccounts`) and in E2E (verify §8–9: 173/173 fingerprint links
  have a same-version observation; 0 of 243 cross-version pairs linked by
  visitor ID).
- The device hash is version-independent; it depends on the validated
  component representation and the hash scheme. **Verified** with a real older
  library: FingerprintJS 4.6.2 in the same browser produced another visitor ID
  (`a5c438a3…`) but identical components, so the device hash matched (G2: 30 +
  headers 10 = 40). A future version that reports a component differently
  would fail validation or change the hash; a change of encoding must bump the
  scheme.
- Upgrading the pinned 5.3.0 therefore resets visitor-ID evidence until new
  observations accumulate (device hash and identifiers continue to work).

## 7. Fingerprint collection timeout

`api.js` starts collection at page load (in parallel with `/browser/init`,
unchanged) and requests wait for it at most `FINGERPRINT_TIMEOUT_MS` = 2,000
ms via `settleWithin`; collection keeps running and later requests carry the
result. `getFingerprint()` already returned `null` on import or collection
failure. Verified in Chrome: a CDN delayed 20 s (H) let signup go out
**1,856 ms** after submit and `/api/promotions` **2,048 ms** after navigation,
without fingerprint; a blocked CDN (E, J, K) caused no measurable wait (1–3 ms).
With a normal CDN requests waited 1–300 ms. Logout uses the same bound (not
measured separately). 2 s is a judgment: long enough for a typical CDN load and
collection observed here, short enough not to block authentication noticeably.

## 8. Network metadata reliability

**Current deployment (verified locally; production not in the repository).**
The backend listens directly on `:3000`; the frontend calls
`http://localhost:3000`; there is no reverse proxy, Dockerfile or deployment
configuration in the repository. Fiber is configured without `ProxyHeader`
or trusted proxies, so `c.IP()` is the TCP peer: **127.0.0.1** for every local
request (the 8 historical IPs are all loopback), and `0.0.0.0` for in-memory
test requests. A production deployment behind a load balancer would have
recorded the balancer's address for every user.

**Client IP determination.** `clientIP`: the TCP peer, unless it is in
`TRUSTED_PROXIES`; then `X-Forwarded-For` (all header lines) is read from the
right, skipping trusted proxies, and the first other address is the client.
Entries to its left were written by the client and are ignored. Fiber's
`ProxyHeader` is deliberately not used: it returns the leftmost,
client-controlled entry.

**IP evidence is unreliable (stored as NULL)** when: the peer is a trusted
proxy and the header is missing, malformed (e.g. with a port) or contains only
trusted proxies; or the resulting address is loopback, private (RFC 1918,
ULA), link-local, unspecified or otherwise not global unicast (a local client,
an unconfigured proxy, a container or LAN network). Shared public addresses
(NAT, CGNAT, mobile carriers, VPNs) remain possible and are the reason IP is
only supporting evidence. `User-Agent` (≤ 512) and `Accept-Language` (≤ 256)
are stored when printable ASCII; they are client-controlled.

**Rules preserved.** IP and headers still never link accounts alone
(verified: I2 shared the only IP and was not linked; verify §11: 0 entries with
only supporting signals). Verified behind a simulated trusted proxy (I, proxy
run): the forwarded `198.51.100.23` was stored and added 15 to a linked
account; with the default configuration the same injected header was ignored.

## 9. Shipping address validation

`NormalizeAddress` and the comparison rules (same country, postal code and
house number, street similarity ≥ 0.85, city ignored) are unchanged.
`CompleteAddress` requires every normalized field to be non-empty; the redeem
handler rejects incomplete addresses with 400 **before** any write, and
`sameAddress` refuses incomplete addresses on either side (historical rows
included). The address is stored as submitted (`address`) and normalized.
Verified: `TestRedeemRejectsEmptyNormalizedAddress` (7 cases, nothing stored),
scenario L (400 twice, "Redemption failed", then approved; verify §12: no
extra redemption or observation), J (other spelling and a typo matched: 40 +
headers), K (no match).

## 10. Candidate retrieval limits

| Constant (`detection/graph.go`) | Value | Applies to |
|---|---:|---|
| `MaxIdentifierObservations` | 500 | direct tier 1: device cookie or local storage ID |
| `MaxFingerprintObservations` | 100 | direct tier 2: visitor ID (same version) or device hash |
| `MaxAddressObservations` | 100 | direct tier 3: country + postal code |
| `MaxGraphObservations` | 1000 | each browser batch query of the graph expansion |

- **One query**: `UNION ALL` of the tiers; an observation belongs to its
  first matching tier (`... AND (<earlier tiers>) IS NOT TRUE`), so a strong
  match never consumes a weak tier's budget and weak matches never crowd out
  persistent identifiers. Each tier keeps its **newest** rows
  (`created_at DESC, id`): deterministic, and recent evidence first.
- Each tier fetches `limit + 1` rows; the extra row means truncated. Truncated
  tiers are returned in `detection.observations.truncated`, logged as a
  `WARNING ... direct links are not exhaustive`, and shown under the
  correlated accounts on the honeypage. Graph batch truncation sets
  `exploration.truncatedBy = "max_graph_observations"`.
- Transactions and locking are unchanged (the query runs inside the
  redemption transaction under the promotion lock).
- Limits are judgment values for this prototype: 500 rows of one browser are
  far beyond normal use, 100 rows of one device profile or postal code already
  indicate a shared or very common value.
- **Verified**: DAO tests (`TestGetMatchingObservationsLimits`: priority,
  newest-first order, exact limit not truncation, determinism;
  `TestBatchQueryLimits`); E2E M (M2 retrieved through a truncated tier, M3
  through the identifier tier); EXPLAIN (indexes used, 1.0 ms).
- **Bug found and fixed during validation.** The first version built
  `(visitor) OR (hash) AND (identifiers) IS NOT TRUE`; SQL precedence bound
  the exclusion to the hash branch only, so the current browser's own rows
  re-entered the fingerprint tier and crowded out other accounts. The DAO test
  missed it (its strong row matched by hash only); E2E preliminary run M showed
  it (0 links, truncated tier). The disjunction is now parenthesized and the
  test's strong row matches by visitor ID too; the test fails on the old query
  and passes on the fix (verified).

## 11. Unit and integration tests

`cd be && go test -count=1 ./...` → `raw/go-test-all.txt`; `gofmt -l .` and
`go vet ./...` → `raw/gofmt-vet.txt`. DB-backed tests ran against Supabase.

**Executed (verified, final run after all experiments):** all 14 packages
with tests pass: **148 top-level tests, 416 including subtests, 0 failed,
0 skipped** (DB tests against Supabase, none skipped). `gofmt -l .` lists
nothing; `go vet ./...` exits 0. Not executable here: nothing (no package
lacks a database or network dependency it needs). Frontend: no automated
test suite exists; the timeout was validated in Chrome (§7, scenario H).

One failure occurred in the first final run and was fixed: the new
`TestRedeemAddressCorrelation` used the same fixed Milan address as E2E
scenarios J/K, so it also matched those committed synthetic accounts. The
test now uses a unique postal code per case, and the fingerprint fixtures of
`redeem_signals_test.go` use random screen widths, so committed data can never
match them. Product code was not changed for this.

| Required coverage | Tests (pure unless marked DB) |
|---|---|
| Valid and invalid component values | `TestParseComponents` (32 cases) |
| Missing components, incomplete payloads | `TestDeviceHashRequirements`, `TestParseFingerprintPartsAreIndependent` |
| Insufficient components for a hash | `TestDeviceHashRequirements` (only timezone, 4 components, no resolution, missing group, invalid fifth) |
| Deterministic hash, order independence | `TestDeviceHashDeterministic` |
| Version compatibility | `TestParseFingerprintVisitorID`, `TestFingerprintVersionCompatibility`; DB: `TestGetMatchingObservationsFingerprint`, `TestRedeemFingerprintCorrelation` |
| Missing or malformed payloads | `TestAddSignalsInvalidFingerprint`, `TestParseFingerprintOversized`; DB: `TestRedeemInvalidFingerprintKeepsIdentifiers` |
| Unreliable network metadata | `TestClientIP` (18 cases), `TestHeaderValue`, `TestParseTrustedProxies`; DB: `TestRedeemSharedNetwork` |
| Address validation after normalization, empty fields | `TestCompleteAddress`, `TestEmptyNormalizedAddressNeverMatches`; DB: `TestRedeemRejectsEmptyNormalizedAddress`, `TestRedeemAddressCorrelation` |
| Retrieval limits and ordering | `TestRetrievalLimits`, `TestExplorationTruncatedByObservations`; DB: `TestGetMatchingObservationsLimits`, `TestBatchQueryLimits` |
| Persistence (signup, login, redemption) | DB: `TestObservationSignalsPersistence`, `TestSignupAndLoginPersistSignals`, `TestRedeemPersistsSignals` |
| Sanitized connection errors | `TestSanitizeError` |
| Rollback, concurrency (existing) | DB: `TestRedeemRollsBackOnPersistenceFailure`, `TestPersistSignupRollback`, `TestRedeemConcurrentSameAccount`, `TestRedeemConcurrentSharedIdentifiers` |

**Changed expectations (intentional fix, annotated in the tests).**
In-memory test requests come from `0.0.0.0`, which the merged code recorded
as an IP and matched between all test requests (+15). It is now unreliable:
`TestRedeemPersistsAssessment` single identifier 95 → **80**;
`TestRedeemIndirectCorrelation`, `TestRedeemDetectionVisibility`,
`TestRedeemBrowserAndEmailSameAccount` lose `ip_address` from the expected
signals. `TestExploreLinkedAccountsNonEdgeSignal` and
`TestFindLinkedAccountsSignals` now give their fingerprint fixtures a version
(a visitor ID without version no longer matches). `signals_test.go` was
rewritten: its previous fixture (2 components) no longer yields a hash.
Reliable IP evidence is covered by the new `TestRedeemSharedNetwork`.

## 12. End-to-end experiments

Setup, per-scenario signals, expected and observed results, screenshots and
the database verification are in [`README.md`](README.md) and `results.csv`
(one row per attempt: sent and stored fingerprint, hash, components, IP,
address, API/DB/UI status and score, linked accounts with signals and
contributions, retrieval rows and truncation, graph queries, latency, signup
wait, promotions delay, expectation). Key points:

- **Real vs simulated.** Real: A, B, E, H, J, K, L, M (real FingerprintJS
  5.3.0 in headless Chrome; E, H, J, K additionally block or delay the CDN by
  interception), C (real Chrome and Brave on one device), G2 (real
  FingerprintJS 4.6.2). Simulated: D and I2 (CDP device emulation: screen,
  threads, touch, timezone, platform, user agent), F and G3 (a stand-in
  library returning chosen values), the trusted proxy in I (header injected by
  interception). **No experiment used a second physical device**, so nothing
  here establishes cross-device stability or discrimination between real
  devices.
- **Fingerprint stability (A, B, verified).** One visitor ID and one hash
  across signup, redeem, login of A1 and across accounts and deleted storage
  (B). Across browsers (C) and with only the timezone changed (D3) both
  changed.
- **Risk and decisions** are as expected in 21/21 checked attempts; API,
  Supabase and honeypage agree on every attempt.
- **False-positive exposure.** All fresh Chrome profiles of this machine link
  at 90 (visitor ID + hash + headers). The scenarios isolate risk with one
  promotion per scenario; the regression (shared `WELCOME20`) shows the effect.

## 13. Regression testing

**What was run (verified).** The four earlier drivers — V1 baseline
(`baseline_v1/scripts/e2e.mjs`, 12 attempts), graph
(`email_correlation/scripts/regression/graph/e2e_graph.mjs`, 10), email
(`email_correlation/scripts/e2e_email.mjs`, 33) and multi-signal/pending
reviews (`multisignal_graph/scripts/e2e_multisignal.mjs`, 21: pending-review
evidence in A/B/F, duplicate prevention in H) — in two passes against the
fixed backend (default configuration):

1. **Fingerprint blocked** (`scripts/regression/*_no_fingerprint.mjs`: copies
   whose only change is a Chrome flag resolving `cdn.jsdelivr.net` to nothing).
   This isolates every non-fingerprint behaviour of the merged code.
2. **Fingerprint enabled**: the original drivers, unchanged.

Each rerun was built with the original CSV builders
(`scripts/regression/compare_pass.sh`), compared column by column with the
last pre-integration reruns (`multisignal_graph/regression/*`, 2026-12-01,
and `multisignal_graph/results.csv`) using the existing
`compare_regression.mjs`, and every changed decision or score was attributed
by `scripts/classify_regression.mjs` from the evidence in the rerun's API
response. Outputs: `regression/{no_fingerprint,fingerprint}/<driver>/`.

**Pass 1 — fingerprint blocked (76 attempts):**

| Driver | Run | Decision or score changed | Cause | Signal-only changes | Other differences |
|---|---|---|---|---|---|
| V1 | `202612012220` | 2 (D B#1, E B#1: pending_review 80 → **90**) | `http_headers` +10 on a linked account | 2 | `ui_matches_db`/`functional_result` false in 4 rows |
| Graph | `202612012222` | 0 | — | 6 | same builder flags in 6 rows |
| Email | `202612012224` | 0 | — | 4 | none |
| Multi-signal | `202612012227` | 0 | — | 7 | D: `expectation_met` false |

- **No decision changed and no change is unexplained.** All scores of the
  graph, email, mixed-path, pending-review and duplicate scenarios are
  identical; the multi-signal run's own invariants hold
  (`raw/supabase-verification-202612012227.txt`).
- The only score changes and all signal-only changes come from
  **`http_headers`**: every headless Chrome sends the same `User-Agent` and
  `Accept-Language`, which Giovanni's weighting adds (+10) to an account linked
  by another signal (single identifier 80 → 90; capped at 100 otherwise).
- The builder flags are **not** UI errors: the V1 and graph builders map only
  the chips "Device cookie" and "Local storage", so the new "User agent and
  language" chip reads as a mismatch. `scripts/check_ui_signals.mjs` (all
  honeypage labels) finds the UI consistent with the API in **12/12** V1 and
  **10/10** graph attempts. The multi-signal D check compares the path step's
  signals literally; the step now also lists `http_headers` (edge still 100,
  score still 86).
- No IP evidence appeared (loopback peer): the merged code at `702c8b1` would
  have added +15 to every such link (as in its route tests); that is removed
  by the network fix.

**Pass 2 — fingerprint enabled, original drivers (76 attempts):**

| Driver | Run | Changed | approved → pending_review | denied → pending_review | pending_review, other score | Cause |
|---|---|---|---|---|---|---|
| V1 | `202612012229` | 11/12 | 7 | 1 | 3 | fingerprint |
| Graph | `202612012231` | 10/10 | 9 | 0 | 1 | fingerprint |
| Email | `202612012233` | 33/33 | 27 | 1 | 5 | fingerprint |
| Multi-signal | `202612012237` | 18/21 | 10 | 1 | 7 | fingerprint |

- **72/76 attempts changed, all attributed to `fingerprint_id` +
  `device_hash` links; 0 unexplained, 0 IP.** Every fresh Chrome profile of
  this machine reports the same visitor ID and device hash, and all drivers
  redeem the shared `WELCOME20`, so each new account is linked at 90 (50 + 30
  + 10) to every earlier same-machine account (12 → 53 linked accounts per
  attempt). The first fingerprinted `WELCOME20` redemption (V1 A A#1) stayed
  approved; afterwards almost every attempt is `pending_review` at 90, or at 81
  (= 90 × 0.9) once the linked accounts' own attempts are themselves pending.
- **Cascades.** Scores of previously sent-to-review attempts drop from 100 or
  95 to 90 or 81, because their linked accounts are now pending (weight 0.9)
  rather than approved. The three "duplicate" second attempts (V1 G A#2,
  email Q B#2, multi-signal H A#2) are `pending_review` instead of `denied`:
  the first attempt was not approved, and the unchanged duplicate rule needs an
  approved redemption (the same pre-existing behaviour as multi-signal F,
  repeated pending attempts). Duplicate prevention itself is unchanged and
  passes in the Go tests (`TestRedeemDuplicate`, concurrency tests).
- In this pass every link is direct (depth 1), so graph, mixed-path and email
  evidence are present but dominated; pass 1 is the regression of those
  features. The multi-signal invariants hold (`raw/supabase-verification-202612012237.txt`:
  stored previous statuses 1088/1088, risk = highest contribution 21/21, no
  self or duplicate links).
- UI vs API with all labels: 12/12 V1, 10/10 graph.

**Classification.**

| Change | Origin |
|---|---|
| +10 `http_headers` on linked accounts (V1 80 → 90), header chips, path steps listing `http_headers` | **Intentional, Giovanni** (weighted scoring) |
| Same-device fingerprint links (pass 2: 72/76 attempts, mostly approved → pending_review), including the duplicate cascade | **Intentional, Giovanni** (fingerprinting), amplified by the single-device test setup: a false-positive pattern for shared or identical machines, not a code regression |
| No IP evidence locally (merged code: +15 for every loopback link) | **Intentional, this task** (network fix) |
| Visitor IDs ignored across versions; no hash from < 5 components; incomplete addresses rejected | **Intentional, this task**; no earlier scenario used them |
| Unexpected regressions | **None found** |

Screenshots: pass 1 keeps all screenshots; pass 2 keeps four representative
ones (`regression/fingerprint/screenshots/`, downscaled), because each lists
50+ correlated accounts (≈ 10 MB per image, 550 MB in total); all are
reproducible with the drivers. The original reports are unchanged.

## 14. Performance considerations

- Direct retrieval stays one query; `observations.rows` grew to ~100–210 rows
  on this machine because every attempt retrieves its device's fingerprint
  rows (capped at 100 + identifiers). Server execution 1.0 ms for 209 rows
  (EXPLAIN); the logged client-side durations (≥ 200 ms in 23/32 redemptions,
  mean 396 ms) are dominated by Supabase round trips and row transfer
  (`SELECT *` with JSONB components and addresses). Selecting fewer columns
  would reduce transfer; not done (no measured need, keep the model simple).
- Graph batch queries unchanged in number; now bounded in rows.
- The added work runs inside the promotion lock, as before. No controlled
  latency comparison was run; the session's Supabase latency was high
  (single-row inserts logged at ≥ 200 ms, mean 348 ms), so **no overhead or
  improvement is claimed**.
- Frontend: at most 2 s added to requests when the CDN is slow; ~0 when it
  is unreachable.

## 15. Remaining limitations

- **Client-controlled evidence.** Fingerprints, identifiers and headers can be
  forged, replayed or randomized (Brave already varies its values). Validation
  only rejects malformed data, not plausible lies.
- **Same-device collisions.** Identical machines, shared and public computers
  and fresh profiles on one machine share visitor ID and hash: 90 between any
  two accounts, enough for review with an approved redemption. This is the
  review's "overlapping evidence" finding (visitor ID 50 + hash 30 derive
  from overlapping inputs) and is a scoring question left to the scoring
  redesign.
- **Exact device hash** breaks on any component change (browser, timezone,
  external monitor). No fuzzy matching (out of scope).
- **Version pinning** resets visitor-ID evidence at every library upgrade.
- **IP evidence** requires a correct `TRUSTED_PROXIES`: a wrong list either
  drops IP evidence (safe) or, if a client-reachable address is trusted, lets
  clients choose their IP. Shared public IPs remain common.
- **Truncation** is reported but not persisted with the redemption; on a busy
  device profile older accounts drop out of direct retrieval (observed: 21/37
  attempts).
- Not addressed (out of scope, from the review): weak direct links hiding
  stronger mixed paths, first/second-hop evidence asymmetry, honeypage wording
  that implies network evidence can link, evidence provenance and scoring
  version in stored explanations.

## 16. Security

- Synthetic accounts only; random per-run password never stored; IPs from
  documentation ranges.
- Database access only through `safe_psql.mjs` (PG* variables, redacted
  output); backend logs through `redact_log.mjs`; Go connection errors now
  pass through `database.SanitizeError` (unit-tested with a synthetic
  password, user and host).
- Secret scan after all runs (`raw/secret-scan.txt`): 180 text files of this
  evaluation, the review, migrations, backend and frontend sources: **0**
  occurrences of the real password, user, host or JWT secret; 6 pattern hits,
  all synthetic placeholder URLs in test files. The run password appears in no
  output. Backend logs are redacted and use repo-relative paths.
- Nothing was deleted from Supabase. Synthetic promotions created for the
  scenarios were deactivated (an `UPDATE` of records created by this session).
