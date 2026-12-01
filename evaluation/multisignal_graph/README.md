# Argus — Previous pending reviews and multi-signal graph correlation

Reported run **`202612011623`** (2026-12-01, 16:23 UTC): scenarios A–H with the
real frontend, backend, headless Chrome and Supabase. The regression check
reran the V1 baseline (**`202612011624`**), the graph scenarios
(**`202612011622`**) and the email scenarios (**`202612011625`**) against the
same backend. The earlier reports in `../baseline_v1/`, `../graph_correlation/`
and `../email_correlation/` are unchanged.

Everything below was **measured**: read back from Supabase, the API response
and the rendered honeypage. The only exception is the "Expected" columns,
which are hand-designed functional checks with n = 1 per scenario. They are
**not** detection rates and say nothing about production accuracy.

## The problem

Found manually on the honeypage:

1. A redeems WELCOME20 → approved.
2. B (same cookie and local storage as A) redeems → `pending_review`, 100.
3. C (isolated browser, canonically equal email to B) redeems → **approved, 0**.

C was correctly linked to B (canonical email, 95). But B had no *approved*
redemption, and email links could not be traversed, so A was never reached.

## What changed

1. **Previous pending reviews count.** risk contribution = correlation score ×
   status weight. The weights are approved 1.0, pending_review 0.9, denied 0
   and none 0. Per account, approved takes precedence. Repeated attempts count
   once, and other promotions are ignored. Only the status is used, never the
   stored score or reasons, so nothing propagates. The final score is the
   maximum single contribution, rounded at the end.
2. **Exact canonical email is a graph edge**, alongside the cookie and the
   local storage ID. The search starts at depth 1 from the request's
   identifiers plus the current canonical email. At depth 2 it follows the
   historical identifiers plus the canonical emails of the depth-1 accounts.
   Weaker email signals stay pairwise.
3. **Mixed-signal paths** score 0.9 × the weakest edge. Edge scores are both
   identifiers 100, canonical email 95 and a single identifier 80. Browser-only
   indirect paths keep their fixed 50. With several parents, the strongest
   path wins; on ties, the smallest ID wins.
4. **Explainability.** Path steps carry their edge score, and indirect
   accounts carry `pathScore`. Each linked account carries
   `previousRedemptionStatus`, `statusWeight` and `riskContribution`. Reason
   codes distinguish approved from pending review, and direct, indirect,
   mixed-signal and email evidence. The honeypage shows the correlation
   strength separately from the risk contribution.

## Summary

| Scenario | Path / evidence (final attempt) | Expected → observed score | Expected → observed status | Result |
|---|---|---|---|---|
| **A** Mixed-signal correlation | B: email d1 (95) × pending 0.9 = **86**; A: C→B→A [canonical 95, cookie+local 100] = 86 × approved 1.0 = **86** | 86 → **86** | pending_review → **pending_review** | ✅ |
| **B** Canonical match, pending review only | B: email d1 (95) × pending 0.9 = **86**; Y: indirect 86 × none = 0; X (approved) is 3 hops away, **not linked** | 86 → **86** | pending_review → **pending_review** | ✅ |
| **C** Canonical match, no previous redemption | B: email d1 (95) × none = 0 | 0 → **0** | approved → **approved** | ✅ |
| **D** Opposite direction | B: direct (100) × none = 0; A: C→B→A [cookie+local 100, canonical 95] = 86 × approved = **86** | 86 → **86** | pending_review → **pending_review** | ✅ |
| **E** Fuzzy email to an intermediary | B: email **d0** fuzzy (45) × pending 0.9 = **41**; A **not reached** (0 graph queries) | 41 → **41** | approved → **approved** | ✅ |
| **F** Repeated suspicious attempts | B tried 3× (100, 100, 100, never denied); C: B 86 (one reason), A 86 | 86 → **86** | pending_review → **pending_review** | ✅ |
| **G** Unrelated accounts | nothing linked | 0 → **0** | approved → **approved** | ✅ |
| **H** Duplicate redemption | A redeems twice: `duplicate_redemption` | 0 → **0** | denied → **denied** | ✅ |

`d1`/`d0` = depth. Emails use a random 8-letter tag per person (e.g.
`bruno.<tag>@gmail.com` and `bruno<tag>+alt@gmail.com` are one Gmail mailbox).

- **Scenario execution: 8/8 scenarios ran, 21/21 attempts.** For every
  attempt, API = Supabase = honeypage (score, status, number of linked
  accounts), and exactly one request was sent per double click.
- **Expectations met: 8/8 final attempts**, checked automatically
  (`check()` in the driver, `expectation_met` in `results.csv`). Type, depth,
  previous status and contribution of every expected linked account matched.
  So did the edge signals of the mixed paths (A, D), and accounts that must
  not be linked were absent (B: X; E: A; G: A).
- **This is functional correctness, not prevention effectiveness.**
  Scenarios A, B, D and F show that the attempts are now *sent to review*.
  Nothing is blocked: a reviewer decides. Each scenario has n = 1 and was
  designed to exercise the policy. False-positive rates on real traffic
  were not measured (no real data). See [Limitations](#known-limitations-and-false-positive-risks).

### Behaviour also visible in intermediate attempts

- **B B#1** (86, pending_review) is itself new behaviour. The path
  B →browser→ Y →canonical→ X reached X's approved redemption. Before this
  change it was approved at 0 (Y had not redeemed, and email links were not
  edges).
- **F B#2, B#3:** B's own earlier pending attempts are not linked accounts.
  They never count for B, and the duplicate rule needs an approved
  redemption, so each retry is `pending_review` at 100 (from A), never more.
- **E B#1** (100) is a plain browser match; E C#1 ran **0 graph queries**
  because a fuzzy email link is never a frontier.

## Setup

| Item | Value |
|---|---|
| Code | branch `v2`, commit `f04af19` plus the uncommitted email correlation and multi-signal changes |
| Backend | Go build of the current source at `http://localhost:3000`, `APP_ENV=development`; log captured through `scripts/redact_log.mjs` (`raw/backend-detection.log`) |
| Frontend | `fe/server.py` at `http://localhost:5173` |
| Database | Supabase PostgreSQL, one active promotion `WELCOME20` |
| Browser | Headless Chrome 158.0.8127.37. **Each browser of a scenario is a separate new profile** with fresh identifiers, deleted afterwards |
| Accounts | Synthetic only: first name `Multisignal`, last name `Synthetic-<run>`; random password per run, never stored; no email is ever sent |
| Screenshots | `screenshots/<SCENARIO>-<ACCOUNT>-<ATTEMPT>.png`: the whole *Redemption result* section, 1280 CSS px at deviceScaleFactor 2 |

The procedure is in `scripts/e2e_multisignal.mjs`, which reuses the CDP
client and page helpers of `../email_correlation/scripts/e2e_email.mjs`. It
signs up, logs out and double-clicks Redeem. For each attempt it records the
identifiers, the API response with its latency (CDP timestamps) and the
rendered honeypage (status badges, contributions, path steps), then takes a
screenshot and checks the expectations. `scripts/export_results.sql` exports
the run read-only, and `scripts/build_results_csv.mjs` joins both into
`results.csv`.

## Database verification

`scripts/verify.sql` → `raw/supabase-verification-202612011623.txt`
(read-only):

| Check | Result |
|---|---|
| Accounts of the run with stored email features | 21 / 21 |
| Redemptions referencing their own redeem observation | 21 / 21 (10 approved, 10 pending_review, 1 denied) |
| Status weight consistent with the stored status (1 / 0.9 / 0) | 17 / 17 linked entries |
| Stored `previousRedemptionStatus` = most relevant status among the redemptions that existed **before** the attempt (approved > pending > denied > none) | **17 / 17** |
| `risk_score` = highest single `riskContribution` (never a sum) | **21 / 21** |
| Mixed paths: `pathScore` = round(0.9 × weakest edge); no direct signal claimed | 5 / 5 |
| Email entries: canonical at depth 1 with path [current, account]; weaker at depth 0, no path | 4 / 4 and 1 / 1 |
| Reasons matching a linked entry's status and contribution | 13 / 13 (+1 duplicate reason) |
| Self links / duplicate linked accounts | 0 / 0 |

The second status check confirms, from the database alone, that no attempt
counted its own redemption or a later one. `raw/explain-batch-queries.txt`
(`scripts/explain.sql`) shows the plans of the three new batch queries. With
about 400 rows per table, PostgreSQL chooses sequential scans. With sequential
scans disabled, `account_email_canonical_idx` serves the canonical email
lookup and the redemption indexes serve the status query. No index or schema
change was needed.

## Query count and performance

The redemption runs inside one transaction, with the promotion row locked.
Compared with the email correlation version:

| Step | Before | After |
|---|---|---|
| Graph exploration, depth 2 | ≤ 2 batch queries (browser) | **≤ 4** (browser 2 + canonical email 2); each skipped when nothing new is looked up |
| Previous redemptions | `GetApprovedRedemptionsByAccounts` (1) | `GetRedemptionStatusesByAccounts` (1, `DISTINCT account_id, promotion_id, status`) |
| Total per redemption | — | **at most +2 queries**, none per account |

Same driver scenarios, before vs after: `regression/*/query-cost.txt`,
produced by `scripts/compare_latency.mjs`, using the server-side
`exploration.elapsedMs`:

| Rerun | Attempts with more graph queries | Mean added queries (those attempts) | Graph exploration ms (those attempts) |
|---|---|---|---|
| Email scenarios (`202612010355` → `202612011625`) | 9 / 33 | +2.44 | 159 → 201 |
| Graph scenarios (`202612010353` → `202612011622`) | 6 / 10 | +2.00 | 115 → 256 |
| V1 baseline (`202612010352` → `202612011624`) | 4 / 12 | +2.00 | 96 → 231 |

- Each batch query costs about **60–70 ms** of Supabase round trip. A
  canonical-only first level now costs 3 graph queries (≈ 200 ms) instead
  of 0. This run's final attempts spent 0–220 ms in graph exploration.
- End-to-end request latency (≈ 0.7–1.2 s) is dominated by network
  variance. Some reruns were *faster* than the originals, so **no overall
  latency overhead is claimed**. This was not a controlled A/B run.
- The added queries lengthen the serialized section under the promotion
  lock. The locking, `READ COMMITTED` visibility and the
  `redemptions_single_approval_idx` safeguard are unchanged, and the
  concurrency tests (`TestRedeemConcurrent*`) pass.

## Regression

Reruns of the unchanged drivers: `../baseline_v1/scripts/e2e.mjs`,
`../email_correlation/scripts/regression/graph/e2e_graph.mjs` and
`../email_correlation/scripts/e2e_email.mjs`. `scripts/compare_regression.mjs`
matches rows by scenario, account and attempt, and compares the
expected/observed columns of the original CSV with the rerun:

| | Original | Rerun | Decision, score, linked accounts, reasons, path evidence | Other differences |
|---|---|---|---|---|
| V1 baseline | 12/12 | 12/12 | **identical** | 3 × `ui_badges_consistent` (label change, below) |
| Graph | 10/10 | 10/10 | **identical** | none (0 differences) |
| Email | 33/33 | 33/33 | **identical** | 9 × `graph_queries` (intended, below) |

**No decision or score changed in the earlier scenarios.** None of them has a
linked account with a pending review *before* a later attempt, and none has a
canonical email edge leading to another redeemed account. The new behaviour
therefore shows only in this evaluation's scenarios.

### Intentional behavioural changes (identified, not silently re-expected)

| Change | Where it shows |
|---|---|
| A linked pending review adds 0.9 × correlation (was 0) | unit tests `pending and denied redemptions: pending weighs 0.9` (was 0 → now 90) and `indirect pending…` (0 → 45), annotated in `detector_test.go`; scenarios A, B, F here |
| Exact canonical email links are graph edges: `depth: 1`, `path: [current, account]` (were `depth: 0`, `path: []`) | `TestRedeemEmailCorrelation` (canonical cases, annotated); email rerun: 5 canonical entries now depth 1 |
| `MaxGraphQueries` 2 → 4; more graph queries in email/graph/V1 scenarios with canonical matches or email features | `TestExplorationLimits`; email rerun `graph_queries` 0→3, 1→2/3, 2→4 |
| New persisted fields: `previousRedemptionStatus`, `statusWeight`, `riskContribution`, `pathScore`, path step `score`; reasons also carry `pathEvidence` | JSON tests (`TestResultJSON`, `TestEmailLinkedAccountJSON`), route tests; the old CSV builders don't read them |
| Honeypage badge "Already redeemed / Not redeemed" → previous status ("Previously redeemed (approved)", "Previous attempt pending review", "Previous attempt denied", "No previous redemption") | V1 builder's literal-text check `ui_badges_consistent` false in 3 rows; the same invariant on the new labels (`scripts/check_status_badges.mjs`): **12/12** V1, **10/10** graph |
| `GetApprovedRedemptionsByAccounts` replaced by `GetRedemptionStatusesByAccounts` | DAO tests rewritten |

## Unit and integration tests

`cd be && go test -count=1 ./...` → `raw/go-test-all.txt`: **all packages
pass**. That is 265 test cases including subtests, 0 failed and 0 skipped (DB
tests ran against Supabase). `gofmt -l .` and `go vet ./...` are clean
(`raw/gofmt-vet.txt`).

| Required coverage | Test |
|---|---|
| Approved / pending_review / denied / no previous redemption | `TestStatusWeightedRisk`, `TestPreviousRedemptionStatus` |
| Multiple pending attempts without accumulation | `TestPreviousRedemptionStatus`, `TestPendingReviewDoesNotAmplify`, `TestRedeemRepeatedPendingAttempts` (DB), `TestGetRedemptionStatusesByAccounts` (DB) |
| Approved takes precedence over pending_review | `TestPreviousRedemptionStatus` |
| Redemption of a different promotion | `TestPreviousRedemptionStatus`, `TestAssessRedemption`, DAO test |
| Canonical email → browser traversal | `TestExploreMultiSignalGraph`, `TestMixedSignalScenario`, `TestRedeemMixedSignalScenario` (DB) |
| Browser → canonical email traversal | `TestExploreMultiSignalGraph`, `TestMixedSignalOppositeDirection`, `TestRedeemMixedSignalOppositeDirection` (DB) |
| Mixed-signal path scoring | `TestPathScore` (86 / 86 / 72, browser-only 50, no sum within an edge) |
| Multiple paths, deterministic selection | `TestExploreMultiSignalGraph` (strongest path wins over the smaller ID; ties → smaller ID), `TestExploreMultiSignalDeterministic` |
| Direct / indirect deduplication | `TestExploreMultiSignalGraph` (direct takes precedence; browser + canonical on one account) |
| Fuzzy matches not traversable | `TestExploreMultiSignalGraph`, `TestRedeemFuzzyEmailIsNotAGraphEdge` (DB) |
| Cycles and limits | `TestExploreMultiSignalGraph` (cycle B-A-D-B, current email never looked up again, identifier, query and account limits), `TestExploreMultiSignalLookup` (errors) |
| Duplicate redemption unchanged | `TestRedeemDuplicate`, `TestRedeemConcurrentSameAccount`, scenario H |
| Persistence of reasons and path evidence | `TestRedeemMixedSignalScenario`, `TestRedeemCanonicalMatchPendingOnly` (DB) |
| Pending reviews cannot amplify historical scores | `TestPendingReviewDoesNotAmplify` (stored scores deliberately 100; chain stays 90) |

## Known limitations and false-positive risks

- **Pending reviews are suspicion, not abuse.** A pending attempt keeps
  adding 0.9 × correlation until a reviewer changes its status. If the
  reviewer clears it, it must be set to `approved` or `denied` to stop
  counting as a pending review. No review workflow exists yet.
- **Shared mailboxes.** A family or team email, or an address reused across
  test accounts, is a strong canonical edge (95). Combined with a shared
  computer it reaches 86 through two hops.
- **Shared computers.** A public or household browser shared by B and A,
  plus B's canonical match with C, sends C to review (86) even if A and C
  are different people.
- **Non-monotone scores (by design).** A browser-only path with both
  identifiers on both edges stays 50, while canonical + single identifier
  gives 72. This preserves the previous browser-only behaviour as specified.
- **BFS keeps the shortest depth.** A direct single-identifier link (80) is
  not upgraded when a stronger mixed path (86) also exists.
- **Depth 2 only.** In scenario B, X's approved redemption is 3 hops from C
  and is not seen. Longer chains evade detection.
- **Evasion.** Different (non-canonical) emails plus fresh browsers still
  defeat detection. Canonical normalization covers only six documented
  domains.
- **Cost.** Up to 4 graph queries inside the promotion lock (≈ 60–70 ms each).
  Canonical matches and identifier lookups are bounded in count but not in
  rows.
- **Uncalibrated heuristics.** The 0.9 weights and the hop penalty are hand-set
  heuristics, not probabilities, and there is no weighted or sigmoid fusion
  yet.

## Data and security

- **Synthetic data only, nothing deleted.** `raw/db-counts-pre-run.txt` →
  `raw/db-counts-post-run.txt`: accounts 256 → 410, observations 504 → 809,
  redemptions 225 → 365. Every run of this session only added rows. That
  includes preliminary runs, regressions and the Go tests' committed
  concurrency fixtures, which delete themselves.
- **No credential exposure.** Database access goes through
  `scripts/safe_psql.mjs`. It reads `be/.env` itself, passes the connection
  only through `PG*` environment variables (never argv), and redacts the
  password, user, host and any `postgres://` URL from all psql output and
  errors. The original V1/graph CSV builders pass `DATABASE_URL` on the psql
  command line. They were run with `DATABASE_URL` set to a placeholder and
  `scripts/shim/` first in `PATH`, so the real URL never appeared in a
  process argument or error. Backend logs were piped through
  `scripts/redact_log.mjs`. Every saved output was scanned for
  `password=`, `postgres://`, `pooler.` and `supabase.co`: 0 matches outside this README (absolute source paths in GORM slow-query log lines were made repo-relative).
- Detailed account evidence (emails of linked accounts) is returned only with
  `APP_ENV=development`, for this synthetic demonstration.

## Preliminary runs

| Run | What | Outcome | Why not reported |
|---|---|---|---|
| `202612011616` | all scenarios | 8/8 pass | the new 4th "Previous redemption" column was clipped behind a horizontal scroll; layout changed to 3 columns. Results file not kept (DB rows remain) |
| `202612011617` | all scenarios, 3-column layout | 8/8 pass (`raw/preliminary_runs/`) | superseded after the reason DOM fix below |
| `202612011620` | V1 regression | decisions identical | superseded (same UI as `202612011617`) |
| `202612011621` | graph regression | decisions identical; `ui_matches_db` false in 2 rows | the reason panel had moved the step chips inside its `<dl>`, which the graph builder reads as matching signals. The step evidence was moved after the `<dl>` and `dd.path-line` restored; the rerun `202612011622` shows 0 differences |

## Reproduce

```sh
cd be && go build -o /tmp/argus-be . && (/tmp/argus-be 2>&1 | node ../evaluation/multisignal_graph/scripts/redact_log.mjs > /tmp/backend.log &)
python3 fe/server.py &
S=evaluation/multisignal_graph/scripts
node $S/e2e_multisignal.mjs /tmp/argus-ms                       # prints the run ID
node $S/safe_psql.mjs -q -At -v run=<RUN> -f $S/export_results.sql > /tmp/argus-ms/db-<RUN>.json
node $S/build_results_csv.mjs /tmp/argus-ms/results-<RUN>.json /tmp/argus-ms/db-<RUN>.json > evaluation/multisignal_graph/results.csv
node $S/safe_psql.mjs -q -v run=<RUN> -f $S/verify.sql
node $S/safe_psql.mjs -q -v account=<ACCOUNT_ID> -f $S/explain.sql
node $S/safe_psql.mjs -q -f $S/db_counts.sql
# Regression (original drivers, unchanged)
node evaluation/baseline_v1/scripts/e2e.mjs /tmp/argus-v1 ABCDEFG
node evaluation/email_correlation/scripts/regression/graph/e2e_graph.mjs /tmp/argus-graph ABCDE
node evaluation/email_correlation/scripts/e2e_email.mjs /tmp/argus-email
# The V1/graph builders call psql with DATABASE_URL as an argument: never give them the real URL.
PATH=$PWD/$S/shim:$PATH DATABASE_URL=placeholder node evaluation/baseline_v1/scripts/build_results_csv.mjs /tmp/argus-v1/results-<RUN>.json > v1.csv
node $S/compare_regression.mjs evaluation/baseline_v1/results.csv v1.csv scenario,account,attempt <columns>
node $S/check_status_badges.mjs /tmp/argus-v1/results-<RUN>.json
node $S/compare_latency.mjs <before results JSON> <after results JSON>
cd be && go test -count=1 ./... && gofmt -l . && go vet ./...
```

## Files

```text
multisignal_graph/
├── README.md
├── results.csv                     one row per attempt of run 202612011623
├── screenshots/                    <S>-<ACCOUNT>-<N>.png (21)
├── raw/
│   ├── e2e-results-202612011623.json   driver output (API bodies, UI reads, checks)
│   ├── db-export-202612011623.json     read-only export of the run
│   ├── supabase-verification-202612011623.txt
│   ├── explain-batch-queries.txt
│   ├── db-counts-pre-run.txt, db-counts-post-run.txt
│   ├── backend-detection.log           redacted backend log of the session
│   ├── go-test-all.txt, gofmt-vet.txt
│   └── preliminary_runs/
├── regression/{v1,graph,email}/
│   ├── results.csv, comparison.txt, query-cost.txt, status-badge-check.txt (v1, graph)
│   ├── raw/ (driver output, verification, email DB export)
│   └── screenshots/
└── scripts/
    ├── e2e_multisignal.mjs, build_results_csv.mjs, export_results.sql, verify.sql, explain.sql, db_counts.sql
    ├── safe_psql.mjs, shim/psql, redact_log.mjs
    └── compare_regression.mjs, compare_latency.mjs, check_status_badges.mjs
```
