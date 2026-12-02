# Argus Backend
The argus backend is responsible for:
- Expose all the REST APIs
- Handle authentication and authorization
- Interact with Supabase
- Receive and validate the data coming from the browser
- Retrieve the previous data to analyze
- Request an evaluation to the detection engine
- Save the result and handle the redemption

## Detection engine (browser identifiers + multi-signal graph + email correlation)

`src/detection` is pure Go: no GORM, Fiber, database queries or HTTP. The
redemption handler retrieves the data, the engine returns a deterministic result.

| File             | Responsibility                                              |
|------------------|-------------------------------------------------------------|
| `correlation.go` | Direct correlation: signals and matchers, `FindLinkedAccounts`, `LinkedAccountIDs`, linked account types |
| `address.go`     | `NormalizeAddress`, `CompleteAddress` and fuzzy address matching |
| `graph.go`       | Indirect correlation: bounded BFS `ExploreLinkedAccounts` over browser identifiers and exact canonical emails, limits |
| `email.go`       | Email correlation: `FindEmailLinkedAccounts`, `MergeLinkedAccounts`, email signals |
| `model.go`       | Pairwise correlation model: signal families, family features, weighted logistic score (`correlate`), correlation breakdown |
| `scoring.go`     | Email scores, graph edge and path scores, previous redemption status weights, multiplicity parameters, redemption decision |
| `detector.go`    | Risk assessment: `AssessRedemption`, multiplicity (`scoreRisk`), result and reason types |

```go
FindLinkedAccounts(current models.Observation, history []models.Observation) []LinkedAccount
ExploreLinkedAccounts(current models.Observation, history []models.Observation, email EmailSeed, lookup GraphLookup) ([]LinkedAccount, Exploration, error)
FindEmailLinkedAccounts(currentID uuid.UUID, current email.Features, candidates []EmailCandidate) []LinkedAccount
MergeLinkedAccounts(browser, byEmail []LinkedAccount) []LinkedAccount
LinkedAccountIDs(linked []LinkedAccount) []uuid.UUID
NormalizeAddress(a models.Address) models.Address
AssessRedemption(attempt RedemptionAttempt) Result
```

Email analysis lives in `src/signals/email` (pure: no Fiber, GORM or
database), described under [Email correlation](#email-correlation).

`GraphLookup` is a set of batch functions supplied by the redemption handler
through the DAOs, so the engine never touches the database: observations by
account IDs and by identifiers (observation DAO), canonical emails by account
IDs and accounts by canonical emails (email DAO). The two email functions are
optional: without them only browser identifiers are graph edges. `EmailSeed`
carries the current account's canonical email and the output of
`FindEmailLinkedAccounts`.

**Signals.** Every observation (signup, login, redeem) records:

| Signal             | Source                                                          | Family |
|--------------------|-----------------------------------------------------------------|--------|
| `device_cookie_id` | HttpOnly cookie `argus-device-id`                               | persistent identifiers |
| `local_storage_id` | `X-Argus-Local-ID` header                                       | persistent identifiers |
| `fingerprint_id`   | FingerprintJS visitor ID, same library version only (`X-Argus-Fingerprint`) | device fingerprint |
| `device_hash`      | SHA-256 of ≥ 5 validated device components (see below)         | device fingerprint |
| `shipping_address` | Redeem body; same country, postal code, number, similar street  | shipping address |
| `ip_address`       | Reliable public client address only (supporting, see below)     | network |
| `http_headers`     | Same `User-Agent` and `Accept-Language` (supporting)            | network |

Families and their weights are described under **Promotion abuse** below.

The fingerprint, the IP address and the shipping address are optional: a
missing, invalid or unreliable value is not recorded and never rejects the
request (signup, login and redemption work without them). All of them are
client- or proxy-reported correlation signals, never authenticated device
identifiers. The address is stored as submitted (`address`) and normalized
(`normalized_address`: lowercase, no accents or punctuation, abbreviations
expanded, so "P.zza" and "piazza" match); streets match when their
Levenshtein similarity is at least 0.85. The visitor ID survives deleting
cookies and local storage and new profiles of the same browser.

**Fingerprint validation** (`src/server/handler/browser/fingerprint.go`).
The header (≤ 4,096 bytes, a JSON object) is validated part by part:

| Part | Accepted | Otherwise |
|---|---|---|
| `visitorId` + `version` | 32 lowercase hex characters, and `major.minor.patch` | neither is stored |
| `screenResolution` | `[width, height]`, integers 1–20000 | component dropped |
| `colorDepth` | integer 1–64 | dropped |
| `colorGamut` | `srgb`, `p3`, `rec2020` | dropped |
| `hardwareConcurrency` | integer 1–1024 | dropped |
| `touchSupport` | exactly `{maxTouchPoints: 0–256, touchEvent: bool, touchStart: bool}` | dropped |
| `timezone` | IANA name or `UTC±N` (≤ 64 chars) | dropped |
| `platform` | printable ASCII, ≤ 64 chars, not blank | dropped |
| any other component | — | ignored |

`null`, wrong types and out-of-range values are invalid. Valid components are
stored re-encoded in a canonical form (`fingerprint_components`).

**Device hash requirements.** A hash is computed only when at least
`MinDeviceHashComponents` = **5** of the 7 components are valid, the screen
resolution (the most distinctive one) is among them, and each group is
represented: display (screen resolution, color depth, gamut), hardware
(CPU threads, touch support) and system (timezone, platform). Each component
carries little information (most desktops share color depth 24, no touch,
`MacIntel`/`Win32`), so a hash of one or two of them (e.g. only the timezone)
would link unrelated devices. The hash is the SHA-256 of
`argus-device-hash-v1\n` + the canonical JSON of the components (keys sorted,
so order and formatting never matter). The scheme prefix versions the encoding
and algorithm: any change must bump it, so hashes of different schemes never
match. Hashes from before this scheme (one or more components, no prefix)
never equal a new one.

**Version compatibility.** FingerprintJS only *tries* to keep visitor IDs
stable within a minor version and may change them in any release, so visitor
IDs are compared only when both observations report the **same, known**
version (`5.3.0` = `5.3.0`; `5.3.0` ≠ `5.3.1`). A visitor ID without a valid
version is not stored. Retrieval (`fingerprint_id = ? AND fingerprint_version
= ?`) and the engine's matcher (`sameFingerprint`) apply the same rule. The
device hash is version-independent: it depends only on the validated
component values and the hash scheme, so it can still match across library
versions when the components are reported identically.

**Client IP attribution** (`src/server/handler/browser/network.go`). The
client is the TCP peer. Only when the peer is in `TRUSTED_PROXIES`
(comma-separated IPs/CIDRs, empty by default) is `X-Forwarded-For` read,
from the right, skipping trusted proxies: the first other address is the
client, entries to its left (written by the client) are ignored, and a
malformed entry makes the address unreliable. `X-Forwarded-For` from any other
peer is ignored. The address is stored, and can be evidence, only if it is a
public unicast address: loopback, private, link-local and unspecified
addresses (a local client, an unconfigured proxy, a container network, an
in-memory test request) are stored as NULL. Fiber's `ProxyHeader` is not
used: it returns the leftmost, client-controlled entry. `User-Agent` (≤ 512
bytes) and `Accept-Language` (≤ 256 bytes) are stored when printable ASCII.
IP and headers remain supporting signals: they never link accounts alone.
The local deployment (backend on `localhost:3000`) has no reverse proxy, so
its peer is loopback and no IP is recorded; behind a reverse proxy set
`TRUSTED_PROXIES` to its address, otherwise no IP evidence is collected.

**Account correlation.** An account is *potentially linked* when any of its
observations shares a **linking** signal (all but IP and headers) with the
current observation. Supporting signals are common among unrelated users
(shared networks, popular browsers): they add weight to a linked account but
never link one alone. The current account is excluded, missing values never
match, and signals are aggregated per account: repeated observations never add
strength. Linked accounts are sorted by account ID; signals follow the order
of the table, then the email signals. Indirect links come from the graph below.

**Graph correlation.** Accounts form a graph with two edge families: two
accounts are adjacent when they used the same persistent identifier (device
cookie or local storage ID) **or** have the same exact canonical email. Weaker
email evidence (normalized handle, stem, tokens, numbers, fuzzy similarity,
disposable provider) is never an edge: it stays direct pairwise evidence.
`ExploreLinkedAccounts` runs a bounded breadth-first search starting from the
**current redemption's** browser identifiers (not all historical identifiers
of the account) and the current account's canonical email:

1. Depth 1: `FindLinkedAccounts` on the observations matching the current
   identifiers (direct browser accounts, unchanged), plus the exact canonical
   email matches found by the email retrieval (`correlationType: "email"`,
   `depth: 1`, `path: [current, account]`). An account matching both stays a
   direct browser account; its first edge carries both families.
2. Depth 2: for the depth-1 accounts, load every observation (one batch query)
   and look up their identifiers not looked up yet (one batch query); load
   their canonical emails (one batch query) and look up the new ones (one
   batch query). Each unvisited account found is linked through an
   intermediate account. Paths may mix families in both directions:
   `C -email-> B -browser-> A` and `C -browser-> B -email-> A`.

Visited accounts (the current one included) and looked-up identifiers are sets;
only depth-1 accounts linked by a graph edge are expanded: an account linked
only by the fingerprint, device profile or address is reported but never
expanded (identical machines and households would otherwise connect unrelated
accounts). Identifiers are typed (cookie, local storage, canonical email), so a UUID used
as a cookie never matches the same UUID used as a local storage ID, and the
current account's canonical email is never looked up again. Missing and nil
UUIDs and empty emails are never evidence. An account reachable at depth 1
stays at depth 1 with its direct evidence. Each account appears once, at its
shortest depth; with several parents at that depth, the parent giving the
**strongest path score** is kept, ties going to the smallest account ID, so the
path is deterministic. Output order: depth, then account ID.

| Limit (constant in `graph.go`) | Value | When reached |
|---|---:|---|
| `MaxCorrelationDepth` | 2 | Deeper accounts are not explored (by design, not truncation) |
| `MaxLinkedAccounts` | 100 | No more indirect accounts are added; depth-1 accounts (browser and canonical email) are always all kept |
| `MaxIdentifierLookups` | 100 | Typed identifiers beyond the current ones (cookies, local IDs, canonical emails); browser identifiers are taken first, in a fixed order |
| `MaxGraphQueries` | 4 | At most 2 batch queries per family and level beyond depth 1 (was 2 with the browser family only) |
| `MaxGraphObservations` | 1000 | Rows of each browser batch query (newest first); truncates with `max_graph_observations` |

**Direct candidate retrieval** (`GetMatchingObservations`, one query) is
split into tiers, each with its own row limit (constants in `graph.go`) and
its newest rows kept (ties by observation ID, deterministic). An observation
belongs to its first matching tier, so weak matches can never crowd out the
persistent identifiers:

| Tier | Signals | Limit |
|---|---|---:|
| `identifiers` | device cookie or local storage ID | `MaxIdentifierObservations` = 500 |
| `fingerprint` | visitor ID (same version) or device hash | `MaxFingerprintObservations` = 100 |
| `address` | normalized country + postal code | `MaxAddressObservations` = 100 |

Each tier fetches one extra row: when present, the tier is reported in
`detection.observations.truncated`, the handler logs a warning (direct links
are not exhaustive) and the honeypage shows a note. Truncation is reported
in the response and the log; it is not stored with the redemption.

When a limit truncates the exploration, `Exploration.Truncated`/`TruncatedBy`
are set, the handler logs a warning stating that the linked accounts are not
exhaustive, and the honeypage shows a note. `Exploration` also reports
`canonicalEmailLookups`.

```json
{ "accountId": "B", "correlationType": "email", "depth": 1,
  "matchingSignals": ["canonical_email_match", "email_handle_match", "email_stem_match"],
  "path": ["C", "B"], "emailEvidence": { "score": 95, "…": "…" }, "correlationScore": 95,
  "previousRedemptionStatus": "pending_review", "statusWeight": 0.9, "riskContribution": 86 }
{ "accountId": "A", "correlationType": "indirect", "depth": 2, "matchingSignals": [],
  "path": ["C", "B", "A"],
  "pathEvidence": [
    { "fromAccountId": "C", "toAccountId": "B", "matchingSignals": ["canonical_email_match"], "score": 95 },
    { "fromAccountId": "B", "toAccountId": "A", "matchingSignals": ["device_cookie_id", "local_storage_id"], "score": 100 } ],
  "pathScore": 86, "correlationScore": 86,
  "previousRedemptionStatus": "approved", "statusWeight": 1, "riskContribution": 86 }
```

`matchingSignals` are only the signals shared with the **current** account,
so they are always empty for indirect accounts (or hold only their pairwise
email signals, if any): the evidence of each edge, with its strength, is in
`pathEvidence`. Graph connectivity is not proof that accounts belong to the
same person (shared computers, households, shared mailboxes), nor of abuse.

### Email correlation

Email correlation links accounts independently of their browsers (other
devices, other profiles). It is a separate source of **direct pairwise**
evidence. Only an exact canonical email match is also a graph edge (see
[Graph correlation](#detection-engine-browser-identifiers--multi-signal-graph--email-correlation));
weaker email matches are never expanded.

**Package `src/signals/email`** (`normalization.go`, `extraction.go`,
`disposable.go`, `similarity.go`):

```go
Normalize(address string) string                 // trim, lowercase, Unicode NFC
Split(address string) (local, domain string, err error)
CanonicalEmail(address string) (string, error)
Extract(address string) (Features, error)        // fails only without local part or domain
IsDisposableEmail(address string) bool
IsDisposableDomain(domain string) bool
Compare(a, b Features) Comparison                 // signals + similarity values
Similarity(a, b string) *float64                  // normalized Levenshtein, nil if either is empty
Levenshtein(a, b string) int                      // Unicode characters
NumericCompatible(a, b []string) bool
```

**Canonical email** (matching key only; authentication always uses the
original address, and equal canonical emails never block a signup). Rules apply
to these exact domains only, each documented by its provider:

| Domain | Rule | Source |
|---|---|---|
| `gmail.com` | remove dots, remove `+suffix` | support.google.com/mail/answer/7436150, /mail/answer/12096 |
| `googlemail.com` | Gmail rules, domain becomes `gmail.com` | support.google.com/accounts/answer/16521710 |
| `outlook.com` | remove `+suffix` | support.microsoft.com/office/ccba89cb-141c-4a36-8c56-6d16a8556d2e |
| `proton.me`, `protonmail.com` | remove `+suffix` | proton.me/support/addresses-and-aliases |
| `fastmail.com` | remove `+suffix` | fastmail.help/hc/en-us/articles/360060591053 |
| any other domain | unchanged (lowercase, trimmed) | – |

`hotmail.com`, `live.com`, Yahoo, iCloud and custom domains keep dots and plus
suffixes; `proton.me` and `protonmail.com` stay distinct. A leading `+` or a
local part made only of dots is kept, so the canonical local part is never empty.

**Features** (`email.Features`, stored in `account_email_features`), e.g.
`marco.rossi1969+shop@gmail.com`:

| Feature | Value | Definition |
|---|---|---|
| `canonicalEmail` | `marcorossi1969@gmail.com` | provider aliases removed |
| `domain` | `gmail.com` | canonical domain |
| `handle` | `marco.rossi1969` | local part without the provider's plus suffix, separators kept |
| `normalizedHandle` | `marcorossi1969` | letters and digits only (Unicode-aware) |
| `alphabeticStem` | `marcorossi` | letters only |
| `alphabeticTokens` | `[marco rossi]` | runs of letters, in order (combining marks stay in their token) |
| `numericTokens` | `[1969]` | runs of decimal digits, in order, leading zeros kept |
| `tokenKey` | `marco\|rossi` | sorted tokens joined by `\|` (order-independent) |
| `isDisposable` | `false` | domain or a parent domain in the disposable list |

Empty features are stored as NULL (`normalized_handle`, `alphabetic_stem`,
`token_key`) or `{}` (arrays) and are never matching evidence.

**Disposable domains.** `disposable_domains.txt` is an embedded snapshot of
[disposable-email-domains](https://github.com/disposable-email-domains/disposable-email-domains)
(CC0 1.0), commit `41ba78282d3e9a0b4f27d5d5f2c1d1d59ea82518` (2026-11-30),
10,487 domains, loaded once into a set; no network access. The list contains
registrable domains only and expects subdomains to match them, so the domain
and each parent domain are looked up (`a.mailinator.com` matches
`mailinator.com`; top-level domains never). Disposable use is an account-level
flag: stored and shown, it never links accounts and adds no risk.

**Candidate retrieval** (`emailDAO.GetEmailCandidates`, inside the redemption
transaction). One parameterized query: every account with the same
`canonical_email` (never limited), `UNION ALL` at most
`detection.MaxEmailCandidates` = 50 weaker candidates sharing the
normalized handle, stem or token key, or trigram-similar (`OPERATOR(extensions.%)`
on the GIN-indexed `normalized_handle` and `alphabetic_stem`), ordered by
exact match, `extensions.similarity`, account ID. The threshold (0.5,
`emailDAO.CandidateSimilarityThreshold`) is set with
`set_config('pg_trgm.similarity_threshold', '0.5', true)`: transaction-local,
it never leaks to other pooled connections. Truncation is logged and returned
in the details. The current account and NULL features never match.
`pg_trgm` is installed in the `extensions` schema, hence the qualified operator.

**Pairwise evaluation** (`email.Compare`, application side). Being a candidate
is not a link:

| Signal | Condition |
|---|---|
| `canonical_email_match` | equal canonical emails (never suppressed by length) |
| `email_handle_match` | equal normalized handles |
| `email_stem_match` | equal alphabetic stems |
| `email_token_match` | equal token keys with at least 2 tokens |
| `email_numeric_match` | compatible numbers (identical, or `1969`/`69`; tokens ≥ 2 digits), **only** alongside another handle/stem/token/fuzzy signal |
| `email_handle_similarity` | normalized Levenshtein of the handles ≥ 0.8 and < 1 |
| `email_stem_similarity` | same on the stems |

Every signal except the canonical one requires both addresses to be
distinctive: an alphabetic stem of at least 6 letters (`MinDistinctiveLength`)
and neither stem nor handle in the generic list (`admin`, `info`, `contact`,
`support`, `sales`, `noreply`, …). So `marco@…`, `jd1985@…`, `info2024@…` and
numeric-only handles never produce weak evidence.

**Email score** (the strongest evidence, never a sum; `scoring.go`):

| Email evidence | Score |
|---|---:|
| canonical email | 95 |
| normalized handle | 65 |
| stem + compatible numbers | 60 |
| token key | 50 |
| stem | 45 |
| fuzzy handle/stem similarity s ∈ [0.8, 1) | 30 + round((s − 0.8) / 0.2 × 20) → 30–50 |
| numbers alone, same domain alone, disposable alone | 0 |

Accounts below `EmailCorrelationThreshold` (30) are not linked.

**Merge.** `MergeLinkedAccounts` keeps each account once. An account found by
browser and email keeps its correlation type, depth, path and path evidence;
the email signals are appended to `matchingSignals` (browser signals first) and
`emailEvidence` is attached. Email-only accounts get `correlationType: "email"`:
exact canonical matches are graph nodes (`depth: 1`, `path: [current,
account]`, in the graph order), weaker matches keep `depth: 0` and an empty
`path` (no invented relationship) and follow the graph accounts, sorted by ID.

```json
{ "accountId": "A", "correlationType": "direct", "depth": 1,
  "matchingSignals": ["device_cookie_id", "canonical_email_match", "email_handle_match"],
  "path": ["C", "A"],
  "emailEvidence": { "signals": ["canonical_email_match", "email_handle_match"],
                     "handleSimilarity": 1, "stemSimilarity": 1, "score": 95,
                     "explanation": "Same canonical email address once the provider's aliases (Gmail dots, plus suffixes) are removed." },
  "correlationScore": 95 }
```

**Promotion abuse.** Being linked is not abuse. Each linked account first gets
a **correlation score** (policy `weighted-logistic-v1`, `model.go`). Its
signals are grouped into five families, each with a feature in [0, 1]:

| Family | Feature | Weight |
|---|---|---:|
| persistent identifiers | one of cookie / local storage 0.75, both 1 | 6.5 |
| email | strongest email score / 95 (canonical 1, handle 0.68, …, fuzzy 0.32–0.53) | 6.0 |
| device fingerprint | device hash only 0.4, visitor ID only 0.8, both 1 | 3.5 |
| shipping address | 1 when the addresses match | 2.6 |
| network | 0.5 per signal (IP, headers) | 0.4 |

    z = −3 + Σ weight[k] × feature[k]
    direct = 100 × sigmoid(z) = 100 / (1 + e^−z)     (0 when only network evidence or none)

Indirect accounts also get a **path score**: every edge takes its strongest
traversable evidence (both identifiers 100, canonical email 95, one identifier
80; nothing else strengthens an edge), and

    pathScore = 0.9^(depth − 1) × min(edge scores)

(cookie + local → cookie + local: **90**; canonical email → both identifiers:
**85.5**; canonical email → one identifier: **72**). The correlation score is
max(direct, path), never a sum. Selected values: both identifiers 97.1, one
identifier 86.7, canonical email 95.3, email handle 75.1, visitor ID + device
hash 62.2 (66.8 with identical headers, 71.1 with IP too), address 40.1,
handle + fingerprint + headers 99.2. The weights are hand-set to reproduce
this ordering; they are not trained, and the scores are heuristic
correlation strengths, not calibrated probabilities.

A linked account adds **promotion abuse risk** only through a previous
redemption of the **same** promotion:

    riskContribution = correlationScore × statusWeight

| Previous redemption of the promotion | Status weight |
|---|---:|
| approved | 1.0 |
| pending_review | 0.9 |
| denied | 0 |
| none | 0 |

Per account, approved takes precedence over pending_review (then denied);
several pending attempts count once; each account counts once. Other
promotions are ignored. The current attempt is not stored yet, so it is never
part of its own assessment. A pending review is a **previous suspicious
attempt, not proof of abuse**: only its status is used, never its stored risk
score or reasons, so pending reviews cannot propagate or amplify earlier
scores.

The final risk score is the **strongest single contribution plus a bounded
multiplicity bonus** (`scoreRisk`), kept in full precision and rounded only
at the end:

    baseRisk          = strongest contribution
    effectiveCount    = Σ contribution / 100 over the other accounts with correlation ≥ 80
    multiplicityBonus = min(15, 5 × log2(1 + effectiveCount))
    finalRisk         = min(100, baseRisk + multiplicityBonus)

Examples: one canonical alias approved → 95; three aliases (one approved, two
pending) → 95.3 + 7.2 → 100; ten → 95.3 + 15 (cap) → 100. Clusters linked only
by fingerprint, address or network evidence stay below 80 and add no bonus.
Constants live in `model.go` and `scoring.go`.

Direct examples, against an account with an approved redemption:

| Shared with an account that redeemed                   | Score | Decision |
|--------------------------------------------------------|------:|----------|
| both persistent identifiers                            |    97 | review   |
| one persistent identifier                              |    87 | review   |
| canonical email                                        |    95 | review   |
| fingerprint + device + headers (fresh profile, same machine) |  67 | approve  |
| fingerprint + device + IP + headers                    |    71 | approve  |
| address + headers (same household)                     |    45 | approve  |
| email handle + fingerprint + device + headers          |    99 | review   |

**Decision.** `denied` if the current account already has an approved
redemption of the promotion (policy violation, takes precedence); otherwise
`pending_review` if score ≥ 80; otherwise `approved`. The score, reasons and
linked accounts are always computed and stored, even when denied.

**Result** (always stored; returned only in development, see `POST /api/redeem`).
Arrays are never `null`:

```json
{
  "riskScore": 90,
  "status": "pending_review",
  "reasons": [{
    "code": "email_linked_account_previous_pending_review",
    "description": "An account with a matching or similar email address has a previous attempt to redeem this promotion pending review (a suspicious attempt, not confirmed abuse).",
    "matchedAccountId": "B", "matchingSignals": ["canonical_email_match", "…"], "score": 95,
    "emailEvidence": { "…": "…" },
    "previousRedemptionStatus": "pending_review", "statusWeight": 0.9, "riskContribution": 86
  }, {
    "code": "mixed_signal_linked_account_previous_redemption",
    "description": "An account linked through a mixed-signal path (canonical email and browser identifiers) has already redeemed this promotion.",
    "matchedAccountId": "A", "depth": 2, "path": ["C", "B", "A"],
    "pathEvidence": [ /* as above, with edge scores */ ], "pathScore": 86, "score": 86,
    "previousRedemptionStatus": "approved", "statusWeight": 1, "riskContribution": 86
  }, {
    "code": "multiple_linked_accounts_previous_redemption",
    "description": "Several distinct correlated accounts have redeemed this promotion or have an attempt pending review: …",
    "scoring": { "policy": "weighted-logistic-v1", "baseRisk": 85.73, "baseAccountId": "B", "qualifyingAccounts": 1,
                 "qualifyingAccountIds": ["A"], "effectiveCount": 0.855, "alpha": 5, "maxBonus": 15,
                 "minCorrelation": 80, "multiplicityBonus": 4.46, "finalRisk": 90.19 }
  }],
  "potentialLinkedAccounts": [ /* as above, each with its "correlation" breakdown:
    { "policy", "families": [{ "family", "feature", "weight", "contribution" }], "bias", "z",
      "directScore", "indirectScore", "selected": "direct" | "indirect", "score" } */ ],
  "scoring": { /* as in the multiplicity reason; always present */ }
}
```

Reason codes: `duplicate_redemption` (no account or signals), then, in linked
account order, one reason per linked account with an approved or pending
previous redemption, then `multiple_linked_accounts_previous_redemption`
(with the `scoring` summary) when a multiplicity bonus applies. The code names the evidence family giving the
correlation score and the previous status:

| Family | Approved | Pending review |
|---|---|---|
| direct browser (account, signals) | `linked_account_previous_redemption` | `linked_account_previous_pending_review` |
| indirect, browser-only path (depth, path, path evidence) | `indirectly_linked_account_previous_redemption` | `indirectly_linked_account_previous_pending_review` |
| indirect, mixed-signal path (depth, path, path evidence) | `mixed_signal_linked_account_previous_redemption` | `mixed_signal_linked_account_previous_pending_review` |
| direct score selected and only email evidence (signals, email evidence) | `email_linked_account_previous_redemption` | `email_linked_account_previous_pending_review` |

Linked-account reasons carry the correlation `score`, the
`previousRedemptionStatus`, `statusWeight` and `riskContribution`, and when the
emails match, the `emailEvidence`; an indirect account keeps its depth, path,
path evidence and path score in any case and claims no direct signal. Every
linked account carries its `correlationScore`, `previousRedemptionStatus`
(`approved`, `pending_review`, `denied` or `none`), `statusWeight` and
`riskContribution`. No schema change: everything is in the existing JSONB
columns.

## API

All `/api` routes require `EnableJWT()` (`argus-id` cookie) and
`EnableBrowserIdentification()` (`argus-device-id` cookie and `X-Argus-Local-ID`
header). Errors are `{"error": "…"}`.

### `GET /api/promotions`
`200` with the active promotions, `[]` if none:
`[{"id", "code", "description", "active", "createdAt"}]`.

### `POST /api/redeem`
Body `{"code": "WELCOME20", "address": {"street", "number", "postalCode", "city", "country"}}`.
The address is optional; when present every field is required and `country`
is an ISO 3166-1 alpha-2 code. Fields are checked again after normalization:
a value made only of spaces or punctuation (`"..."`, `" - "`) is empty once
normalized and the request is rejected with `400` before anything is stored. The account and identifiers come from the
middleware, never from the body.

| Status | Meaning                                                        |
|--------|----------------------------------------------------------------|
| `201`  | `{"redemptionId", "code", "status"}`, status is `approved`, `pending_review` or `denied`; plus `detection` in development (below) |
| `400`  | Invalid JSON, missing/blank code (max 64 chars), invalid address, or missing/invalid browser identifiers |
| `401`  | Missing/invalid session, or the session's account no longer exists |
| `404`  | Unknown or inactive promotion code (nothing is stored)          |
| `415`  | Content-Type is not JSON                                       |
| `500`  | Database failure: the transaction is rolled back, nothing is approved |

Every valid attempt (including `denied`) stores a `redeem` observation and a
redemption with its `risk_score`, `reasons`, `potential_linked_accounts` and
`status`.

**Detection details (development only).** When `APP_ENV=development` (the
default, `config.ExposeDetection`), the response also contains the assessment
for the honeypage, with the email of each linked account:

```json
"detection": {
  "riskScore": 100,
  "reasons": [{ "code": "linked_account_previous_redemption", "description": "…",
                "matchedAccountId": "…", "matchingSignals": ["device_cookie_id", "local_storage_id"] }],
  "potentialLinkedAccounts": [{ "accountId": "…", "email": "a@example.com", "correlationType": "direct",
                                "depth": 1, "matchingSignals": ["device_cookie_id", "local_storage_id"], "path": ["…", "…"] }],
  "exploration": { "queries": 3, "identifierLookups": 2, "canonicalEmailLookups": 0, "truncated": false, "elapsedMs": 193.3 },
  "observations": { "rows": 8, "truncated": [], "limits": { "identifiers": 500, "fingerprint": 100, "address": 100 } },
  "email": {
    "features": { "isDisposable": false, "canonicalEmail": "…", "domain": "gmail.com", "handle": "…",
                  "normalizedHandle": "…", "alphabeticStem": "…", "alphabeticTokens": ["…"],
                  "numericTokens": [], "tokenKey": "…" },
    "retrieval": { "featuresMissing": false, "candidates": 1, "linked": 1, "truncated": false,
                   "limit": 50, "elapsedMs": 140.2 }
  }
}
```

`observations` is the direct candidate retrieval (rows and truncated tiers),
`exploration` the cost of the graph exploration and `email` the current
account's email features (with the disposable flag) and the cost of the email
candidate retrieval (development only, not stored; both are logged for every
redemption). An account without stored features (`featuresMissing`) is assessed
with browser evidence only and a warning is logged.

With `APP_ENV=production` the field is omitted: telling a user which
identifiers linked their accounts would show an abuser what to delete, and other
accounts' emails are personal data.

### Transactions and concurrency
The handler (`src/server/handler/service/redeem.go`) runs in one transaction:

1. `SELECT … FOR UPDATE` the promotion by code (reject unknown/inactive).
2. `GetEmailFeaturesByAccountID` for the current account.
3. `GetEmailCandidates` (`set_config` + one query) → `FindEmailLinkedAccounts`
   (its canonical matches seed the graph).
4. Load observations sharing a linking signal → `ExploreLinkedAccounts`
   (depth 1, then at most 4 batch queries for depth 2:
   `GetObservationsByAccountIDs`, `GetObservationsByIdentifiers`,
   `emailDAO.GetCanonicalEmailsByAccountIDs`,
   `emailDAO.GetAccountsByCanonicalEmails`; a query is skipped when there is
   nothing new to look up) → `MergeLinkedAccounts`.
5. `HasApprovedRedemption` for the current account.
6. `GetRedemptionStatusesByAccounts` for the merged linked accounts: one
   batch query returning the distinct (account, status) pairs of the
   promotion (approved, pending_review, denied), replacing
   `GetApprovedRedemptionsByAccounts`.
7. `AssessRedemption`, then insert the observation and the redemption.

Compared with the email correlation version, a redemption issues at most 2
more queries (both at depth 2, inside the lock). Measured against Supabase
(`evaluation/multisignal_graph/`): each batch query costs ≈ 60–70 ms; a
canonical-only first level now costs 3 graph queries (≈ 200 ms) instead of 0.

The row lock serializes attempts on the same promotion; under PostgreSQL's
default READ COMMITTED, every query after the lock sees the redemptions
committed by earlier attempts. Concurrent requests by one account yield one
`approved` and `denied` for the rest; two accounts sharing identifiers yield one
`approved` and one `pending_review`. The `redemptions_single_approval_idx`
unique index remains the last line of defense. The transaction has a 10 s
timeout (attempts may wait for the lock); any error rolls everything back.

## Signup and backfill

`POST /auth/signup` validates the payload, extracts the email features, then
creates the account, its `account_email_features` row and its signup
observation in **one transaction** (`persistSignup`): any failure rolls back
all three. The authentication email is stored unchanged; disposable and
shared canonical emails are accepted.

Accounts created before email correlation are backfilled with the same
`email.Extract`:

```sh
cd be && go run ./cmd/backfill-email-features -dry-run   # report only
cd be && go run ./cmd/backfill-email-features            # upsert, batches of 100 (-batch N)
```

It pages through `accounts` by ID, upserts each batch (`ON CONFLICT
(account_id) DO UPDATE`), reports `processed/upserted/batches/failures`, lists
accounts whose email cannot be analyzed, and is idempotent. It never modifies
`accounts`. `accounts.canonical_email` is no longer used by detection
(`account_email_features.canonical_email` is the source of truth); the column is
kept until it is dropped separately.

## Tests

```sh
cd be && go test ./...
```

- `src/signals/email` and `src/detection`: pure unit tests (no database or
  network): normalization, disposable lookup, extraction, similarity, email
  scoring, merging; `graph_test.go` drives the graph exploration with an
  in-memory `GraphLookup` that counts queries; `multisignal_test.go` adds the
  canonical email edges (both directions, path selection, fuzzy links not
  traversed, cycles, limits, lookup errors, determinism), mixed path scores,
  status weights and precedence, non-amplification of pending reviews, and the
  three-account scenario; `model_test.go` covers the final scoring function
  (family features, sigmoid, documented scores, boundedness and monotonicity
  over every signal combination, missing and network-only evidence,
  fingerprint double counting, complementary evidence, indirect selection,
  multiplicity, its saturation, eligibility, status weighting, deduplication
  and duplicate redemptions).
- `src/database/DAO/email`: persistence, text arrays, upsert, exact and trigram
  candidate retrieval, limit, NULL features, transaction-local threshold.
- `src/server/handler/auth`: signup persistence and rollback (features or
  observation failure). `cmd/backfill-email-features`: idempotency, failures,
  dry run. `src/server/route/redeem_email_test.go`: email evidence persisted
  end to end. `src/server/route/redeem_multisignal_test.go`: mixed-signal
  scenarios over HTTP and Supabase (both directions, pending only, repeated
  attempts, fuzzy intermediary, unrelated), with persisted reasons and path
  evidence. `DAO/redemption` and `DAO/email`: the new batch queries.
- Fingerprint, network and address validation: `src/server/handler/browser`
  (`signals_test.go`: component types and ranges, device hash requirements,
  determinism, versions, malformed payloads; `network_test.go`: trusted
  proxies, spoofed `X-Forwarded-For`, unreliable addresses, header bounds),
  `src/config` (`TRUSTED_PROXIES`), `src/database` (sanitized connection
  errors), `src/detection/validation_test.go` (version compatibility, empty
  normalized addresses, retrieval limits). DB-backed:
  `DAO/observation/signals_test.go` (signal round trip, fingerprint/hash/address
  retrieval, version-consistent retrieval, tier limits, ordering, truncation,
  batch limits) and `src/server/route/redeem_signals_test.go` (persistence on
  signup, login and redemption, fingerprint correlation and versions, shared
  IP behind a trusted proxy, address correlation and rejection).
- DAO and `src/server/route` tests use Supabase (`be/.env`), each inside a
  rolled-back transaction; skipped without `DATABASE_URL`. The two concurrency
  tests commit real transactions on a temporary promotion and delete their own
  records afterwards.

## Schema
The schema is managed on Supabase, not migrated by the code (no AutoMigrate).
The migrations reproduce it on a fresh PostgreSQL 13+ database, in order:

1. `migrations/baseline.sql`: accounts, promotions, observations (browser
   identifiers), redemptions, their constraints, indexes and row-level security.
2. `migrations/email_features.sql`: `pg_trgm` (schema `extensions`) and
   `account_email_features` with its B-tree and trigram indexes.
3. `migrations/signals.sql`: fingerprint, network and address columns of
   `observations` with their indexes (additive and nullable).

All three are idempotent and reconstructed from the live schema
(`evaluation/integration_validation/` documents the comparison).

## Known limitations

Email correlation:
- Common names produce false-positive links (`john.smith@gmail.com` and
  `john.smith@outlook.com`: 65; similar names: fuzzy 30–50); only canonical
  matches reach the review threshold.
- Canonical normalization covers six documented domains; aliases that cannot be
  derived from the address (Outlook aliases, Proton addresses, Yahoo
  disposable addresses, Fastmail subdomains, iCloud Hide My Email) are not
  resolved. Proton also ignores `.`, `_`, `-` in usernames (documented) but
  only plus addressing is applied, as specified.
- The disposable list is a dated snapshot; custom domains evade it.
- Email retrieval adds 3 sequential round trips inside the locked redemption
  transaction; canonical matches are not row-limited.
- A canonical email shared by unrelated people (a family mailbox, a reused
  test address) is a strong graph edge: it can connect their browsers'
  accounts at depth 2 (86 with both identifiers).

Browser and graph correlation:
- Another browser on the same machine shares only the device profile and the
  network: without other evidence it stays below the review threshold.
- Identical machines (same model, OS and browser) may share the visitor ID and
  the device profile; on a shared network they reach the threshold.
- Identifiers and the fingerprint are client-controlled and can be forged or
  shared. The IP address is recorded only from a public peer or behind a
  configured trusted proxy (`TRUSTED_PROXIES`).
- Graph exploration starts from the current redemption's identifiers only: an
  account redeeming from a new browser is not connected to its own other
  browsers' accounts (it finds nothing until another account shares this browser).
- Depth is capped at 2; longer chains are not detected.
- Graph connectivity is not identity: shared or public computers create
  indirect links between unrelated people. Since `weighted-logistic-v1` a
  browser-only path with both identifiers on both edges scores 90 and is sent
  to review (it scored a fixed 50 before).
- An account found at depth 1 keeps its direct score even when a stronger
  indirect path exists (e.g. a fresh profile linked by fingerprint, 66.8, is
  never re-scored through a 90 storage path): BFS keeps the shortest depth
  and one path per account.
- The pairwise model treats families as complementary: a household sharing a
  computer and an address reaches 96.4 (review); same-machine fresh profiles
  share one fingerprint (66.8, approved).
- A pending review counts (0.9) even if a reviewer later finds it legitimate,
  until its status is changed; denied attempts count 0.
- The graph queries (up to 4) run inside the redemption transaction, while
  the promotion row is locked (≈ 60–70 ms each against Supabase), so they
  lengthen the serialized section.
- The promotion lock serializes all redemptions of a promotion; fine for a
  prototype, a bottleneck at high volume.
- `GetMatchingObservations` and the graph batch queries are row-limited
  (newest first): a widely shared signal (a common device profile or postal
  code) can push older matches out; this is reported, not exhaustive.
- Scores, weights, bias and multiplicity parameters are hand-set heuristics,
  not trained or calibrated.
