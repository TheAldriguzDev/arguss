# Argus Baseline V1: persistent browser identifiers only

This directory freezes the first working version of the Argus promotion abuse
detection pipeline and its experimental results. It is the reference point
for comparing future detection signals (FingerprintJS, network signals,
account similarity, …).

```text
baseline_v1/
├── README.md                this document
├── results.csv              one row per redemption attempt (structured results)
├── scripts/
│   ├── e2e.mjs              Chrome driver for scenarios A–G (executed version, see §10)
│   ├── verify.sql           read-only Supabase verification queries
│   ├── export_results.sql   read-only export of the persisted outcomes
│   └── build_results_csv.mjs  builds results.csv from the browser and DB data
├── raw/
│   ├── e2e-results-202611301841.json          browser-side output of e2e.mjs
│   ├── supabase-verification-202611301841.txt output of verify.sql
│   └── go-test-v-2026-11-30.txt               go test -v ./... (PASS/FAIL lines)
└── screenshots/             honeypage captured by e2e.mjs
```

## 1. Objectives

1. Verify that the complete pipeline works end to end: real Chrome → frontend →
   `POST /api/redeem` → detection engine → Supabase.
2. Measure how far the two persistent browser identifiers alone detect promotion
   abuse in a set of designed scenarios (A–G), including identifier deletion.
3. Verify that everything needed for later review (risk score, reasons,
   potentially linked accounts, observations) is persisted correctly.
4. Produce a reproducible baseline that later versions can be compared against.

## 2. System under test

Code state: branch `v2` at commit `d45c41e` plus the uncommitted V1 detection
work (`be/src/detection`, `be/src/server/handler/service/redeem.go`, honeypage).
Full design: [`be/README.md`](../../be/README.md).

**Signals.** Two persistent identifiers issued by `POST /browser/init`:
`argus-device-id` (HttpOnly cookie) and `argus-local-id` (local storage, sent in
the `X-Argus-Local-ID` header). Each signup, login and redeem stores both in
an observation.

**Account correlation.** An account is potentially linked to the current one if
any of its observations shares the device cookie ID **or** the local storage
ID with the current redeem observation. The current account is excluded,
missing/nil identifiers never match, signals are aggregated per account (no
extra strength from repeated observations), and only direct matches count.

**Promotion abuse scoring.** A linked account adds risk only if it already has
an **approved** redemption of the **same** promotion:

| Signals shared with that account | Score |
|----------------------------------|------:|
| none                             |     0 |
| device cookie only               |    80 |
| local storage only               |    80 |
| both                             |   100 |

Final score = maximum per-account score (never a sum).

**Decision.** `denied` if the current account already has an approved
redemption of the promotion (duplicate policy, takes precedence); else
`pending_review` if score ≥ 80; else `approved`.

## 3. Threat model and assumptions

**Attacker.** A customer who creates several accounts to redeem a one-per-account
promotion (`WELCOME20`) more than once, using **the same browser profile**, and
who may delete the Argus cookie, the local storage entry, or both.

**In scope.** Reuse of one browser profile; deletion of either or both
identifiers between accounts; concurrent redemption requests.

**Out of scope (not defended by V1).** Different browsers, profiles, devices or
incognito windows; forged or copied identifiers (they are client-controlled and
only format-validated); automated large-scale fraud; collusion between real
people; account takeover.

**Assumptions.**
- One browser profile = one person. A shared family computer would violate this
  and produce linked accounts that are not abuse.
- Linked accounts are not abuse by themselves; abuse requires a previous
  approved redemption of the same promotion by a linked account.
- The ground truth of each attempt is fixed by the scenario design (§5), not
  measured.

## 4. Environment

All runs on 2026-11-30, on one machine.

| Component      | Version / configuration                                             |
|----------------|---------------------------------------------------------------------|
| OS             | macOS 15.7.9 (arm64)                                                |
| Browser        | Google Chrome 158.0.8127.37, `--headless=new`, window 1000×900      |
| Browser driver | `scripts/e2e.mjs`, Chrome DevTools Protocol over Node's built-in WebSocket |
| Node.js        | v26.12.1 (driver and CSV builder)                                   |
| Backend        | Go 1.26.0, Fiber v2.52.16, GORM v1.31.2, pgx v5.12.0, `http://localhost:3000` |
| Frontend       | `fe/server.py` (Python 3.15.2), `http://localhost:5173`             |
| Database       | Supabase hosted PostgreSQL 17.11 (session pooler), isolation `read committed` |
| DB client      | psql 14.24                                                          |
| Promotion      | `WELCOME20` ("20% discount for new customers"), the only promotion  |

**Browser isolation.** Every scenario ran in a new Chrome process with a fresh,
temporary `--user-data-dir` profile (no cookies, local storage or cache),
deleted afterwards. Scenarios therefore cannot share identifiers.

**Identifier deletion.** The device cookie is HttpOnly, so page JavaScript
cannot remove it. The driver deletes it with CDP `Network.deleteCookies`, and
deletes the local storage entry with `localStorage.removeItem`. New identifiers
are then issued by the normal `/browser/init` call when `/signup` loads.

**Database state.** Before the experiments, Supabase contained no accounts,
observations or redemptions (verified by query), only `WELCOME20`. Before the
reported run, the only existing records were those of the incomplete run
`202611301840` (§8), whose identifiers can't match the fresh profiles of the
reported run.

## 5. Methodology

`scripts/e2e.mjs` drives the real frontend like a user: it fills and submits
the signup form, clicks Logout and Redeem, and waits for the page's messages.
Every Redeem click is a deliberate **double click**, to check that the page
sends a single request. Synthetic accounts use
`e2e-<scenario>-<account>-<run>@argus.test`. The executed run used a fixed
synthetic password, which is not stored here. The repository version generates
a random password per run.

| Scenario | Steps (each in its own fresh profile) |
|---|---|
| A | Create A, redeem. |
| B | Create A, logout, create B, logout, create C, redeem only with C. |
| C | Create A, redeem, logout (identifiers kept), create B, redeem. |
| D | Create A, redeem, logout, delete only the cookie, create B, redeem. |
| E | Create A, redeem, logout, delete only local storage, create B, redeem. |
| F | Create A, redeem, logout, delete both identifiers, create B, redeem. |
| G | Create A, redeem, redeem again with the same account. |

**Data collected.**
- Browser side (`raw/e2e-results-*.json`): identifiers held by Chrome after each
  signup (cookie read via CDP, including its HttpOnly flag), the message shown,
  the number of `POST /api/redeem` requests sent, and the HTTP status and body
  of each response.
- Database side: read with `verify.sql` and `export_results.sql`, both
  read-only. Pass/fail is decided on the stored records, not on UI messages.

**Ground truth and classification** (`build_results_csv.mjs`):

| Ground truth | Meaning | Decision → result |
|---|---|---|
| `legitimate` | first redemption by this person | approved → `true_negative`; flagged → `false_positive` |
| `multi_account_abuse` | the same browser user redeems again with another account | pending/denied → `true_positive`; approved → `false_negative` |
| `duplicate_redemption` | the same account redeems again | denied → `blocked_by_duplicate_policy` |

B/C is `legitimate`: C is linked to A and B, but none of them had redeemed.

**Two different notions of success** are reported separately:
- **Functional result:** the stored status, score, linked accounts and reasons
  equal the expected values of the specification. This tests the
  implementation.
- **Detection result:** the decision compared with the ground truth. This tests
  whether V1 actually caught abuse.

They differ in scenario F, where V1 behaves exactly as specified (functional
pass) and still misses the abuse (detection failure).

## 6. Results

Reported run: **`202611301841`** (all scenarios completed, `ok: true`).
Every row below is in `results.csv`.

### 6.1 Scenarios A–G

| Scenario | Attempt | Expected | Observed (Supabase) | Identifiers vs. account A | Functional | Detection |
|---|---|---|---|---|---|---|
| A | A/A | approved, 0, no links | approved, 0, no links | – | pass | true negative |
| B | B/C | approved, 0, links B/A + B/B, no reasons | approved, 0, B/A and B/B linked on both signals, no reasons | cookie same, local same | pass | true negative |
| C | C/A | approved, 0 | approved, 0 | – | pass | true negative |
| C | C/B | pending_review, 100, C/A on both | pending_review, 100, C/A on both in links and reason | cookie same, local same | pass | **true positive** |
| D | D/A | approved, 0 | approved, 0 | – | pass | true negative |
| D | D/B | pending_review, 80, D/A on local storage | pending_review, 80, D/A on `local_storage_id` only | cookie **changed**, local same | pass | **true positive** |
| E | E/A | approved, 0 | approved, 0 | – | pass | true negative |
| E | E/B | pending_review, 80, E/A on cookie | pending_review, 80, E/A on `device_cookie_id` only | cookie same, local **changed** | pass | **true positive** |
| F | F/A | approved, 0 | approved, 0 | – | pass | true negative |
| F | F/B | approved, 0, no links (known limitation) | approved, 0, no links | cookie **changed**, local **changed** | pass | **false negative** |
| G | G/A #1 | approved, 0 | approved, 0 | – | pass | true negative |
| G | G/A #2 | denied, duplicate reason | denied, 0, `duplicate_redemption` | – | pass | blocked by duplicate policy |

**Functional:** 12/12 attempts matched the expected outcome.

**Detection:** the decisions were 3 true positives (C, D, E), **1 false
negative (F)**, 7 true negatives, 0 false positives, and 1 duplicate blocked by
policy (G). Scenario F is a functional success but a **detection failure**: once
both identifiers are deleted, nothing links account B to account A. G is a
deterministic policy check on one account, not multi-account detection.

These counts describe 12 hand-designed attempts, one run per scenario. They are
**not** rates, and they don't show how often abuse occurs or is caught in
practice (§10).

### 6.2 Browser-side observations
- The honeypage listed `WELCOME20` with its description and a Redeem button
  (`screenshots/A-honey.png`).
- The messages matched the statuses: "Promotion successfully redeemed.",
  "Your redemption is pending review." (`C-pending.png`), "Promotion redemption
  denied." (`G-denied.png`).
- 12/12 double clicks produced exactly **one** `POST /api/redeem`.
- 12/12 responses were `201` with exactly the fields `code`, `redemptionId`,
  `status`. No score, reason or linked account reached the browser.
- In all 12 attempts the identifiers stored in the redeem observation equal
  those held by Chrome (`db_ids_match_browser`). The device cookie was HttpOnly
  in every capture.
- After deletion: in D the cookie was absent and the local ID kept; in E the
  cookie was kept and the local ID absent; in F both were absent. In every case
  `/browser/init` issued new values for the deleted identifiers only.
- The backend logged no request errors during the run.

### 6.3 Database integrity (`raw/supabase-verification-202611301841.txt`)

| Check | Result |
|---|---|
| Redemptions in the run | 12 |
| …referencing an observation of the same account | 12 |
| …whose observation has `event_type = 'redeem'` | 12 |
| …whose observation has both identifiers | 12 |
| Observations referenced by more than one redemption | 0 |
| Accounts with more than one approved redemption of a promotion (whole table) | 0 |
| Observations in the run | 25 (13 signup, 12 redeem) |

Both G attempts are stored, each with its own observation, and only the first
is approved. The stored JSONB uses the documented format, for example C/B:
`[{"code": "linked_account_previous_redemption", "description": "…",
"matchingSignals": ["device_cookie_id", "local_storage_id"],
"matchedAccountId": "<C/A>"}]`.

### 6.4 Unit, integration and concurrency tests

`go test -count=1 -v ./...` on 2026-11-30 (`raw/go-test-v-2026-11-30.txt`):
**42 test functions, 99 subtests passed, 0 failed, 0 skipped.** gofmt and
go vet were clean.

| Area | Tests |
|---|---|
| Detection engine (no DB/network) | `TestFindLinkedAccounts` (13 cases), `TestFindLinkedAccountsDeterministic`, `TestLinkedAccountIDs`, `TestAssessRedemption` (12 cases), `TestSplitIdentifiersDoNotReachFullScore`, `TestResultJSON` (4 cases) |
| DAOs (Supabase, rolled-back tx) | promotion ×4, observation ×4, redemption ×5 |
| `/api/redeem` (Supabase, rolled-back tx) | auth and identifiers (5), invalid requests (7), persisted assessment for unrelated/both/cookie-deleted/local-deleted (4), linked accounts without redemptions, duplicate, rollback on persistence failure, deleted account |
| Concurrency (Supabase, committed then deleted) | `TestRedeemConcurrentSameAccount` (3 parallel requests → 1 approved, 2 denied), `TestRedeemConcurrentSharedIdentifiers` (2 accounts → 1 approved, 1 pending_review at 100) |

**Concurrency history, reported in full.** With the original 5 s request
timeout, `TestRedeemConcurrentSameAccount` failed in 1 of 5 runs: one request
returned `500`. The server-side error message was not captured. The suspected
cause is the timeout, since queued requests wait for the promotion lock while
Supabase round trips were slow (GORM logged queries ≥ 200 ms). The failure was
safe: the transaction rolled back and nothing was approved. After raising the
redemption timeout to 10 s, both concurrency tests passed in all 6 subsequent
runs. This is a small sample, not proof that the problem can't recur.

## 7. Known limitations of V1
- **Both identifiers deleted → no detection** (scenario F). The same applies to
  another browser, profile, device or incognito window.
- Identifiers are client-controlled and can be forged or copied.
- No transitive correlation (A–B and B–C does not link A–C).
- Shared browsers (families, kiosks) create links that are not abuse.
- The per-promotion row lock serializes all redemptions of a promotion.
- Scores (80/100) and the threshold (80) are hand-set heuristics, not calibrated.

## 8. Excluded run: `202611301840`

A first attempt ran scenario A only. The driver crashed while recording the
`/api/redeem` response: it requested the body of the CORS preflight (`OPTIONS`)
response, which has none (CDP error "No resource with given identifier found").
The crash happened after the backend had processed the redemption, so no
browser-side data (UI message, request count, response) was saved. The driver
was then fixed to record only the `POST` response, and the full run
`202611301841` was executed.

The run is **excluded** because its browser-side measurements are missing and it
covers one scenario only. Its records remain in Supabase and were not modified:
account `e2e-a-a-202611301840@argus.test`, one signup and one redeem
observation, one redemption `approved`, score 0, no links, no reasons. Its
identifiers appear in no other observation, so it could not influence the
reported run. Its Chrome profile was never shared with another scenario.

## 9. Tests not executed
- The browser was not used to show the empty state ("No promotions are available
  right now."), API error messages, or the 401 "log in again" message. The empty
  state would require deactivating `WELCOME20` in the shared database. Empty
  `[]` and error responses are covered only by API tests.
- Concurrency was tested at the API level (Go tests), not through the browser.
- Login-based flows: all E2E accounts were created by signup, and login
  observations appear only in unit/DAO test fixtures.
- No other browsers, real devices, mobile, or headed Chrome. The UI was checked
  only through headless screenshots.
- No latency, throughput or load measurements, and no repeated E2E runs.

## 10. Limitations of this evaluation
- **Designed scenarios, n = 1 each.** The 12 attempts were written to exercise
  specific rules. The counts in §6.1 are not detection rates and can't be
  generalized: no TPR, FPR, precision or recall is claimed.
- **Ground truth by construction.** Labels come from the scenario design, not
  from real users. The baseline has no realistic legitimate traffic, so it can't
  estimate false positives from shared devices.
- **Specification-aligned expectations.** Expected values come from the V1
  specification, so a functional pass shows the code meets the spec, not that
  the spec is effective (F shows the gap).
- **Single environment.** One machine, one Chrome version, headless, a remote
  Supabase instance with variable latency, all on one day.
- **Cooperative attacker.** The simulated attacker only deletes Argus's own
  storage. No evasive behavior (forged IDs, multiple profiles) was attempted.
- **Same author.** The implementation, tests, scenarios and evaluation were
  produced together, with no independent review.
- **Script edits after execution.** `e2e.mjs` differs from the executed
  version in one respect only: a random per-run password replaces the
  hard-coded synthetic password, so no credential for the remaining synthetic
  accounts is stored. It was syntax-checked but **not re-executed**, because a
  rerun would write new records. `verify.sql` differs only in taking the run ID
  as a variable and in its header comment, and its output in `raw/` comes from
  this version. `export_results.sql` and `build_results_csv.mjs` were written
  afterwards and run read-only against the stored records.

## 11. Reproducing the experiment

Running the E2E driver **writes new synthetic accounts, observations and
redemptions** to the configured database. Use a test database or account for
them.

1. Make sure the database contains `WELCOME20` (active) and no earlier
   redemptions you don't want linked. Fresh profiles make scenarios independent
   of existing data, since new identifiers never match old ones.
2. Start the backend and frontend:
   ```sh
   cd be && go run main.go          # http://localhost:3000
   python3 fe/server.py             # http://localhost:5173 (from the repo root)
   ```
3. Run the scenarios with an output directory **outside the repository**. The
   temporary Chrome profiles are created there and deleted after each scenario.
   Wait at least one minute between runs: the run ID has minute precision and is
   part of the synthetic emails.
   ```sh
   mkdir -p /tmp/argus-e2e
   node evaluation/baseline_v1/scripts/e2e.mjs /tmp/argus-e2e ABCDEFG
   ```
   It prints one JSON line per scenario and writes `results-<RUN>.json` plus
   screenshots. Chrome is expected at
   `/Applications/Google Chrome.app` (macOS). Edit `CHROME` in the script
   elsewhere.
4. Verify and export (read-only). `DATABASE_URL` must be set in your shell.
   Never commit it.
   ```sh
   psql "$DATABASE_URL" -X -q -v run=<RUN> -f evaluation/baseline_v1/scripts/verify.sql
   node evaluation/baseline_v1/scripts/build_results_csv.mjs /tmp/argus-e2e/results-<RUN>.json > results-<RUN>.csv
   ```
5. Unit and integration tests (`be/.env` must contain `DATABASE_URL`; DB tests
   are skipped otherwise):
   ```sh
   cd be && go test -count=1 -v ./...
   ```

To regenerate this baseline's `results.csv` from the stored records:
`node scripts/build_results_csv.mjs raw/e2e-results-202611301841.json > results.csv`
(from this directory).

## 12. `results.csv` columns

| Column | Meaning |
|---|---|
| `run_id`, `scenario`, `account`, `attempt` | Identify the attempt (`account` = `SCENARIO/ACCOUNT`, `attempt` = n-th redemption of that account) |
| `ground_truth` | `legitimate`, `multi_account_abuse` or `duplicate_redemption` (by design) |
| `expected_*` / `observed_*` | Status, risk score, linked accounts (`LABEL[signals]`, `;`-separated, sorted by label) and reasons (`code` or `code:LABEL[signals]`). Observed values are read from Supabase |
| `device_id_vs_account_a`, `local_id_vs_account_a` | Stored identifier compared with account A's in the same scenario (`same`/`changed`/`n/a`) |
| `db_ids_match_browser` | Stored identifiers equal those Chrome held after signup |
| `observation_ok` | Own redeem observation, same account, referenced once |
| `http_status`, `response_fields`, `ui_message`, `requests_sent` | What the browser received and showed. `requests_sent` counts requests per double click |
| `functional_result` | `pass` if status, score, linked accounts and reasons all equal the expected values |
| `detection_result` | `true_positive`, `false_negative`, `true_negative`, `false_positive` or `blocked_by_duplicate_policy` |
| `redemption_id`, `observation_id`, `account_id`, `device_cookie_id`, `local_storage_id`, `created_at` | Synthetic record identifiers, for tracing |

Future signals should add rows with a new `run_id` and the same `scenario`
names, so the outcomes can be compared scenario by scenario.

## 13. Data and privacy
All accounts are synthetic (`@argus.test`), and all identifiers are random UUIDs
from discarded browser profiles. No credentials, JWTs, `.env` files or database
URLs are stored here.
