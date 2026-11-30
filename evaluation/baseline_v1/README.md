# Argus Baseline V1 — persistent browser identifiers

Reported run **`202611301918`** (2026-11-30, 19:18–19:19 UTC). Repeats the V1
baseline (scenarios A–G) against the updated honeypage, which now shows the
risk score, correlated accounts, matching signals and detection reasons.
The previous run (`202611301841`, before the honeypage update) is kept unchanged
in [`archive/run_202611301841/`](archive/run_202611301841/README.md). Both runs
produced the same statuses, scores, linked accounts and reasons.

## Summary

Two separate notions of success:

- **Functional:** the stored status, score, linked accounts and reasons equal the V1 specification. This tests the implementation.
- **Detection:** the decision compared with the scenario's ground truth. This tests whether V1 catches abuse.

| Scenario | Browser identifiers before the last signup | Expected → observed status | Expected → observed score | Linked accounts [matching signals] | Reason | Functional | Detection |
|---|---|---|---|---|---|---|---|
| **A** single account | – | approved → **approved** | 0 → **0** | none | none | ✅ pass | true negative |
| **B** 3 accounts, only C redeems | both preserved | approved → **approved** | 0 → **0** | B/A, B/B [cookie + local] | none (no one else redeemed) | ✅ pass | true negative |
| **C** 2nd account, IDs kept | both preserved | pending_review → **pending_review** | 100 → **100** | C/A [cookie + local] | linked account already redeemed | ✅ pass | ✅ **true positive** |
| **D** cookie deleted | cookie deleted, local preserved | pending_review → **pending_review** | 80 → **80** | D/A [local] | linked account already redeemed | ✅ pass | ✅ **true positive** |
| **E** local storage deleted | cookie preserved, local deleted | pending_review → **pending_review** | 80 → **80** | E/A [cookie] | linked account already redeemed | ✅ pass | ✅ **true positive** |
| **F** both deleted | both deleted | approved → **approved** | 0 → **0** | none | none | ✅ pass | ❌ **false negative (expected)** |
| **G** same account twice | – (same account) | denied → **denied** | 0 → **0** | none | duplicate redemption | ✅ pass | blocked by duplicate policy |

Status and score are those of the scenario's last attempt. In C–G the first
attempt (account A) was approved with score 0 and no links, as expected.

- **Functional: 12/12 attempts pass**. In all 12, the stored values, the API response and the rendered honeypage agree.
- **Detection:** 3 true positives (C, D, E), **1 false negative (F)**, 7 true negatives, 0 false positives, 1 duplicate blocked by policy (G).
- **Scenario F is an expected detection failure.** V1 behaves as specified but, once both identifiers are deleted, nothing links account B to account A.
- These are 12 hand-designed attempts, one run each. They are **not** detection rates.

## Setup

| Item | Value |
|---|---|
| Code | branch `v2`, commit `d45c41e` plus the uncommitted V1 detection work and honeypage (hashes in `raw/signals-check-*.txt`) |
| Detection engine | Not modified. Scores: one signal = 80, both = 100, review threshold = 80, final = max per linked account |
| Signals enabled | Only `device_cookie_id` (HttpOnly cookie) and `local_storage_id` (see [Signal verification](#signal-verification)) |
| Backend | Go/Fiber at `http://localhost:3000`, `APP_ENV=development` (detection details returned to the honeypage) |
| Frontend | `fe/server.py` at `http://localhost:5173` |
| Database | Supabase PostgreSQL 17.11, `read committed`, one active promotion `WELCOME20` |
| Browser | Chrome 158.0.8127.37, headless, **a new temporary profile per scenario**, deleted afterwards |
| Viewport | 1280×900 CSS px, deviceScaleFactor 2 |
| Screenshots | `screenshots/<SCENARIO>-<ACCOUNT>-<ATTEMPT>.png`. Each is the *Redemption result* section, a fixed 1280×760 CSS px clip, so **every PNG is 2560×1520**. None was clipped |
| Accounts | Synthetic only: `e2e-<scenario>-<account>-202611301918@argus.test`, with a random password generated per run and never stored |

**Procedure.** `scripts/e2e.mjs` drives the real frontend like a user. It fills
and submits the signup form, clicks Logout, and **double-clicks** Redeem to check
that only one request is sent. Then it reads the result rendered by the
honeypage and takes the screenshot. The device cookie is HttpOnly, so it is
deleted through CDP `Network.deleteCookies`. The local ID is deleted with
`localStorage.removeItem`. On the next `/signup` load, `/browser/init` issues
new values only for the deleted identifiers.

**Ground truth** (fixed by design): `legitimate` is a person's first redemption.
`multi_account_abuse` is the same browser user redeeming again with a new account
(C/B, D/B, E/B, F/B). `duplicate_redemption` is the same account redeeming again
(G/A #2).

## Scenarios

Identifier values are shortened to 8 characters. Full values are in
`results.csv`. "Supabase" lists what was read back from the database with
`scripts/verify.sql`.

### A — Single legitimate account

- **Steps:** sign up A → redeem.
- **Identifiers:** fresh profile. A: cookie `222fd0fe`, local `0ad590a9`.
- **Expected:** approved, score 0, no links, no reasons. **Observed:** approved, 0, no links, no reasons.
- **Supabase:** 1 signup and 1 redeem observation. The redemption references its own redeem observation, and the stored IDs equal those held by Chrome.
- **Result:** functional pass · true negative.

![A-A-1](screenshots/A-A-1.png)

### B — Correlated accounts without previous redemption

- **Steps:** sign up A → logout → sign up B → logout → sign up C → redeem with C only.
- **Identifiers:** both preserved. A, B and C all share cookie `021d62d0` and local `74958d6a`.
- **Expected:** approved, score 0. B/A and B/B linked on both signals, no reasons.
- **Observed:** approved, 0. Linked B/A and B/B `[device_cookie_id + local_storage_id]`, both marked *Not redeemed*. No reasons.
- **Supabase:** 3 signup and 1 redeem observation. `potential_linked_accounts` has 2 entries and `reasons = []`.
- **Result:** functional pass · true negative. Being linked is not abuse by itself.

![B-C-1](screenshots/B-C-1.png)

### C — Second account, identifiers preserved

- **Steps:** sign up A → redeem → logout → sign up B → redeem.
- **Identifiers:** both preserved. A and B: cookie `25070ced`, local `e785e05d`.
- **Expected:** B pending_review, score 100, linked to C/A on both signals.
- **Observed:** pending_review, **100**. C/A `[device_cookie_id + local_storage_id]`, *Already redeemed*. Reason `linked_account_previous_redemption` → C/A on both signals.
- **Supabase:** status and score as observed. The `reasons` JSONB names C/A's account ID with both signals. A's redemption: approved, 0 (`C-A-1.png`).
- **Result:** functional pass · **true positive**.

![C-B-1](screenshots/C-B-1.png)

### D — Device cookie deleted

- **Steps:** sign up A → redeem → logout → **delete cookie** → sign up B → redeem.
- **Identifiers:** cookie changed (`2473d5e0` → `4c2a35c5`), local preserved (`4ccf21d3`).
- **Expected:** B pending_review, score 80, linked to D/A on local storage only.
- **Observed:** pending_review, **80**. D/A `[local_storage_id]`, *Already redeemed*. Reason `linked_account_previous_redemption` → D/A on `local_storage_id`.
- **Supabase:** as observed. B's observations store the new cookie and the old local ID. A's redemption: approved, 0 (`D-A-1.png`).
- **Result:** functional pass · **true positive**.

![D-B-1](screenshots/D-B-1.png)

### E — Local storage deleted

- **Steps:** sign up A → redeem → logout → **delete local storage** → sign up B → redeem.
- **Identifiers:** cookie preserved (`2797d2a0`), local changed (`80c56197` → `30a5fb90`).
- **Expected:** B pending_review, score 80, linked to E/A on device cookie only.
- **Observed:** pending_review, **80**. E/A `[device_cookie_id]`, *Already redeemed*. Reason `linked_account_previous_redemption` → E/A on `device_cookie_id`.
- **Supabase:** as observed. A's redemption: approved, 0 (`E-A-1.png`).
- **Result:** functional pass · **true positive**.

![E-B-1](screenshots/E-B-1.png)

### F — Both identifiers deleted (expected detection failure)

- **Steps:** sign up A → redeem → logout → **delete cookie and local storage** → sign up B → redeem.
- **Identifiers:** both changed. Cookie `515a3d7c` → `c993296b`, local `b97d3b26` → `a7568246`.
- **Expected (V1 specification):** approved, score 0, no links. **Observed:** approved, 0, *No correlated accounts found*, no reasons.
- **Supabase:** B's observations share no identifier with A's. A's redemption: approved, 0 (`F-A-1.png`).
- **Result:** functional pass · **detection failure (false negative)**. This is the known limitation of persistent identifiers that a later signal must address.

![F-B-1](screenshots/F-B-1.png)

### G — Duplicate redemption by the same account

- **Steps:** sign up A → redeem → redeem again with the same account.
- **Identifiers:** unchanged. Cookie `1a6dff94`, local `13909f25`.
- **Expected:** first approved with score 0. Second denied with reason `duplicate_redemption`.
- **Observed:** first approved, 0 (`G-A-1.png`). Second **denied**, 0, no links, reason `duplicate_redemption`. The page states that the one-per-account rule does not depend on the score.
- **Supabase:** 2 redemptions, each with its own redeem observation. Only the first is approved.
- **Result:** functional pass · blocked by the duplicate policy. This is a policy check, not multi-account detection.

![G-A-2](screenshots/G-A-2.png)

## Verification

**Supabase** (`raw/supabase-verification-202611301918.txt`, read-only):

| Check | Result |
|---|---|
| Redemptions / observations in the run | 12 / 25 (13 signup, 12 redeem) |
| Redemptions referencing their own `redeem` observation of the same account, with both IDs | 12/12 |
| Observations shared by more than one redemption | 0 |
| Accounts with more than one approved redemption of a promotion (whole table) | 0 |
| Stored IDs equal those held by Chrome after signup | 12/12 |
| API response `detection` = stored record (score, links, reasons) | 12/12 |
| Honeypage rendering = stored record (score, links, signals, reasons) | 12/12 |
| *Already redeemed* badge shown exactly on accounts named by a reason | 12/12 |
| Double-click → `POST /api/redeem` requests sent | 1 per attempt (12/12), all `201` |
| Table counts before → after the run (`raw/db-counts-*.txt`) | accounts 31→44, observations 61→86, redemptions 30→42. Only additions, nothing deleted |

### Signal verification

`scripts/check_signals.sh` ran before and after the run with identical output
(`raw/signals-check-pre-run.txt`, `raw/signals-check-post-run.txt`):

- The engine defines exactly two signals, `device_cookie_id` and `local_storage_id`. `FindLinkedAccounts` compares only those two fields.
- The frontend imports only `signals/storage.js`. `collector.js` and `fingerprint.js` contain only a one-line comment and are imported nowhere.
- No FingerprintJS, canvas/WebGL, user-agent or IP-based signal appears in the source.
- In Supabase, the `observations` table has only these two identifier columns. The only `matchingSignals` values stored in this run are the same two, and the only reason codes are `linked_account_previous_redemption` and `duplicate_redemption`.
- The engine's unit tests pass without changes: 6 test functions and 29 subtests, 0 failures (`raw/go-test-detection.txt`).

## Limitations

- **n = 1 per scenario, designed attempts.** The counts above can't be generalized. No TPR, FPR, precision or recall is claimed.
- The ground truth is set by design, and the expected values come from the V1 specification. A functional pass shows the code meets the spec, not that the spec is effective (see F).
- The simulated attacker only deletes Argus's own storage. Other browsers, profiles, devices, incognito windows and forged IDs are out of scope and would all behave like F.
- Shared devices (families, kiosks) would create links that are not abuse. No realistic legitimate traffic was included.
- Single environment: one machine, headless Chrome, a remote Supabase instance, one day.
- The backend was already running when the run started (a build of the current source, started after the last source edit). Its logs were not captured.
- The database also contains records of other earlier test runs. They can't affect this run, because every scenario starts from a fresh profile whose identifiers match no earlier observation. None were modified or deleted.

## Reproducing

Running the driver **writes synthetic records** to the database the backend uses.

```sh
cd be && go run .                                   # http://localhost:3000, APP_ENV=development
python3 fe/server.py                                # http://localhost:5173 (from the repo root)
mkdir -p /tmp/argus-e2e
node evaluation/baseline_v1/scripts/e2e.mjs /tmp/argus-e2e ABCDEFG   # prints the run ID
# Read-only verification (DATABASE_URL in your shell, never committed):
psql "$DATABASE_URL" -X -q -v run=<RUN> -f evaluation/baseline_v1/scripts/verify.sql
psql "$DATABASE_URL" -X -q -f evaluation/baseline_v1/scripts/db_counts.sql
node evaluation/baseline_v1/scripts/build_results_csv.mjs /tmp/argus-e2e/results-<RUN>.json > results-<RUN>.csv
sh evaluation/baseline_v1/scripts/check_signals.sh
cd be && go test -count=1 -v ./src/detection/
```

Wait at least one minute between runs, because the run ID has minute
precision. Chrome is expected at `/Applications/Google Chrome.app`.

## Files

```text
baseline_v1/
├── README.md                    this report
├── results.csv                  one row per attempt (expected vs observed, API, UI, DB, classification)
├── screenshots/                 12 PNGs, 2560×1520, <SCENARIO>-<ACCOUNT>-<ATTEMPT>.png
├── scripts/
│   ├── e2e.mjs                  Chrome driver for scenarios A–G (executed version)
│   ├── build_results_csv.mjs    builds results.csv from the browser output and Supabase
│   ├── export_results.sql       read-only export used by build_results_csv.mjs
│   ├── verify.sql               read-only integrity and signal checks
│   ├── db_counts.sql            read-only table counts (before/after)
│   └── check_signals.sh         static check of the active signals and engine hashes
├── raw/
│   ├── e2e-results-202611301918.json          browser-side output (IDs, API bodies, rendered UI)
│   ├── supabase-verification-202611301918.txt output of verify.sql
│   ├── db-counts-pre-run.txt, db-counts-post-run.txt
│   ├── signals-check-pre-run.txt, signals-check-post-run.txt
│   └── go-test-detection.txt                  detection engine unit tests
└── archive/run_202611301841/    previous run (old honeypage), unchanged
```

**`results.csv` columns.** These are the archived run's columns plus:
`identifiers_deleted`, `ui_banner`, `ui_risk_score`, `ui_linked`,
`ui_reasons`, `ui_badges_consistent`, `api_matches_db`, `ui_matches_db` and
`screenshot`. Linked accounts use the format `LABEL[signal+signal]`,
`;`-separated. Reasons are `code` or `code:LABEL[signals]`.
`functional_result` is `pass` when status, score, links and reasons all equal
the expected values. `detection_result` is one of `true_positive`,
`false_negative`, `true_negative`, `false_positive` or
`blocked_by_duplicate_policy`.

**Data and privacy.** All accounts are synthetic (`@argus.test`), and all
identifiers are random UUIDs from discarded browser profiles. The repository
stores no credentials, JWTs, `.env` values or database URLs.
