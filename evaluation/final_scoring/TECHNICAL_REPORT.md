# Final scoring function — technical report

Scoring policy **`weighted-logistic-v1`** (2026-12-02). Fallback commit before
this work: `7ed9fb3` (integration fixes, 416 Go tests and subtests passing).
The new scoring is **not committed** (pending review).

## 1. Problems addressed

| Limitation of the previous policy | Change |
|---|---|
| Visitor ID (50) and device hash (30) added independently; visitor ID + hash + headers = 90 → review on fingerprint alone | One **device fingerprint family**: both = 1, visitor only 0.8, hash only 0.4; weight 3.5 → 66.8 with headers (approved) |
| Email and browser evidence fused by `max`: complementary evidence not rewarded | **Weighted linear model + sigmoid** over five families |
| Final risk = maximum contribution: 1 or 10 redeemed canonical matches gave the same 95 | **Bounded logarithmic multiplicity bonus** |
| Browser-only indirect paths fixed at 50, mixed paths 0.9 × weakest edge | **One path rule** for every indirect path: 0.9^(depth−1) × min(edges) |

Not changed: candidate retrieval (tiers, limits), graph traversal (depth 2,
limits, traversable edge types, cycle prevention, deduplication, one path per
account at its shortest depth), candidate eligibility (supporting signals
never link; email score ≥ 30), email evidence hierarchy, address
normalization, fingerprint validation and version rules, status weights and
precedence, decision policy, database schema.

## 2. Mathematical formulation

### 2.1 Family features (`be/src/detection/model.go`, `familyFeatures`)

| Family k | Signals | Feature f_k ∈ [0, 1] |
|---|---|---|
| persistent | `device_cookie_id`, `local_storage_id` | none 0 · one 0.75 · both 1 |
| device | `fingerprint_id` (same known version), `device_hash` | none 0 · hash only 0.4 · visitor only 0.8 · both 1 |
| email | email evidence (strongest of the hierarchy) | emailScore / 95: canonical 1, handle 0.684, stem + numbers 0.632, tokens 0.526, stem 0.474, fuzzy 0.316–0.526 |
| network | `ip_address`, `http_headers` | 0.5 per signal |
| address | `shipping_address` (normalized match) | 0 or 1 |

Dependent signals are combined inside their family (both members score more
than one, less than two independent families would). The email family uses
only the strongest evidence of the existing hierarchy (canonical 95 > handle
65 > stem + numbers 60 > tokens 50 > stem 45 > fuzzy 30–50); its signals are
never accumulated.

### 2.2 Pairwise correlation (`correlate`)

```text
z            = b + Σ_k w_k · f_k
directScore  = 100 · σ(z),   σ(z) = 1 / (1 + e^(−z))
directScore  = 0             if every family except network is 0
```

| Parameter | Constant | Value |
|---|---|---:|
| bias b | `ModelBias` | −3.0 |
| w persistent | `PersistentWeight` | 6.5 |
| w email | `EmailWeight` | 6.0 |
| w device | `DeviceWeight` | 3.5 |
| w address | `AddressWeight` | 2.6 |
| w network | `NetworkWeight` | 0.4 |

The functional form is that of logistic regression, but **nothing is
trained**: the parameters were chosen by hand from the target behaviour
below, and the output is a heuristic correlation strength, **not a calibrated
probability**. Properties: bounded in [0, 100]; monotone non-decreasing in
every feature (all weights > 0); network alone and missing evidence give 0
(the sigmoid baseline σ(−3) = 4.7 is never returned).

How the values were chosen: the bias fixes the baseline; each weight was set
so that the family alone reproduces the intended strength (both identifiers
"very strong" ≈ 97, one identifier "strong" ≈ 87 and above the threshold,
canonical email ≈ 95 as before, fingerprint "meaningful" ≈ 62 but below the
threshold, address ≈ 40). The network weight was lowered from 0.6 to 0.4
during development: at 0.6 an email handle (75.1) plus a matching
User-Agent/Accept-Language (shared by most users of one browser release)
reached 80.3 and review.

### 2.3 Numerical examples

| Evidence | z | Correlation |
|---|---:|---:|
| Both persistent identifiers | −3 + 6.5 = 3.50 | 97.07 |
| One persistent identifier | −3 + 0.75·6.5 = 1.875 | 86.70 |
| Canonical email | −3 + 6.0 = 3.00 | 95.26 |
| Email handle | −3 + 0.684·6 = 1.105 | 75.12 |
| Email tokens / stem | 0.158 / −0.158 | 53.94 / 46.06 |
| Visitor ID + device hash | −3 + 3.5 = 0.50 | 62.25 |
| Visitor ID + hash + headers | 0.70 | 66.82 |
| Visitor ID + hash + IP + headers | 0.90 | 71.09 |
| Visitor ID only / hash only | −0.20 / −1.60 | 45.02 / 16.80 |
| Shipping address / + headers / + IP + headers | −0.40 / −0.20 / 0.00 | 40.13 / 45.02 / 50.00 |
| Email handle + headers | 1.305 | 78.67 |
| Email handle + fingerprint + headers | 4.805 | 99.19 |
| One identifier + canonical email | 7.875 | 99.96 |
| Same browser (both IDs, fingerprint, headers) | 7.20 | 99.93 |
| IP and/or headers only | — | 0 (never linked) |

Double counting: visitor ID + hash give feature 1 (z contribution 3.5),
not 0.8 + 0.4 = 1.2 (4.2); 62.2 instead of 76.9 if they were independent.

### 2.4 Graph scoring (`scoring.go`: `edgeScore`, `pathScore`)

| Traversable edge evidence | Edge score |
|---|---:|
| Both persistent identifiers | 100 |
| Canonical email | 95 |
| One persistent identifier | 80 |

An edge with several signals keeps the strongest score; fingerprint, network,
address and weaker email evidence never strengthen an edge (they are ignored
by `edgeScore`). Same rule at both hops. For every indirect path:

```text
pathScore = 0.9^(depth − 1) · min(edge scores)
cookie + local → cookie + local      0.9 · min(100, 100) = 90
canonical email → cookie + local     0.9 · min(95, 100)  = 85.5
canonical email → one identifier     0.9 · min(95, 80)   = 72
one identifier → one identifier      0.9 · min(80, 80)   = 72
```

`correlation = max(directScore, pathScore)` for indirect accounts — never a
sum; `CorrelationBreakdown.Selected` records which one is kept. With several
parents the strongest path wins, ties to the smallest intermediate ID
(unchanged rule; with the unified path rule one unit test now resolves a 72 vs
72 tie by ID instead of 50 vs 72 by score).

### 2.5 Previous redemptions and multiplicity (`detector.go`: `scoreRisk`)

```text
riskContribution_i = correlation_i · statusWeight_i
    statusWeight: approved 1.0, pending_review 0.9, denied 0, none 0
    (same promotion only; approved > pending_review > denied; each account once)

baseRisk          = max_i riskContribution_i                   (first on ties)
effectiveCount    = Σ_{i ≠ base, correlation_i ≥ 80} riskContribution_i / 100
multiplicityBonus = min(15, 5 · log2(1 + effectiveCount))
finalRisk         = min(100, baseRisk + multiplicityBonus)
riskScore         = round(finalRisk)
```

| Parameter | Constant | Value | Rationale |
|---|---|---:|---|
| α | `MultiplicityAlpha` | 5 | one additional account of equal strength adds ≈ 4.5–5 points |
| maximum bonus | `MaxMultiplicityBonus` | 15 | multiplicity can never dominate the evidence |
| eligibility | `MultiplicityMinCorrelation` | 80 (= review threshold) | only accounts strong enough to trigger review on their own; fingerprint-only (≤ 71), address-only (≤ 50) and network clusters never qualify |

Accounts are deduplicated by ID before scoring; repeated attempts of one
account never add weight; stored risk scores and reasons are never read.

| Previously redeemed canonical aliases | Base | Effective count | Bonus | Final |
|---|---:|---:|---:|---:|
| 1 (approved) | 95.26 | 0 | 0 | 95 |
| 2 (approved + 1 pending) | 95.26 | 0.857 | 4.47 | 99.7 → 100 |
| 3 (approved + 2 pending) | 95.26 | 1.715 | 7.20 | 100 |
| 10 (approved + 9 pending) | 95.26 | 7.716 | 15 (cap; 15.6) | 100 |
| 2 pending only, one identifier each (86.7) | 78.03 | 0.780 | 4.16 | 82.2 → review |

### 2.6 Decision (unchanged)

Duplicate approved redemption by the current account → `denied` (takes
precedence); otherwise `finalRisk ≥ 80` → `pending_review`; otherwise
`approved`. Correlation strength (how likely two accounts are related) stays
separate from promotion abuse risk (correlation × previous status).

## 3. Explainability

- Every linked account (API and `potential_linked_accounts` JSONB) carries
  `correlation`: policy, the five family terms (feature, weight,
  contribution), bias, z, `directScore`, `indirectScore`, `selected`, `score`;
  plus the existing `correlationScore` (rounded), path, path evidence and
  path score, previous status, status weight and risk contribution.
- The result carries `scoring`: policy, base risk and base account,
  qualifying accounts (excluding the base) and their IDs, effective count, α,
  maximum bonus, eligibility threshold, bonus, final risk. When a bonus
  applies, the reason `multiple_linked_accounts_previous_redemption` stores
  the same summary in the `reasons` JSONB.
- Honeypage (minimal changes): the risk panel shows "strongest contribution +
  multiplicity bonus = final, policy"; each correlated account shows its model
  line ("−3 + persistent IDs 1×6.5 + network 0.5×0.4 = z 3.7 → direct 97.59 ·
  kept direct"); the path rule text is unified; the multiplicity reason has a
  label. No schema change.

## 4. Tests

`go test -count=1 ./...`: **460 tests and subtests passed, 0 failed**
(161 top-level tests; 416 before this work); `gofmt -l` empty; `go vet` clean.
Output: `raw/go-test-v.txt`.

New, `be/src/detection/model_test.go` (14 tests):

| Test | Covers |
|---|---|
| `TestSigmoid` | centering, symmetry, bounds |
| `TestFamilyFeatures` | grouping of dependent signals, values in [0, 1] |
| `TestWeightedAggregation` | the documented scores; z = bias + Σ contributions; breakdown fields |
| `TestModelThresholds` | identifiers and canonical email ≥ 80; fingerprint/address/network/handle + headers < 80 |
| `TestMissingAndNetworkOnlyEvidence` | no evidence, network only, indirect without path → 0; network-only never linked nor risky |
| `TestBoundednessAndMonotonicity` | all 2^7 browser signal subsets × 7 email levels: in [0, 100], adding a signal or stronger email never lowers the score |
| `TestFingerprintDoubleCounting` | both > visitor > hash; both < independent combination; < 80 with headers |
| `TestComplementaryEvidence` | handle + fingerprint > max of each and ≥ 80; email signals not accumulated |
| `TestIndirectSelection` | max(direct, path), never the sum |
| `TestMultiplicity` | 1/3/10 accounts: 95 / 100 (bonus 7.70 for approved-only) / 100 (bonus 15); non-decreasing up to 12 pending |
| `TestMultiplicityBonus` | 0 at 0, α at 1, cap, diminishing increments |
| `TestMultiplicityEligibility` | weak (fingerprint, address), unredeemed and denied accounts excluded; duplicate account entries counted once; zero without history |
| `TestMultiplicityStatusWeighting` | a pending account counts 0.9 of an approved one |
| `TestDuplicateRedemptionDenied` | denied whatever the score |

Extended: `TestPathScore` (unified rule, non-traversable signals never change
an edge), route tests check that every stored linked account has a breakdown
with the policy version and a score consistent with `correlationScore`.

Intentionally changed expectations (all due to the new policy, none
unexpected):

| Test (case) | Before | After | Reason |
|---|---:|---:|---|
| both identifiers / one identifier | 100 / 80 | 97 / 87 | weighted model |
| browser-only indirect path, both identifiers | 50, approved | 90, pending_review | unified path rule |
| indirect pending review | 45 | 81, review | 0.9 × 90 |
| two single-identifier accounts redeemed | 80 | 91 | multiplicity (86.7 + 4.5) |
| direct + indirect redeemed | 100 | 100 (+ multiplicity reason) | cap |
| cookie + canonical email on one account | 95 (email reason) | 100 (direct reason) | complementary families |
| email handle / fuzzy | 65 / 41 | 75 / 40 | model mapping of the unchanged email score |
| visitor ID + hash + headers | 90, review | 67, approved | fingerprint family, conservative |
| hash + headers / hash only / visitor + headers | 40 / 30 / 60 | 20 / 17 / 50 | fingerprint family |
| cookie + IP | 95 | 89 | network weight 0.4 |
| mixed scenario C (B pending, A approved) | 86 | 90 | multiplicity (85.7 + 4.46) |
| pending chain (X2, X3, X4) | 100, 90, 90 | 97, 87, 87 | weighted model; still no amplification |
| strongest-path tie (B vs D) | D (72 > 50) | B (72 = 72, smaller ID) | unified path rule |

## 5. Demonstration scenarios (browser + backend + Supabase)

See `README.md` for the table of all 18 cases; all met their expectations,
and API = honeypage = stored values for every checked attempt
(`results.csv`). Highlights:

| Scenario | Observed | Decision |
|---|---|---|
| A Persistent storage (real fingerprint / isolated) | 100 / 98 | pending_review |
| B Fingerprinting, fresh profile same machine | 67 | approved (below review by design) |
| C Canonical Gmail alias, isolated profiles | 95 | pending_review |
| **D Storage graph C → A → B** | **90** (indirect 90 selected, direct 0) | **pending_review** |
| E Mixed-signal graph | 90 (85.73 + 4.46) | pending_review |
| F Complementary: handle 75, fingerprint 67, both 99, + address 100 | — | approved, approved, review, review |
| G Multiplicity 1 / 3 / 10 | 95 / 100 / 100, bonus 0 / 7.20 / 15 | pending_review |
| H Unrelated 0, household address 45, fuzzy email 40, shared IP 0, IP + fingerprint 71 | — | approved |

Physical vs simulated: one MacBook; "isolated" means fresh Chrome profiles
(own cookies and local storage) on the same machine with FingerprintJS
blocked; the shared IP (H4, H5) required a simulated trusted proxy
(X-Forwarded-For added by interception, backend `TRUSTED_PROXIES` set). No
cross-device experiment was run.

Execution: the first run took ≈ 40 min because each fresh profile waited 60 s
for the system PAC file (`http://wpad/wpad.dat`); fixed in the driver with
`--no-proxy-server` (README, "Execution note").

## 6. Known limitations

- Weights, bias and multiplicity parameters are hand-set; there are no
  labelled data, so neither the scores nor the threshold are calibrated, and
  the experiments are functional checks (n = 1), not detection rates.
- The logistic form assumes the families are complementary: a household
  sharing a computer and an address reaches 96.4 (review); a family member
  with a similar email handle on the same computer reaches 99.
- Same-machine fresh profiles share one fingerprint (66.8): they are linked
  but not sent to review; on a busy machine the fingerprint retrieval tier is
  truncated (reported).
- The graph keeps one path per account at its shortest depth: an account
  already linked directly (e.g. by fingerprint, 66.8) is never re-scored
  through a stronger indirect path (e.g. 90). Scenario D therefore blocks
  FingerprintJS; on one machine without blocking, C and B would be linked
  directly by fingerprint and the 90 path would not be computed.
- Depth is capped at 2; alternative paths are not enumerated.
- Multiplicity saturates quickly when the base is already high (3 and 10
  canonical aliases both give 100; the bonus itself, 7.2 vs 15, shows the
  difference).
- A pending review keeps weight 0.9 until a reviewer changes it.
