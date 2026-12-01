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