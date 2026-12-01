# Argus — Email-based account correlation

Reported run **`202612010355`** (2026-12-01, 03:55–03:57 UTC): scenarios A–K
of the email correlation specification plus the additional cases L–Q. The
regression check reruns the V1 baseline (run **`202612010352`**) and the graph
scenarios (run **`202612010353`**). The V1 and graph reports in
[`../baseline_v1/`](../baseline_v1/README.md) and
[`../graph_correlation/`](../graph_correlation/README.md) are unchanged.

Everything below was **measured**: read back from Supabase, the API response
and the rendered honeypage. The only exception is the "Expected" columns. These
are hand-designed functional checks, with n = 1 per scenario. They are **not**
detection rates and say nothing about production accuracy.

## Summary

The "Observed evidence" column lists the signals of the matched account, with
the strongest one in bold. Scores are those of the redeeming account B, or C
in N and O.

| Scenario | Emails (A → B) | Expected evidence | Observed evidence | Expected → observed score | Expected → observed status | Result |
|---|---|---|---|---|---|---|
| **A** Gmail dots | `mar.co…@gmail.com` → `marco…@gmail.com` | canonical | **canonical**, handle, stem | 95 → **95** | pending_review → **pending_review** | ✅ |
| **B** Gmail plus | `marco…+first@gmail.com` → `marco…+second@gmail.com` | canonical | **canonical**, handle, stem | 95 → **95** | pending_review → **pending_review** | ✅ |
| **C** googlemail | `marco…@gmail.com` → `marco…@googlemail.com` | canonical | **canonical**, handle, stem | 95 → **95** | pending_review → **pending_review** | ✅ |
| **D** Outlook plus | `marco.rossi…+1@outlook.com` → `…+2@outlook.com` | canonical | **canonical**, handle, stem, token | 95 → **95** | pending_review → **pending_review** | ✅ |
| **E** cross-provider handle | `marcorossi…69@gmail.com` → `…69@outlook.com` | handle | **handle**, stem, numeric | 65 → **65** | approved → **approved** | ✅ |
| **F** stem + numbers | `marco.rossi…1969@gmail.com` → `marco.rossi…69@outlook.com` | stem + numeric | **stem + numeric**, token, handle~ (0.909) | 60 → **60** | approved → **approved** | ✅ |
| **G** token order | `marco.rossi…@gmail.com` → `rossi….marco@yahoo.com` | token | **token** (similarity 0.444) | 50 → **50** | approved → **approved** | ✅ |
| **H** fuzzy | `…marcorossi@gmail.com` → `…marcorossii@outlook.com` | fuzzy | **handle~ / stem~ 0.947** | 45 → **45** | approved → **approved** | ✅ |
| **I** unrelated | `giulia.verdi…@gmail.com` / `tommaso.neri…@outlook.com` | none | none (0 candidates) | 0 → **0** | approved → **approved** | ✅ |
| **J** disposable | `marco…@mailinator.com` | flag only | `is_disposable = true`, no link | 0 → **0** | approved → **approved** | ✅ |
| **K** generic handle | `info@…-shop.test` → `info@…-store.test` | none | none (5 candidates, 0 linked) | 0 → **0** | approved → **approved** | ✅ |
| **L** no prior redemption | `luca.bruni…@gmail.com` → `lucabruni…+promo@gmail.com` (A never redeems) | canonical, recorded | **canonical** recorded, correlation 95, no reason | 0 → **0** | approved → **approved** | ✅ |
| **M** browser + email, same account | same browser, `sara.conti…` → `saraconti…+b` (Gmail) | both families on one account | A once: cookie + local + **canonical** + handle + stem | max(100, 95) → **100** | pending_review → **pending_review** | ✅ |
| **N** browser and email, different accounts | C shares a browser with X; same handle as Y | X browser, Y email | X direct [cookie + local] (not redeemed); Y email **handle** | 65 → **65** | approved → **approved** | ✅ |
| **O** graph + email | C → A → B in the graph; B same handle as C | B indirect + email | A direct; B indirect depth 2, path C→A→B, + **handle** | max(50, 65) → **65** | approved → **approved** | ✅ |
| **P** similar common names | `anna.bianchi.…@gmail.com` → `anna.bianco.…@outlook.com` | weak fuzzy | **handle~ / stem~ 0.895** | 39 → **39** | approved → **approved** | ✅ (link is a false positive) |
| **Q** duplicate | Q B#1 handle match, approved; B redeems again | duplicate | duplicate + **handle** | 65 → **65** | denied → **denied** | ✅ |

`…` is the run's random 8-letter tag. `~` marks a fuzzy similarity signal.

- **Functional: 33/33 attempts pass.** That covers the 18 final attempts above
  and the 15 intermediate ones, which were all approved at 0 except Q B#1
  (approved at 65). For every attempt, the stored status, score and expected
  email evidence match the expectations. The API response and the honeypage
  agree with the database (`api_matches_db`, `ui_matches_db` = true, 33/33),
  and exactly one request was sent per double click.
- **Regression: V1 12/12 and graph 10/10.** Every expected and observed
  column is identical to the original reports, and no email evidence appears
  in either rerun (see [Regression](#regression)).
- **Correlation is not abuse prevention.** All 13 email-linked pairs were
  detected. Only the canonical matches (A–D, score 95) and the browser match
  (M, 100) reached the review threshold. The handle, stem, token and fuzzy
  matches (E–H, N, O, Q B#1) were *correctly correlated* but *approved*,
  because their scores (45–65) stay below 80 by design. L shows a
  correlation without abuse: the link is recorded, and the score is 0 because
  A never redeemed.

## Setup

| Item | Value |
|---|---|
| Code | branch `v2`, commit `f04af19` plus the uncommitted email correlation changes |
| Detection | Browser: 100 / 80 / indirect 50 (unchanged). Email: canonical 95, handle 65, stem + numeric 60, token 50, stem 45, fuzzy 30–50, correlation threshold 30. Per account: max(browser, email). Final score: max over linked accounts that redeemed. Review threshold 80 |
| Retrieval | pg_trgm `%` with threshold 0.5 (transaction-local); canonical matches never limited; at most 50 weaker candidates |
| Backend | Go/Fiber build of the current source at `http://localhost:3000`, `APP_ENV=development`, log captured |
| Frontend | `fe/server.py` at `http://localhost:5173` |
| Database | Supabase PostgreSQL (`pg_trgm` 1.6 in schema `extensions`), one active promotion `WELCOME20` |
| Browser | Headless Chrome 158. **Each browser of a scenario is a separate new profile** with fresh cookie and local storage identifiers, deleted afterwards |
| Accounts | Synthetic only, last name `Synthetic-<run>`; random password per run, never stored. A random 8-letter tag per scenario keeps addresses unique; no email is ever sent |
| Screenshots | `screenshots/<SCENARIO>-<ACCOUNT>-<ATTEMPT>.png`: the whole *Redemption result* section, 1280 CSS px wide at deviceScaleFactor 2 |

**Procedure.** `scripts/e2e_email.mjs` reuses the CDP client and page helpers
of the graph driver. It fills the signup and login forms, clicks Logout, and
double-clicks Redeem. It records the identifiers each browser holds, the API
response with its latency (CDP timestamps) and the rendered honeypage
(including the new *Email analysis* panel), then takes a screenshot.
`scripts/export_results.sql` exports the run from Supabase read-only.
`scripts/build_results_csv.mjs` joins both into `results.csv` and compares
them with the expectations. Pair scenarios use two separate profiles with
different identifiers and no shared account, so **only the email can link
them**. This was verified in `results.csv` (`device_cookie_id`,
`local_storage_id`) and by `verify.sql`.

## Backfill of existing accounts

`go run ./cmd/backfill-email-features` (from `be/`) analyzes every account
with `email.Extract`, the same function used at signup, and upserts the
features in batches. Output is in `raw/backfill-*.txt`.

| Step | Processed | Upserted | Failures | Rows | Content hash (all feature columns) |
|---|---:|---:|---:|---:|---|
| dry run | 91 | 0 | 0 | 0 | – |
| run 1 | 91 | 91 | 0 | 91 | `bf178bba…` |
| run 2 (idempotency) | 91 | 91 | 0 | 91 | `bf178bba…` (identical; only `updated_at` changed) |

Afterwards, every account has features (0 without). Of the 91 accounts, 88
use `argus.test` and 3 use `gmail.com`. The backfill unified two pre-existing,
non-synthetic Gmail accounts under one canonical email (a plus-addressed
variant); the addresses are not reproduced here. `accounts.canonical_email` is
NULL everywhere and was left untouched.

## Scenarios

Features are those stored in `account_email_features` (`results.csv` has them
all). Identifiers are shortened to 8 characters.

### A–D — Canonical matches (95, pending_review)

| | A | B | Canonical (both) | Browsers (cookie / local) |
|---|---|---|---|---|
| A | `mar.cogdqclgup@gmail.com` | `marcogdqclgup@gmail.com` | `marcogdqclgup@gmail.com` | `bfbf9d17`/`382c3b98` vs `4a006223`/`6521d03c` |
| B | `marcotjssmlpo+first@gmail.com` | `marcotjssmlpo+second@gmail.com` | `marcotjssmlpo@gmail.com` | `abc1fda0`/`fa3faee3` vs `c0fe7463`/`8b4435f6` |
| C | `marcokecvpfcj@gmail.com` | `marcokecvpfcj@googlemail.com` | `marcokecvpfcj@gmail.com` | `da781952`/`ff074e05` vs `0882e381`/`9f9697c3` |
| D | `marco.rossizaulkdcr+1@outlook.com` | `marco.rossizaulkdcr+2@outlook.com` | `marco.rossizaulkdcr@outlook.com` (dots kept) | `b04df377`/`b76314fc` vs `3e56501a`/`a702bafb` |

- **Candidates:** 1 each (the canonical match), linked 1.
- **Observed:** a single *Email only* account with correlation 95, signals
  `canonical_email_match` + `email_handle_match` + `email_stem_match` (plus
  `email_token_match` in D), similarity 1/1. The reason was
  `email_linked_account_previous_redemption` with score 95 and the explanation
  "Same canonical email address once the provider's aliases (Gmail dots, plus
  suffixes) are removed.".
- In A, the handle `mar.cogdqclgup` tokenizes as `mar` + `cogdqclgup`, because
  the random tag is appended to the last token. The canonical match does not
  depend on tokens.

![A-B-1](screenshots/A-B-1.png)

### E — Cross-provider handle (65, approved)

- `marcorossicvgtxiwj69@gmail.com` → `marcorossicvgtxiwj69@outlook.com`: the
  canonical emails differ, and the normalized handle `marcorossicvgtxiwj69`
  is equal.
- **Observed:** handle + stem + numeric (`69` = `69`), score 65 (handle). The
  numbers support the handle match but are not summed with it. Approved, with
  the reason stored.

![E-B-1](screenshots/E-B-1.png)

### F — Stem and compatible numbers (60, approved)

- `marco.rossitljdrbck1969@gmail.com` → `marco.rossitljdrbck69@outlook.com`.
  Both have the stem `marcorossitljdrbck`, the numeric tokens `1969` and `69`
  are compatible (four-digit token and its two-digit suffix), and both have the
  token key `marco|rossitljdrbck`.
- **Observed:** stem + token + numeric + handle similarity 0.909. The score is
  60 (stem + numeric): the strongest evidence, not a sum of 60 + 50 + 45 + 48.

![F-B-1](screenshots/F-B-1.png)

### G — Token order (50, approved)

- `marco.rossighipgosy@gmail.com` → `rossighipgosy.marco@yahoo.com`. The tokens
  appear in opposite order but share the token key `marco|rossighipgosy`. The
  stems differ, with handle and stem similarity both 0.444. The Yahoo handle
  is kept as is.
- **Observed:** `email_token_match` only, score 50.

![G-B-1](screenshots/G-B-1.png)

### H — Fuzzy similarity (45, approved)

- `owfflgtumarcorossi@gmail.com` → `owfflgtumarcorossii@outlook.com`: edit
  distance 1 over 19 characters gives a similarity of 0.947 (≥ 0.8). The
  score is 30 + (0.947 − 0.8) / 0.2 × 20 = 45.
- **Retrieval:** found by the pg_trgm `%` operator (threshold 0.5).
  **Correlation:** application-side Levenshtein.

![H-B-1](screenshots/H-B-1.png)

### I, J, K — Negative cases

- **I** `giulia.verdiwirtlvdt@gmail.com` / `tommaso.neridhgzjjor@outlook.com`:
  0 candidates, no correlated account, score 0.
- **J** `marcoxfixqjaa@mailinator.com`: `is_disposable = true` is stored and
  shown as *Disposable email provider* in the Email analysis panel. There is
  no link, the score is 0, and there is no reason (the flag is an
  account-level indicator only).
- **K** `info@nhgqcrlq-shop.test` / `info@nhgqcrlq-store.test`: the exact
  normalized handle `info` retrieved **5 candidates** (the K accounts of all
  three email runs plus the smoke test). **None was linked**: `info` is a
  generic handle (and shorter than 6 letters). This shows that a candidate is
  not a link.

![J-A-1](screenshots/J-A-1.png)
![K-B-1](screenshots/K-B-1.png)

### L — Email correlation without a previous redemption

- A (`luca.brunixczwqkzv@gmail.com`) never redeems. B
  (`lucabrunixczwqkzv+promo@gmail.com`) redeems.
- **Observed:** A is recorded in `potential_linked_accounts` with correlation
  95 (canonical), `reasons = []`, score 0, approved. The banner reads "No promotion abuse
  detected — Correlated accounts were found, but none of them has redeemed
  this promotion."

![L-B-1](screenshots/L-B-1.png)

### M — Browser and email evidence on the same account

- One browser (`40c7fb3f`/`ed0850cf`): A `sara.contifclsoqbw@gmail.com` signs
  up and redeems, then B `saracontifclsoqbw+b@gmail.com` signs up and redeems.
- **Observed:** A appears **once**: `direct · depth 1 + email`, matching
  signals `device_cookie_id`, `local_storage_id`, `canonical_email_match`,
  `email_handle_match`, `email_stem_match`, correlation max(100, 95) = **100**.
  One reason (`linked_account_previous_redemption`, since the browser evidence
  is the strongest) carries the email evidence. The status is pending_review.

![M-B-1](screenshots/M-B-1.png)

### N — Browser and email evidence matching different accounts

- Y `elenalypqtddqmarino77@gmail.com` redeems in browser 2. In browser 1, X
  (`paolo.ferri…`, never redeems) signs up, then C
  `elenalypqtddqmarino77@outlook.com` signs up and redeems.
- **Observed:** two separate accounts. X is direct with cookie + local
  (correlation 100, *Not redeemed*). Y is *Email only* with handle + stem +
  numeric (65, *Already redeemed*). The score is 65 and the redemption is
  approved: the browser link to X adds no risk because X never redeemed.

![N-C-1](screenshots/N-C-1.png)

### O — Graph and email evidence combined

- Browser 1: A (`marta.galli…`), then B `samjeoyogiorgiolombardi@gmail.com`
  redeems. Browser 2: A logs in, then C `samjeoyogiorgio.lombardi@outlook.com`
  redeems. B and C share no browser identifier, but their normalized handles
  match.
- **Observed:** A is direct (cookie + local, 100, not redeemed). **B appears
  once** as `Indirect · depth 2 + email`, with its path C → A → B and the
  evidence of each step preserved. Its matching signals are only the email
  ones (handle + stem), since B shares no browser identifier with C. Its
  correlation is max(50, 65) = 65. The reason is
  `email_linked_account_previous_redemption`, with depth 2, the path and the
  email evidence. The status is approved.
- No graph edge was invented from the email match: the graph exploration
  still used 2 queries and its usual path.

![O-C-1](screenshots/O-C-1.png)

### P — Unrelated users with similar common names (false positive)

- `anna.bianchi.qziigpzx@gmail.com` and `anna.bianco.qziigpzx@outlook.com`
  model **two different people**.
- **Observed:** linked by fuzzy similarity 0.895 with correlation 39, A
  already redeemed, so the redemption is **approved with an email reason**.
  This is a **false-positive correlation**. It stays below the review threshold
  as designed, but it is recorded and shown.
- The shared run tag inflates the similarity: the names alone (`annabianchi`
  vs `annabianco`) give 0.818, which maps to a score of 32. B also retrieved
  3 candidates: A and the two `anna.bianchi…` accounts of the run-1 P scenario
  (trigram ≥ 0.5). Only A was linked.

![P-B-1](screenshots/P-B-1.png)

### Q — Duplicate redemption

- `niccolobgnqhkbu@gmail.com` → `niccolobgnqhkbu@outlook.com` (handle, 65).
  B's first attempt is approved at 65. Its second attempt is **denied** by the
  one-per-account rule, and the email evidence and score 65 are still
  computed and stored (reasons: `duplicate_redemption`, then the email reason).
- A canonical match would not show the duplicate rule. B's first attempt
  would go to pending_review, and the rule only fires on an *approved*
  previous redemption.

![Q-B-2](screenshots/Q-B-2.png)

The other 25 screenshots (every attempt) are in `screenshots/`.

## Candidate retrieval

Retrieval runs one query (after `set_config('pg_trgm.similarity_threshold',
'0.5', true)`). The query is a `UNION ALL` of two parts:

- every account with the same `canonical_email`, never limited;
- weaker candidates with the same normalized handle, alphabetic stem or token
  key, or with `normalized_handle OPERATOR(extensions.%)` /
  `alphabetic_stem OPERATOR(extensions.%)` the current values. They are
  ordered by exact match first, then highest `extensions.similarity`, then
  account ID, with `LIMIT 51`. The 51st row only reveals truncation.

NULL (missing) features are never compared, and the current account is
excluded. In this run, candidates per attempt ranged from 0 to 5 (mean 0.85) and
links from 0 to 1. No retrieval was truncated, and the log has no warning.

**EXPLAIN** (`raw/explain-candidate-query.txt`, F's account B, 254 feature
rows):

- With the default planner, the canonical part uses
  `account_email_canonical_idx`. The weaker part uses a sequential scan
  (expected on a table this small; 1.6 ms execution).
- With `enable_seqscan = off`, the weaker part becomes a **BitmapOr over all
  five indexes**: the handle and stem B-tree indexes, both GIN trigram indexes
  (`account_email_handle_trgm_idx`, `account_email_stem_trgm_idx`, `Index
  Cond: normalized_handle % …`) and the token key index (1.9 ms). So the
  query can use the trigram indexes once the table is large enough.

## Supabase verification

`raw/supabase-verification-202612010355.txt` (output of `scripts/verify.sql`,
read-only):

| Check | Result |
|---|---|
| Accounts of the run with stored email features | 35/35 (1 disposable) |
| Redemptions referencing their own `redeem` observation with both identifiers | 33/33 |
| `email` entries: depth 0, empty path, correlation = email score | 13/13 |
| `direct` / `indirect` entries: path length = depth + 1 | 4/4, 1/1 |
| Entries with email evidence | 13 email, 1 direct (M), 1 indirect (O) |
| Duplicate linked accounts within a redemption, self links | 0, 0 |
| Reason codes stored | `email_linked_account_previous_redemption` ×13 (all with email evidence), `linked_account_previous_redemption` ×1 (M, with email evidence), `duplicate_redemption` ×1 |
| Accounts sharing a canonical email in the run | 6 pairs (A, B, C, D, L, M); none was rejected at signup |
| Accounts with more than one approved redemption of a promotion (whole table) | 0 |
| `pg_trgm.similarity_threshold` in a new session | 0.3 (the default: the 0.5 threshold did not leak) |

## Performance (measured)

| Measure | Value |
|---|---|
| Email retrieval (`set_config` + candidate query, timed in the handler) | mean 170 ms, median 140 ms, range 129–278 ms (n = 33). 0 candidates: mean 150 ms; with candidates: mean 186 ms |
| Database round trips added per redemption | 3, sequential: features of the current account (untimed), `set_config`, candidate query |
| Candidate query execution in PostgreSQL | ≈ 2 ms (EXPLAIN ANALYZE). The cost is network round trips to the remote Supabase instance |
| `POST /api/redeem` end to end (browser, CDP) | mean 1031 ms, median 969 ms, range 852–2107 ms (n = 33) |
| Same graph scenarios, before → after this change | mean 566 ms (original report) → 1120 ms (regression run) |

The end-to-end increase (≈ 550 ms) is larger than the ≈ 3 × 70 ms that the
added round trips explain. Database latency varied during this session: 118
statements over 200 ms were logged, mostly unchanged statements such as
single-row inserts. The graph queries took 62 → 75 ms (1 query) and
122 → 135 ms (2 queries). The difference was **not** isolated with a
controlled A/B run, so no exact overhead is claimed. All email queries run
inside the redemption transaction while the promotion row is locked.

## Regression

The browser-only drivers were rerun against the email-enabled backend and
honeypage.

- **V1 baseline** — the original `../baseline_v1/scripts/e2e.mjs`, unchanged.
  Its emails `e2e-<s>-<acct>-<run>@argus.test` have the stem `eeab` (4
  letters), below the 6-letter minimum, so they cannot produce email
  evidence.
- **Graph** — `graph-<s>-<acct>-<run>` gives stems such as `graphab` /
  `graphac` (7 letters, similarity 0.857), which **would** create fuzzy email
  links between the scenario's accounts. The adapted copy in
  `scripts/regression/graph/` changes only the prefix to `gr-` (stem `grab`, 4
  letters). Nothing else differs: `diff` shows 1 line in `e2e_graph.mjs`, 1
  comment in `build_results_csv.mjs`, and the `LIKE` pattern in
  `export_results.sql` / `verify.sql`.

| | Original report | Regression | Identical expected/observed columns | Email evidence in the rerun |
|---|---|---|---|---|
| V1 baseline | 12/12 (`202611301918`) | **12/12** (`202612010352`) | yes (0 differences) | 0 entries, 0 reasons |
| Graph | 10/10 (`202611302252`) | **10/10** (`202612010353`) | yes (0 differences) | 0 entries, 0 reasons |

`regression/email-contamination-check.txt` holds the SQL check. The persisted
JSON of browser entries now also contains `correlationScore` (and `score` in
reasons). The original CSV builders do not read these fields, so their output
is unchanged.

The honeypage changes keep the DOM the drivers read: the same `.account`,
`.chip`, first `.badge`, `.correlation` and `.path-*` elements. The banner
*text* for an approved redemption with reasons is now generic ("…the evidence
linking it (indirect or email-based) stays below the review threshold"). The
title is unchanged, and the builders do not compare the text.

## Preliminary runs

Each is kept in `raw/preliminary_runs/` (browser output and CSV; no
screenshots).

| Run | What | Outcome | Why not reported |
|---|---|---|---|
| `202612010343` | smoke test, scenario E only | 2/2 as expected | layout check only |
| `202612010344` | all scenarios | 33/33 pass | the Strength column pushed *Promotion* behind a horizontal scroll in screenshots; layout fixed |
| `202612010348` | V1 + graph regression | 12/12, 10/10, identical | same layout issue |
| `202612010350` | all scenarios, fixed layout | **30/33** | cross-run interference, below |

**Run `202612010350`: three failures, all real false-positive correlations.**
In that run the tags had 5 letters.

- E's account A (`marcorossi<tag>69`) was linked at 32 to the two scenario-E
  accounts of the earlier runs. These were different synthetic "people" with
  another 5-letter tag: handle similarity 0.824 and stem similarity 0.8, plus
  the shared `69`.
- P's accounts matched run-1's `anna.bianchi` / `anna.bianco` accounts. That
  was an exact stem and token match (50), since run 1 used no tag for P.

The code behaved as specified; the test design did not isolate runs. Two
changes fixed it:

- The tags became 8 letters. Two runs of the same scenario then reach only
  ≈ 0.6 similarity (verified with the Go code before running).
- P got a tag.

These failures are also evidence for the limitations: a long common name
plus a short distinct suffix reaches the 0.8 fuzzy threshold, and identical
common names match exactly.

## Limitations

- **n = 1 per scenario.** The expectations come from the specification and
  the documented heuristics. A pass shows the implementation behaves as
  specified, not that the heuristics are good abuse signals.
- **False positives are built in:**
  - Same-name users at different providers (`john.smith@gmail.com` /
    `john.smith@outlook.com`) get a handle match (65).
  - Similar names get fuzzy links (P; the interference above).
  - Scores stay below the review threshold except for canonical matches, which
    are equivalent by the providers' documented rules.
- **Canonical normalization covers only six documented domains.** Aliases that
  cannot be derived from the address are out of reach: Outlook aliases,
  Proton additional addresses, Yahoo disposable addresses, Fastmail subdomain
  addressing, iCloud Hide My Email. Proton documents that `.`, `_` and `-` are
  ignored in usernames, but this is not applied (the specification's table
  lists only plus addressing for Proton); the normalized-handle match covers
  it at 65.
- **The disposable list is a snapshot.** New providers are missed until it is
  updated, and an attacker can use a custom domain.
- **Retrieval is bounded.** At most 50 weaker candidates; canonical matches
  are unbounded, so many accounts with the same canonical email are all
  loaded.
- **Latency.** Three sequential round trips are added inside the locked
  redemption transaction (see Performance).
- **Single environment:** one machine, headless Chrome, remote Supabase, one
  night.

## Remaining synthetic data

Nothing was deleted. Table counts went from 91 accounts / 179 observations /
78 redemptions / 0 email features (`raw/db-counts-pre-backfill.txt`) to 254 /
500 / 223 / 254 (`raw/db-counts-post-run.txt`). The difference is only
additions:

| Run | Identify by | Accounts | Redemptions |
|---|---|---:|---:|
| `202612010343` (smoke) | `last_name = 'Synthetic-202612010343'` | 2 | 2 |
| `202612010344` (preliminary) | `last_name = 'Synthetic-202612010344'` | 35 | 33 |
| `202612010350` (preliminary) | `last_name = 'Synthetic-202612010350'` | 35 | 33 |
| `202612010355` (reported) | `last_name = 'Synthetic-202612010355'` | 35 | 33 |
| `202612010348` regression (preliminary) | `e2e-%-202612010348@argus.test`, `gr-%-202612010348@argus.test` | 13 + 15 | 12 + 10 |
| `202612010352` / `202612010353` regression | `e2e-%-202612010352@argus.test`, `gr-%-202612010353@argus.test` | 13 + 15 | 12 + 10 |

The email runs use real provider domains (gmail.com, outlook.com, …) with
random 8-letter tags, which are very unlikely to belong to anyone. No message
was ever sent: Argus has no email verification. The Go DAO, route and
backfill tests run in rolled-back transactions. The signup rollback test
commits nothing, because both of its transactions fail by design.

## Reproducing

Running the drivers **writes synthetic records** to the database the backend
uses.

```sh
cd be && go run ./cmd/backfill-email-features -dry-run   # then without -dry-run
cd be && go run .                                         # http://localhost:3000, APP_ENV=development
python3 fe/server.py                                      # http://localhost:5173
node evaluation/email_correlation/scripts/e2e_email.mjs /tmp/argus-email    # prints the run ID
# Read-only (DATABASE_URL in your shell, never committed):
psql "$DATABASE_URL" -X -q -At -v run=<RUN> -f evaluation/email_correlation/scripts/export_results.sql > /tmp/argus-email/db-<RUN>.json
node evaluation/email_correlation/scripts/build_results_csv.mjs /tmp/argus-email/results-<RUN>.json /tmp/argus-email/db-<RUN>.json > results.csv
psql "$DATABASE_URL" -X -q -v run=<RUN> -f evaluation/email_correlation/scripts/verify.sql
psql "$DATABASE_URL" -X -q -v account=<ACCOUNT_ID> -f evaluation/email_correlation/scripts/explain.sql
# Regression
node evaluation/baseline_v1/scripts/e2e.mjs /tmp/argus-v1 ABCDEFG
node evaluation/email_correlation/scripts/regression/graph/e2e_graph.mjs /tmp/argus-graph ABCDE
cd be && go test -count=1 ./... && gofmt -l . && go vet ./...
```

## Files

```text
email_correlation/
├── README.md                      this report
├── TECHNICAL_REPORT.md            implementation report (files, functions, algorithms, tests)
├── results.csv                    one row per attempt of run 202612010355 (expected vs observed, features, retrieval, API/UI/DB)
├── screenshots/                   33 PNGs, <SCENARIO>-<ACCOUNT>-<ATTEMPT>.png
├── scripts/
│   ├── e2e_email.mjs              Chrome driver for scenarios A–Q (multi-profile)
│   ├── build_results_csv.mjs      builds results.csv from the browser output and the Supabase export
│   ├── export_results.sql         read-only export of a run (JSON)
│   ├── verify.sql                 read-only integrity checks
│   ├── explain.sql                EXPLAIN ANALYZE of the candidate query
│   └── regression/graph/          graph driver with unrelated email handles (prefix gr-)
├── raw/
│   ├── e2e-results-202612010355.json, db-export-202612010355.json
│   ├── supabase-verification-202612010355.txt, explain-candidate-query.txt
│   ├── backfill-dry-run.txt, backfill-run.txt
│   ├── backend-detection.log      graph exploration and email retrieval log lines of every redemption in this session
│   ├── db-counts-pre-backfill.txt, db-counts-pre-run.txt, db-counts-post-run.txt
│   ├── go-test-all.txt, go-test-email-detection.txt, gofmt-vet.txt
│   └── preliminary_runs/
└── regression/
    ├── email-contamination-check.txt
    ├── v1/     results.csv, screenshots/, raw/ (run 202612010352)
    └── graph/  results.csv, screenshots/, raw/ (run 202612010353)
```

**`results.csv` format.** Linked accounts are written
`LETTER:type:correlationScore[signals]{h=handleSimilarity,s=stemSimilarity}`.
Signal names are shortened: `cookie`, `local`, `canonical`, `handle`, `stem`,
`token`, `numeric`, `handle~`, `stem~`. Reasons are `code:LETTER:score`.
Accounts from other runs appear by their short ID.

**Data and privacy.** All accounts are synthetic. The repository stores no
credentials, JWTs, `.env` values or database URLs. Detection details
(including other accounts' emails) are returned only with
`APP_ENV=development`.
