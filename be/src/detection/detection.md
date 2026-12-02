# Argus detection engine
The argus detection pipeline is the following:

```mermaid
flowchart TD
    A["<b>Honeypage</b><br/>User clicks Redeem"]
    B["<b>EnableJWT()</b><br/>Retrieve account ID"]
    C["<b>EnableBrowserIdentification()</b><br/>Retrieve cookie ID and local storage ID"]
    D["<b>Redemption handler</b><br/>Retrieve promotion and relevant historical data"]
    E["<b>Detection Engine</b><br/>1. Find potentially related accounts<br/>2. Check previous successful redemptions<br/>3. Compute risk score<br/>4. Generate explanations"]
    F["<b>Save redemption in Supabase</b><br/>Observation + score + reasons + decision"]
    G["Approved"]
    H["Manual review"]

    A -->|POST /api/redeem| B
    B --> C
    C --> D
    D --> E
    E --> F
    F --> G
    F --> H

    style E stroke:#8b5cf6,stroke-width:2px
    style G fill:#14281d,stroke:#22c55e,color:#ffffff
    style H fill:#302211,stroke:#f59e0b,color:#ffffff
```

## Version 1 - Persistent cookie / local storage values
- Both IDs (Cookie and Local) match: strong correlation
- Only one ID matches: possible correlation
- No match: Cannot say anything

Implemented in `correlation.go`, `scoring.go` and `detector.go`: a linked
account that already redeemed the same promotion scores 100 (both IDs) or 80
(one ID); the final score is the maximum per account. See `be/README.md`.

## Version 2 - Graph-based account correlation
Accounts that never shared an identifier with the current one can still be
connected through an intermediate account that used both browsers:

```text
C --(cookie + local)--> A --(cookie + local)--> B
```

- Depth 1 (direct): accounts sharing the current redemption's identifiers.
- Depth 2 (indirect): accounts sharing any identifier with a depth-1 account.

Implemented in `graph.go` as a bounded BFS (`ExploreLinkedAccounts`): max depth
2, max 100 linked accounts, max 100 extra identifier lookups, 2 batch queries.
Each linked account records its correlation type, depth, path and the signals
of each step. An indirect account that already redeemed the same promotion
scores 50 (below the review threshold: weak evidence); direct scoring is
unchanged and the final score is still the maximum per account. Evaluation:
`evaluation/graph_correlation/`.


## Version 3 - Email analysis
We can define a dedicated pipeline for email analysis:
- Email reputiation: does the used email belong to a disposable provider? -> Sus person evidence
- Email equivalence: do two different emails points to the same email? -> Strong evidence
- Email similarity: do two different addresses belong to the same person? -> Medium evidence

Pipeline steps (assuming original email: marco.rossi1969+shop@gmail.com):
1. Disposable email detection: Check domain against a known disposable domains list.
2. Provider-specific normalization: Remove provider-supported aliases -> compute canonical_email = marco.rossi1969@gmail.com
3. Feature extraction:
   1. Handle: marcorossi1969
   2. Alphabetic stem: marcorossi
   3. Tokens: marco, rossi
   4. Numeric suffix: 1969
   5. Possible year: 1969
   6. Domain: gmail.com
4. Account correlation: Canonical equality - Handle similarity - Token similarity - Numeric similarity

Which providers use plus addressing (`+tag`):
- Gmail (yes)
- Outlook.com (yes)
- Yahoo (not assumed to be supported)
- Proton Mail (yes)
- Fastmail (yes)
- iCloud (to be verified)

Other email aliasing techniques:
- Gmail: dots in the local part are ignored
- Outlook.com: multiple aliases associated with the same mailbox
- Yahoo: aliases in the `basename-keyword` format
- Proton Mail: additional email addresses and aliases
- Fastmail: subdomain addressing
- iCloud: additional aliases and masked email addresses

### Implemented (email correlation)
- `src/signals/email`: provider-specific canonical email (Gmail/Googlemail dots
  and `+`, `+` on outlook.com, proton.me, protonmail.com, fastmail.com only),
  feature extraction (handle, normalized handle, alphabetic stem, alphabetic and
  numeric tokens, token key), embedded disposable domain list (CC0 snapshot,
  parent-domain matching), Unicode-aware Levenshtein similarity and pairwise
  signals. The "possible year" idea was dropped: numbers are only compared
  (identical, or `1969`/`69`) and never correlate accounts on their own.
- Features are stored at signup (same transaction) in `account_email_features`;
  `cmd/backfill-email-features` fills existing accounts.
- Redemption: candidates by exact canonical email, handle, stem, token key and
  pg_trgm similarity (threshold 0.5, transaction-local), then application-side
  scoring: canonical 95, handle 65, stem + numbers 60, tokens 50, stem 45,
  fuzzy 30–50. The strongest email evidence is the email score; per account,
  max(browser, email); final score unchanged (max over redeemed accounts).
- Email links are direct pairwise evidence. Since version 4, exact canonical
  matches are also graph edges; weaker email links are never expanded.
  Disposable email is an account-level flag only (no link, no risk).
- Details: `be/README.md`. Evaluation: `evaluation/email_correlation/`.

## Version 4 - Previous pending reviews and multi-signal graph
Manual testing found a gap: A redeemed WELCOME20; B (A's browser) was sent to
review at 100; C (isolated browser, B's canonical email) was linked to B at
95 but approved at 0, because B had no *approved* redemption and email links
could not be traversed to reach A.

**Previous pending reviews.** A linked account's contribution is its
correlation score times the weight of its previous redemption of the same
promotion: approved 1.0, pending_review 0.9, denied or none 0. Approved takes
precedence; repeated attempts count once; only the status is used (never the
stored risk score or reasons), so reviews cannot amplify each other. The risk
score is the maximum contribution, rounded at the end. A pending review is a
previous suspicious attempt, not proof of abuse.

**Multi-signal graph.** Graph edges are persistent cookie, local storage and
exact canonical email matches. Depth 1: the request's browser identifiers and
the current account's canonical email; depth 2: the historical identifiers and
canonical emails of the depth-1 accounts (4 batch queries at most). Weaker
email signals (handle, stem, tokens, numbers, fuzzy, disposable) stay pairwise.

```text
C --canonical email (95)--> B --cookie + local (100)--> A     0.9 x min = 86
C --cookie + local (100)--> B --canonical email (95)--> A     0.9 x min = 86
C --canonical email (95)--> B --one identifier (80)--> A      0.9 x min = 72
```

Browser-only indirect paths keep 50. With several parents, the strongest path
wins (smallest ID on ties). Reasons distinguish approved / pending review and
direct / indirect / mixed-signal / email families. Scenario A now scores 86
(B pending: 95 x 0.9; A approved through the mixed path: 86 x 1.0) and is sent
to review. Implemented in `graph.go`, `scoring.go`, `detector.go`; details in
`be/README.md`. Evaluation: `evaluation/multisignal_graph/`.

## Version 5 - Weighted signals
Adds FingerprintJS (visitor ID and device profile), network signals (IP,
User-Agent and Accept-Language) and the shipping address, all direct
(pairwise) signals; graph edges are unchanged. The browser score of a direct
account (and of a graph step) is the sum of the weights of the signals it
shares, capped at 100: cookie 80, local storage 80, fingerprint 50, address 40,
device profile 30, IP 15, headers 10. Accounts linked only by these new signals
are reported but never expanded in the graph: identical machines and
households must not connect the accounts of their other browsers. IP and headers only strengthen accounts
linked by another signal. With cookie and local storage alone this gives the
previous 80 / 100. The correlation score is still max(browser, email).
Details in `be/README.md`.

## Version 5.1 - Validated signals (integration fixes)
Weights, aggregation and decision policy are unchanged; only invalid or
unreliable evidence is excluded. Visitor IDs match only between identical,
known FingerprintJS versions (retrieval and matcher apply the same rule). The
device hash requires at least 5 of the 7 validated components, including the
screen resolution and one component of each group (display, hardware,
system), and is version-independent (versioned hash scheme). Component
values are type- and range-checked; unsupported components are ignored. The
client IP is recorded only when it is a public address (TCP peer, or
X-Forwarded-For from a configured trusted proxy). Shipping addresses must be
complete after normalization. Direct retrieval is tiered (identifiers 500,
fingerprint 100, address 100 rows, newest first) and graph batch queries
return at most 1000 rows; reaching a limit is reported. Details in
`be/README.md`; evaluation in `evaluation/integration_validation/`.
