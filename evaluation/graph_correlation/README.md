# Argus — Graph-based account correlation

Reported run **`202611302252`** (2026-11-30, 22:52–22:53 UTC): scenarios A–E
of the graph correlation specification, plus a rerun of the V1 baseline
scenarios A–G (run **`202611302253`**) as a regression check. The V1 baseline
report in [`../baseline_v1/`](../baseline_v1/README.md) is unchanged.

A preliminary run (`202611302251`) used the same backend but an earlier
honeypage layout that repeated full emails in each path step. Its stored
outcomes were identical (10/10 functional passes). Its browser output and
CSV are kept in [`raw/preliminary_run_202611302251/`](raw/preliminary_run_202611302251/);
its screenshots were not kept.

## Summary

Everything below is **measured** (read back from Supabase, the API response
and the rendered honeypage) unless it is in an "Expected" column.

| Scenario | Account graph (browsers) | Redeeming account | Expected → observed status | Expected → observed score | Linked accounts (observed) | Reasons (observed) | Functional |
|---|---|---|---|---|---|---|---|
| **A** cross-browser | C–A (b2), A–B (b1); B redeemed | C | approved → **approved** | 50 → **50** | A direct d1 [cookie+local]; B indirect d2, C→A→B | indirectly linked account already redeemed (B) | ✅ pass |
| **B** no abuse | same as A; nobody redeemed | C | approved → **approved** | 0 → **0** | A direct d1 [cookie+local]; B indirect d2, C→A→B | none | ✅ pass |
| **C** direct + indirect | same as A; B redeemed (b1), A redeemed (b2) | C | pending_review → **pending_review** | 100 → **100** | A direct d1 [cookie+local]; B indirect d2, C→A→B | linked account (A, cookie+local); indirectly linked (B) | ✅ pass |
| **D** max depth | C–A (b3), A–B (b2), B–E (b1); E redeemed | C | approved → **approved** | 0 → **0** | A direct d1; B indirect d2, C→A→B; **E (depth 3) not explored** | none | ✅ pass |
| **E** unrelated | A (b1), B (b2), nothing shared | B | approved → **approved** | 0 → **0** | none | none | ✅ pass |

- **Functional: 10/10 attempts pass** (5 final attempts above, plus the 5
  intermediate ones: A/B, C/B, C/A, D/E, E/A, all approved with the expected links).
  For every attempt, the stored status, score, linked accounts, path evidence and
  reasons equal the expected values, and the API response and the honeypage agree
  with the database (`api_matches_db`, `ui_matches_db` = true, 10/10).
- **Baseline regression: 12/12** V1 attempts pass with exactly the V1 statuses,
  scores, linked accounts and reasons; no indirect link is stored for them.
- n = 1 per scenario, hand-designed. These are functional checks, not detection
  rates. Graph connectivity is never treated as proof of a single person.

## Setup

| Item | Value |
|---|---|
| Code | branch `v2`, commit `ee21065` plus the uncommitted graph correlation changes |
| Detection | Direct scoring unchanged (80 one signal / 100 both); indirect = 50; review threshold 80; final = max per linked account |
| Graph limits | depth 2, 100 linked accounts, 100 extra identifier lookups, 2 graph queries |
| Backend | Go/Fiber build of the current source at `http://localhost:3000`, `APP_ENV=development`, logs captured |
| Frontend | `fe/server.py` at `http://localhost:5173` |
| Database | Supabase PostgreSQL, one active promotion `WELCOME20` |
| Browser | Chrome 158.0.8127.37, headless; **every browser of a scenario is a separate new profile**, deleted afterwards |
| Screenshots | `screenshots/<SCENARIO>-<ACCOUNT>-<ATTEMPT>.png`: the whole *Redemption result* section (variable height), 1280 CSS px wide at deviceScaleFactor 2 |
| Accounts | Synthetic only: `graph-<scenario>-<account>-<run>@argus.test`, random password generated per run and never stored |

**Procedure.** `scripts/e2e_graph.mjs` drives the real frontend: it fills the
signup and login forms, clicks Logout (which keeps the browser identifiers),
and double-clicks Redeem (exactly 1 request was sent each time). It records the
identifiers each browser holds after every signup/login, the API response with
its latency (CDP network timestamps), and the rendered honeypage, then takes
the screenshot. `scripts/build_results_csv.mjs` joins this with the read-only
Supabase export (`scripts/export_results.sql`) into `results.csv`.

## Scenarios

Identifiers are shortened to 8 characters (full values in `results.csv` and
`raw/e2e-results-202611302252.json`). In the paths, letters are the scenario's
accounts.

### A — Cross-browser graph correlation

- **Browser 1:** sign up A → logout → sign up B → redeem (B) → logout.
  **Browser 2:** log in A → logout → sign up C → redeem (C).
- **Identifiers (measured):** browser 1 `f05ce940` / `73f8ae52` (A, B);
  browser 2 `81f0026e` / `39423b98` (A, C). The two browsers share no identifier.
- **B's attempt:** approved, 0. A linked directly on both signals, A has no redemption.
- **C's attempt, expected:** A direct, B indirect through A, score 50, approved.
- **Observed:** approved, **50**. A `direct · depth 1 [device_cookie_id + local_storage_id]`, *Not redeemed*.
  B `indirect · depth 2`, path C → A → B, evidence C→A [cookie + local], A→B [cookie + local], `matchingSignals: []`, *Already redeemed*.
  Reason `indirectly_linked_account_previous_redemption` → B, depth 2, path C → A → B (no signals claimed).
  Banner: "Promotion redeemed … an indirect link is weak evidence and stays below the review threshold."
- **Supabase:** status/score as observed; `potential_linked_accounts` holds both entries with type, depth, path and (for B) `pathEvidence`; `reasons` holds the indirect reason with depth and path.

![A-C-1](screenshots/A-C-1.png)

### B — Graph correlation without promotion abuse

- Same steps as A, but B never redeems.
- **Identifiers:** browser 1 `88b09ba9` / `32d4cc24`; browser 2 `8e760b83` / `3dcea721`.
- **Expected:** A direct and B indirect, score 0, approved, no reasons.
- **Observed:** approved, **0**; A direct d1 [cookie + local], B indirect d2 (C → A → B), both *Not redeemed*; `reasons = []`.

![B-C-1](screenshots/B-C-1.png)

### C — Direct and indirect correlation

- **Browser 1:** sign up A → logout → sign up B → redeem (B) → logout.
  **Browser 2:** log in A → redeem (A) → logout → sign up C → redeem (C).
- **Identifiers:** browser 1 `1df6d78f` / `73f75b03`; browser 2 `b8b587cf` / `77d2d3e4`.
- **Order matters.** A must redeem from browser 2: in browser 1, A would be directly
  linked to B (already redeemed) and go to review. From browser 2, A's attempt
  starts from browser 2's identifiers, where no other account exists yet, so it
  was approved with score 0 and **no links** (expected; see Limitations).
- **C's attempt, expected:** both correlation types recorded, score = max(100, 50) = 100, pending_review.
- **Observed:** pending_review, **100**. Reasons, in order:
  `linked_account_previous_redemption` → A [cookie + local], then
  `indirectly_linked_account_previous_redemption` → B, depth 2, C → A → B.
  Direct scoring unchanged (both signals = 100); not summed.

![C-C-1](screenshots/C-C-1.png)

### D — Maximum graph depth

- **Browser 1:** sign up E → redeem (E) → logout → sign up B → logout.
  **Browser 2:** log in B → logout → sign up A → logout.
  **Browser 3:** log in A → logout → sign up C → redeem (C).
- Chain C –(b3)– A –(b2)– B –(b1)– E. **Identifiers:** b1 `53842af1` / `86cd5487`,
  b2 `ef5ab91d` / `86fa0c0e`, b3 `e7063c7e` / `f2753da5`.
- **Expected:** A (depth 1) and B (depth 2) found; E (depth 3, with an approved
  redemption) not explored; score 0, approved.
- **Observed:** approved, **0**; A direct d1, B indirect d2 (C → A → B); E absent,
  so its redemption adds no risk. The exploration used 2 graph queries and 2
  identifier lookups, no truncation, and no duplicate or self link (`verify.sql`).

![D-C-1](screenshots/D-C-1.png)

### E — Unrelated browsers

- **Browser 1:** sign up A → redeem. **Browser 2:** sign up B → redeem.
- **Identifiers:** b1 `4b4f2450` / `c855817a`; b2 `30f24ba6` / `0b3486af`.
- **Expected and observed:** both approved, **0**, *No correlated accounts found*, no reasons, 0 graph queries.

![E-B-1](screenshots/E-B-1.png)

Other screenshots: `A-B-1`, `C-B-1`, `C-A-1`, `D-E-1`, `E-A-1`.

## Supabase verification

`raw/supabase-verification-202611302252.txt` (output of `scripts/verify.sql`, read-only):

| Check | Result |
|---|---|
| Redemptions in the run, referencing their own `redeem` observation with both IDs | 10/10 |
| Stored identifiers equal those held by the redeeming browser | 10/10 (`db_ids_match_browser`) |
| Browsers of each scenario have different cookie and local IDs | 5/5 scenarios |
| Direct entries: path length = depth + 1, signals present, no `pathEvidence` | 6/6 |
| Indirect entries: empty `matchingSignals`, `pathEvidence` present, path length = depth + 1 | 4/4 |
| Duplicate or self links | 0 |
| Accounts with more than one approved redemption of a promotion (whole table) | 0 |
| Reason codes stored | `indirectly_linked_account_previous_redemption`, `linked_account_previous_redemption` |
| Table counts before → after all runs (`raw/db-counts-*.txt`) | accounts 44→87, observations 86→171, redemptions 42→74 (preliminary + reported graph runs + baseline regression). Only additions |

## Performance (measured)

Exploration time is measured by the backend around `ExploreLinkedAccounts`
(it does **not** include the pre-existing depth-1 query) and logged for every
redemption (`raw/backend-graph-exploration.log`, 32 redemptions across the three runs):

| Graph queries | Redemptions | Exploration time, mean (min–max) |
|---:|---:|---|
| 0 (no direct link) | 16 | 0.0 ms |
| 1 (direct links, no new identifier) | 6 | 83.5 ms (60.4–132.5) |
| 2 (depth-2 lookup) | 10 | 141.5 ms (121.1–194.5) |

End-to-end `POST /api/redeem` latency in the reported graph run (browser-side,
CDP timestamps): 428 ms mean with 0 graph queries (n = 4), 625 ms with 1
(n = 2), 675 ms with 2 (n = 4). The difference is not only the exploration:
attempts with linked accounts also run the linked-redemption query and the
development-only email lookup. No exploration was truncated. Each graph query
is one round trip to the remote Supabase instance (≈ 60 ms here), executed while
the promotion row is locked.

## Baseline regression (V1 scenarios A–G)

`regression/` holds a rerun of the **unchanged** V1 driver
(`../baseline_v1/scripts/e2e.mjs`) and CSV builder against the graph-enabled
backend and honeypage (run `202611302253`):

| | V1 report (`202611301918`) | Regression (`202611302253`) |
|---|---|---|
| Functional passes | 12/12 | **12/12** |
| Statuses / scores | C/B 100, D/B 80, E/B 80 pending; G/A#2 denied; others approved 0 | **identical** |
| Linked accounts and reasons | as specified | **identical** (all direct) |
| Detection classification | 3 TP, 1 FN (F), 7 TN, 1 duplicate blocked | **identical** |
| API = DB, UI = DB, badges consistent, 1 request per click | 12/12 | **12/12** |
| Indirect entries stored | – | **0** (of 5 linked entries) |

The persisted JSON of direct entries now also contains `correlationType`,
`depth` and `path`; the V1 export reads only `accountId` and
`matchingSignals`, so its output is unchanged. Regression screenshots use the
V1 fixed clip (2560×1520) and show the new *Correlation* column.

## Limitations

- **n = 1 per scenario**, designed attempts; no rates are claimed.
- The expected values come from the specification. A pass shows the code meets
  it, not that indirect evidence is a good abuse signal: shared or public
  computers create the same graphs for unrelated people.
- Exploration starts from the current redemption's identifiers only. In C, A
  redeemed from browser 2 with no link at all, although A and B (already
  redeemed) shared browser 1. Starting from all historical identifiers of the
  requesting account would catch this; it is out of scope for this version.
- Depth ≤ 2 by design: D shows a redeemed account at depth 3 is ignored.
- The truncation paths (account, identifier, query limits) are covered by unit
  tests only; no E2E scenario reaches 100 accounts or identifiers.
- Single environment: one machine, headless Chrome, remote Supabase, one evening.
- Other records in the database (earlier runs) cannot affect these scenarios:
  every browser is a new profile with fresh identifiers.

## Remaining synthetic data

Nothing was deleted. The runs added, all synthetic (`@argus.test`):

| Run | Email pattern | Accounts | Redemptions |
|---|---|---:|---:|
| `202611302251` (preliminary graph) | `graph-%-202611302251@argus.test` | 15 | 10 |
| `202611302252` (reported graph) | `graph-%-202611302252@argus.test` | 15 | 10 |
| `202611302253` (baseline regression) | `e2e-%-202611302253@argus.test` | 13 | 12 |

The DAO and route tests run in rolled-back transactions (the concurrency tests
delete their own records).

## Reproducing

Running the drivers **writes synthetic records** to the database the backend uses.

```sh
cd be && go run .                                   # http://localhost:3000, APP_ENV=development
python3 fe/server.py                                # http://localhost:5173 (from the repo root)
mkdir -p /tmp/argus-graph
node evaluation/graph_correlation/scripts/e2e_graph.mjs /tmp/argus-graph ABCDE   # prints the run ID
# Read-only (DATABASE_URL in your shell, never committed):
psql "$DATABASE_URL" -X -q -v run=<RUN> -f evaluation/graph_correlation/scripts/verify.sql
node evaluation/graph_correlation/scripts/build_results_csv.mjs /tmp/argus-graph/results-<RUN>.json > results-<RUN>.csv
psql "$DATABASE_URL" -X -q -f evaluation/baseline_v1/scripts/db_counts.sql
# Regression: the unchanged V1 driver
node evaluation/baseline_v1/scripts/e2e.mjs /tmp/argus-regression ABCDEFG
cd be && go test -count=1 ./...
```

## Files

```text
graph_correlation/
├── README.md                     this report
├── results.csv                   one row per attempt of run 202611302252 (expected vs observed, API, UI, DB, cost)
├── screenshots/                  10 PNGs, <SCENARIO>-<ACCOUNT>-<ATTEMPT>.png
├── scripts/
│   ├── e2e_graph.mjs             Chrome driver for scenarios A–E (multi-profile)
│   ├── build_results_csv.mjs     builds results.csv from the browser output and Supabase
│   ├── export_results.sql        read-only export used by build_results_csv.mjs
│   └── verify.sql                read-only integrity checks
├── raw/
│   ├── e2e-results-202611302252.json         browser-side output (IDs, API bodies, latency, rendered UI)
│   ├── supabase-verification-202611302252.txt
│   ├── backend-graph-exploration.log         exploration cost of every redemption (3 runs)
│   ├── db-counts-pre-run.txt, db-counts-post-run.txt
│   ├── go-test-detection.txt, go-test-all.txt, gofmt-vet.txt
│   └── preliminary_run_202611302251/         earlier run: browser output and results.csv
└── regression/                   V1 scenarios A–G rerun (results.csv, screenshots/, raw/)
```

**`results.csv` format.** Linked accounts are `LETTER:direct:1[signals]` or
`LETTER:indirect:2(PATH)`, `;`-separated, by depth then letter. Path evidence
is `LETTER{FROM>TO[signals],…}`. Reasons are `code`, `code:LETTER[signals]`
(direct) or `code:LETTER:DEPTH(PATH)` (indirect). `graph_*` columns are the
exploration cost returned in development mode.

**Data and privacy.** All accounts are synthetic, all identifiers are random
UUIDs from discarded browser profiles. The repository stores no credentials,
JWTs, `.env` values or database URLs.
