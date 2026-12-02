# Argus — Final UI (honeypage result redesign)

Frontend-only change: the redemption result of the honeypage (`fe/src/honey.html`,
`fe/src/js/pages/honey.js`, `fe/src/style.css`, plus `sentFingerprint()` in
`fe/src/js/api.js`). No change to the detection algorithms, scoring weights,
graph traversal, decision policy, candidate retrieval, database schema or
backend. Scoring policy `weighted-logistic-v1` (commit `22eefb8`).

## What changed

The old result showed every technical detail at once (risk text with the full
formula, a dense three-column table, email analysis and a reasons list
repeating each account). The new result has one visual hierarchy, top to bottom:

| Level | Content | Default |
|---|---|---|
| 1. Decision | Banner: green **Approved**, amber **Pending review**, red **Denied** | visible |
| 2. Summary | **Promotion abuse risk** (large, bar, review threshold 80); **primary reason** in one line; counts: correlated accounts, previously approved, previously pending review | visible |
| 3. Risk score breakdown | strongest contribution **+** multiplicity bonus **=** final risk; correlation vs. abuse risk note; "heuristic, not probabilities" | visible |
| | How the score is computed: the 4 formulas (pairwise sigmoid model, graph path, contribution, multiplicity) and this redemption's numbers | collapsed |
| 4. Correlated accounts | One row per account, sorted by descending risk contribution: email, main evidence, previous redemption, contribution (correlation × weight), Details. First 10 rows, then "Show N more accounts". Truncation warnings stay visible above the list | visible |
| | Per account: ID, correlation type/depth/strength, status weight, role in the score, **graph path** (vertical chain of accounts with labeled edges: shared evidence + edge strength, then 0.9^(depth − 1) × weakest edge), matching signals, **correlation model** (value × weight per family, bias, z, 100 · sigmoid(z), path strength, kept value), email evidence, reason codes | collapsed |
| 5. Technical details | Email analysis · Persistent identifiers · Browser fingerprint components · Network metadata · Shipping address · Graph exploration · Scoring parameters · Candidate retrieval and performance | collapsed |

Each item appears once: the old "Promotion abuse reasons" panel is gone. Its
duplicate reason is in the summary, its per-account reasons are in the account
details, and the multiplicity reason is in the breakdown.

Implementation notes:
- Vanilla JS and CSS only, native `<details>` for every collapsible part, no
  library. Backend strings are still rendered with `textContent`.
- The graph is drawn with plain elements from the backend's own `path` and
  `pathEvidence`.
- Unrounded values (`correlation.score`, `scoring.baseRisk`, etc.) are shown in
  the breakdown and in the account details. Rounded values are shown in the rows.
- The fingerprint components and the local storage ID come from this browser
  (they are not returned by the backend). The device cookie is HttpOnly and is
  not shown. The raw IP and headers are never returned to the page.
- Detection details are still shown only when the backend returns `detection`
  (development mode). In production only the decision banner appears.
- Unchanged: authentication pages, the promotion list, the address form, and
  the redemption flow (a single request per click).

## Validation

Run **`20261202181901`** (2026-12-02, UTC) for 9 cases. Case C was rerun as
**`20261202182102`** to add the technical-panel screenshot; its result was
identical. Setup: real frontend, real backend (development mode, unchanged
since `22eefb8`), headless Chrome 158 with `--no-proxy-server`, Supabase.
Scenarios come from `final_scoring` (n = 1 each, synthetic accounts, one
physical machine; FingerprintJS is blocked except in Fc). Each case uses its
own promotion `FU-<run>-<case>`, deactivated afterwards. Total duration: 94 s.

| Case | Scenario | Status (API) | Banner | Score API = UI | Primary reason | Breakdown | Checks |
|---|---|---|---|---:|---|---|---|
| H1 | Approved, unrelated accounts | approved | Approved | 0 = 0 | No correlated accounts found | 0 + 0 | 14/14 |
| Fa | Approved below threshold (email handle) | approved | Approved | 75 = 75 | Email-linked account already redeemed | 75.12 + 0 | 14/14 |
| Dup | Duplicate redemption | denied | Denied | 0 = 0 | Duplicate redemption | 0 + 0 | 12/12 |
| Aiso | Persistent identifiers | pending_review | Pending review | 98 = 98 | Linked account already redeemed | 97.59 + 0 | 15/15 |
| C | Canonical email (Gmail alias) | pending_review | Pending review | 95 = 95 | Email-linked account already redeemed | 95.26 + 0 | 14/14 |
| D | Graph C → A → B (persistent identifiers) | pending_review | Pending review | 90 = 90 | Indirectly linked account already redeemed | 90 + 0 | 17/17 |
| E | Mixed graph C →(email) B →(storage) A | pending_review | Pending review | 90 = 90 | Email-linked account has a pending review | 85.73 + 4.46 | 16/16 |
| Fc | Email handle + fingerprint | pending_review | Pending review | 99 = 99 | Linked account already redeemed | 99.19 + 0 | 13/13 |
| G3 | Multiplicity, 3 redeemed accounts | pending_review | Pending review | 100 = 100 | Email-linked account already redeemed | 95.26 + 7.20 | 14/14 |

**What the checks cover.** Every case is checked against the API response of
the same attempt:
- The scenario checks from `final_scoring`: status, score, linked accounts,
  signals, correlation, selected path, bonus, qualifying accounts.
- The new UI checks:
  - the banner title matches the status;
  - the "Final risk" term equals the score;
  - the counts match the API (correlated, approved, pending review);
  - there is one row per linked account;
  - min(10, n) rows are visible;
  - rows are sorted by non-increasing contribution;
  - every `<details>` is closed by default;
  - there are 8 technical sections;
  - the expected primary reason is shown;
  - for D, the chain is *This account → A → B*.

**Further observations:**
- **Fc** lists 51 correlated accounts. Accounts from earlier runs on this
  machine share its fingerprint. The 10 strongest rows are shown, followed by
  "Show 41 more accounts". The candidate-retrieval truncation warning
  (fingerprint row limit) is shown above the list, as intended.
- **E**: the primary reason is the account with the strongest contribution.
  That account is the pending-review Gmail alias: 95.26 × 0.9 = 85.73, against
  85.50 for the approved account reached through the graph path. The second
  account is reported as "1 more correlated account(s) redeemed" and adds the
  4.46 bonus.
- **D (narrow, 390 px)**: no horizontal overflow, and the table rows stack
  vertically.

## Screenshots

`screenshots/<case>-<account>.png` is the default view, with everything
collapsed. `-expanded.png` opens the top account and "How the score is
computed". Both are capped at 2600 px.

Recommended backup slides:

| File | Shows |
|---|---|
| `D-C.png`, `D-C-expanded.png` | graph correlation: default view; chain This account → A → B with labeled edges |
| `E-C-expanded.png` | mixed-signal graph and multiplicity bonus, full computation |
| `G3-P.png` | multiplicity: 95.26 + 7.20 = 100 |
| `C-C2-expanded.png`, `C-C2-technical.png` | canonical email: correlation model; email analysis and scoring parameters |
| `Fc-Y.png` | combined email + fingerprint (99), 51 accounts, truncation warning |
| `Aiso-A2.png`, `Fa-Y.png`, `H1-N2.png`, `Dup-U.png` | persistent identifiers, approved below threshold, approved, denied |
| `D-C-narrow.png` | responsive layout at 390 px |

## Reproduce

```sh
# backend (development mode) on :3000, python3 fe/server.py on :5173
node evaluation/final_ui/scripts/e2e_final_ui.mjs /tmp/fu          # all 9 cases
node evaluation/final_ui/scripts/e2e_final_ui.mjs /tmp/fu D,E      # case prefixes
```

`scripts/e2e_final_ui.mjs` is a copy of `final_scoring/scripts/e2e_final_scoring.mjs`.
The CDP client, helpers and scenarios are unchanged. These parts are new: DOM
reading, UI checks, expanded/technical/narrow screenshots, the Dup case, the
case list, and run IDs with second precision. A minute-precision ID made two
runs started in the same minute collide on the unique promotion code, which
aborted one attempt before any change. `scripts/safe_psql.mjs` is copied
unchanged. `raw/` holds the driver output (`results-*.json`, including every
UI reading) and the driver log.

## Remaining demo notes

- **Proxy stall.** A fresh Chrome profile or another browser may still wait 60 s
  on its first page because of the macOS automatic proxy configuration (see
  `final_scoring/README.md`). Use an already warmed-up profile, or start Chrome
  with `--no-proxy-server`.
- **Same-machine fingerprint.** Every new profile on the demo laptop shares its
  fingerprint with all earlier accounts. With FingerprintJS enabled, the list
  therefore grows (51 accounts in Fc), but the strongest accounts stay on top.
  Those extra accounts add no risk.
- **Old driver.** `final_scoring/scripts/e2e_final_scoring.mjs` reads the old
  DOM for its informational fields (table rows, chips). Its pass/fail checks
  (API score = `#risk-score`) still work, but use `e2e_final_ui.mjs` for the
  new page.
