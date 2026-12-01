# Email-based account correlation: technical report

Implementation of email normalization, disposable email detection, feature
extraction, fuzzy candidate retrieval and email-based correlation in Argus
(branch `v2`, on top of `f04af19`, uncommitted). The full design
documentation is in [`be/README.md`](../../be/README.md#email-correlation). The
experiments are in [`README.md`](README.md).

## 1. Files

**Created**

| File | Purpose |
|---|---|
| `be/src/signals/email/normalization.go` | `Normalize`, `Split`, `CanonicalEmail`, provider rules |
| `be/src/signals/email/extraction.go` | `Features`, `Extract`, tokenization |
| `be/src/signals/email/disposable.go` | embedded dataset, `IsDisposableEmail`, `IsDisposableDomain` |
| `be/src/signals/email/similarity.go` | signals, thresholds, `Compare`, `Similarity`, `Levenshtein`, `NumericCompatible` |
| `be/src/signals/email/disposable_domains.txt` | dataset snapshot (10,487 domains) |
| `be/src/signals/email/*_test.go` | 4 unit test files |
| `be/src/database/DAO/email/email.go`, `email_test.go` | DAO and integration tests |
| `be/src/detection/email.go`, `email_test.go` | email correlation and merge in the engine |
| `be/src/server/handler/auth/signup_test.go` | signup persistence and rollback |
| `be/src/server/route/redeem_email_test.go` | end-to-end persistence of email evidence |
| `be/cmd/backfill-email-features/main.go`, `main_test.go` | backfill command |
| `evaluation/email_correlation/**` | report, scripts, results, screenshots |

**Modified**

| File | Change |
|---|---|
| `be/src/database/models/account_email_feature.go` | (your model) comments; `TextArray.Value` stores a nil slice as `{}` (the columns are NOT NULL) |
| `be/src/detection/correlation.go` | `LinkedAccount.EmailEvidence`, `LinkedAccount.CorrelationScore`, docs |
| `be/src/detection/scoring.go` | email score constants, `browserScore` counts only browser signals, `emailScore`, `fuzzyEmailScore` |
| `be/src/detection/detector.go` | `ReasonEmailLinkedAccountRedemption`; `Reason.Score`, `Reason.EmailEvidence`; correlation scores set in `AssessRedemption` |
| `be/src/server/handler/auth/signup.go` | feature extraction; `persistSignup` (account → features → observation, one transaction) |
| `be/src/server/handler/service/redeem.go` | email retrieval, merge, `EmailDetails`, logging |
| `be/src/detection/detector_test.go`, `graph_test.go`, `be/src/server/route/redeem_test.go` | expectations include the new `correlationScore` / `score` fields (no behavior change) |
| `fe/src/honey.html`, `js/pages/honey.js`, `style.css` | evidence families, strength, Email analysis panel, email reasons |
| `be/README.md`, `be/src/detection/detection.md`, `fe/README.md` | documentation |

Not changed: the database schema (no migration, no AutoMigrate), the
`accounts.canonical_email` column, the graph algorithm and its limits,
`go.mod` (`golang.org/x/text`, used for NFC, was already a dependency; it is
still marked `// indirect`, as gorm and pgx already were), and the V1 and graph
reports.

## 2. Public API

```go
// package email (be/src/signals/email)
func Normalize(address string) string
func Split(address string) (local, domain string, err error)
func CanonicalEmail(address string) (string, error)
func Extract(address string) (Features, error)
func IsDisposableEmail(address string) bool
func IsDisposableDomain(domain string) bool
func Compare(a, b Features) Comparison
func (c Comparison) Has(signal string) bool
func Similarity(a, b string) *float64
func Levenshtein(a, b string) int
func NumericCompatible(a, b []string) bool
var ErrInvalidEmail error
const MinDistinctiveLength = 6; MinNumericTokenLength = 2; FuzzySimilarityThreshold = 0.8

// package emailDAO (be/src/database/DAO/email)
func FromFeatures(accountID uuid.UUID, f email.Features) *models.AccountEmailFeature
func ToFeatures(m models.AccountEmailFeature) email.Features
func CreateEmailFeatures(tx *gorm.DB, features *models.AccountEmailFeature) error
func GetEmailFeaturesByAccountID(tx *gorm.DB, accountID uuid.UUID) (*models.AccountEmailFeature, error)
func UpsertEmailFeatures(tx *gorm.DB, features []models.AccountEmailFeature) error
func GetEmailCandidates(tx *gorm.DB, current *models.AccountEmailFeature, limit int) ([]models.AccountEmailFeature, bool, error)
const CandidateSimilarityThreshold = 0.5

// package detection
func FindEmailLinkedAccounts(currentID uuid.UUID, current email.Features, candidates []EmailCandidate) []LinkedAccount
func MergeLinkedAccounts(browser, byEmail []LinkedAccount) []LinkedAccount
type EmailCandidate struct { AccountID uuid.UUID; Features email.Features }
type EmailEvidence struct { Signals []Signal; HandleSimilarity, StemSimilarity *float64; Score int; Explanation string }
const CorrelationEmail CorrelationType = "email"
const MaxEmailCandidates = 50
const CanonicalEmailScore = 95, EmailHandleScore = 65, EmailStemNumericScore = 60, EmailTokenScore = 50,
      EmailStemScore = 45, FuzzyEmailMinScore = 30, FuzzyEmailMaxScore = 50, EmailCorrelationThreshold = 30
```

## 3. Normalization rules and sources

Each rule was checked against the provider's own help pages (2026-11-30):

| Domain | Rule | Evidence |
|---|---|---|
| gmail.com | drop dots and `+suffix` | support.google.com/mail/answer/7436150 ("Dots don't matter in Gmail addresses"); /mail/answer/12096 (`janedoe+school@gmail.com`) |
| googlemail.com | Gmail rules, domain `gmail.com` | support.google.com/accounts/answer/16521710 ("essentially the same") |
| outlook.com | drop `+suffix` | support.microsoft.com/office/ccba89cb-141c-4a36-8c56-6d16a8556d2e |
| proton.me, protonmail.com | drop `+suffix` | proton.me/support/addresses-and-aliases |
| fastmail.com | drop `+suffix` | fastmail.help/hc/en-us/articles/360060591053 |

Deliberately not applied:

- **Outlook dots and hotmail/live/outlook equivalence**: Microsoft documents
  neither.
- **proton.me = protonmail.com**: not documented.
- **Proton separator transparency** (`.`, `_`, `-`): documented at
  proton.me/support/change-username, but not in the specification's table.
- **Yahoo**: hyphen addresses use a user-chosen base name, and Yahoo does not
  document plus addressing.
- **iCloud plus addressing**: not documented by Apple.
- **Fastmail subdomain addressing**: cannot be recognized from the address.

## 4. Disposable dataset

| Item | Value |
|---|---|
| Source | `disposable_email_blocklist.conf` from disposable-email-domains/disposable-email-domains |
| License | CC0 1.0 Universal |
| Version | commit `41ba78282d3e9a0b4f27d5d5f2c1d1d59ea82518` (2026-11-30T09:32:57Z), retrieved 2026-11-30 |
| Size | 10,487 domains, SHA-256 `50f6ae4e…71418d` (full hash in `disposable.go`) |
| Loading | `//go:embed`, parsed once into `map[string]bool`; no network access at runtime |
| Matching | lowercase, trim, drop a trailing dot; look up the domain, then each parent domain (the dataset lists registrable domains and expects subdomains to match them, per its README), never a single label |

## 5. Feature extraction

`Extract`:

1. Apply `Normalize`: trim, lowercase, Unicode NFC.
2. Split at the last `@`.
3. Remove the provider's plus suffix to get the **handle**. Separators are kept
   (a leading `+` is kept).
4. Scan the handle rune by rune into maximal runs of letters (Unicode letters
   and combining marks) or decimal digits. Any other character is a separator.
5. Build the features from those runs:
   - **alphabetic tokens**: the letter runs;
   - **numeric tokens**: the digit runs, with leading zeros kept;
   - **normalized handle**: all runs concatenated;
   - **alphabetic stem**: the letter runs concatenated;
   - **token key**: the sorted letter tokens joined by `|`.
6. Take the canonical email from the handle, with Gmail dots removed for
   Gmail/Googlemail; the domain is the canonical domain.

`Extract` fails only without a local part or domain. Validator-accepted
addresses always pass. Empty features are NULL in the database.

## 6. Database integration and backfill

- **Schema verified.** `account_email_features` matches your DDL and has the 7
  indexes (B-tree on canonical/handle/stem/token key, GIN `gin_trgm_ops` on
  handle and stem). RLS is enabled with no policies; the `postgres` role
  bypasses RLS. `pg_trgm` 1.6 is in schema `extensions`, and the connection's
  `search_path` is `"$user", public, extensions`. Operators and functions are
  still qualified (`OPERATOR(extensions.%)`, `extensions.similarity`).
- **Text arrays.** The existing `TextArray` (pgtype text codec) round-trips
  commas, quotes, backslashes, braces, the literal `NULL` and Unicode (DAO
  test). Nil is stored as `{}`.
- **Signup.** Inside the existing transaction: account → features →
  observation. A rollback was verified for a failing feature insert (invalid
  UTF-8) and a failing observation (check constraint).
- **Backfill on Supabase.** Dry run 91/0 failures, then run 1 upserted 91 and
  run 2 upserted 91. The content hash was identical across runs (idempotent),
  and 0 accounts are left without features. No account, observation or
  redemption was modified or deleted.

## 7. Candidate retrieval query

The query runs in the redemption transaction, preceded by
`SELECT set_config('pg_trgm.similarity_threshold', '0.5', true)`.
Transaction-local scope was verified: it is `0.5` inside the transaction and
the default `0.3` afterwards, on several pooled connections. Conditions for
missing features are omitted; with no handle, stem or token key, only the first
part runs.

```sql
(SELECT * FROM public.account_email_features WHERE canonical_email = $canonical AND account_id <> $id)
UNION ALL
(SELECT * FROM public.account_email_features
 WHERE account_id <> $id AND canonical_email <> $canonical
   AND (normalized_handle = $h OR normalized_handle OPERATOR(extensions.%) $h
        OR alphabetic_stem = $s OR alphabetic_stem OPERATOR(extensions.%) $s
        OR token_key = $k)
 ORDER BY (COALESCE(normalized_handle = $h, false) OR COALESCE(alphabetic_stem = $s, false)
           OR COALESCE(token_key = $k, false)) DESC,
          GREATEST(COALESCE(extensions.similarity(normalized_handle, $h), 0),
                   COALESCE(extensions.similarity(alphabetic_stem, $s), 0)) DESC,
          account_id
 LIMIT 51)   -- MaxEmailCandidates + 1, the extra row only flags truncation
```

**EXPLAIN** (254 rows): the canonical part uses the B-tree index. The weaker
part uses a sequential scan by default. With sequential scans disabled, it
becomes a `BitmapOr` over all five indexes, including both GIN trigram
indexes.

## 8. Similarity and scoring

- **Similarity.** 1 − Levenshtein / max(len), on runes, rounded to 3 decimals.
  It is nil (no evidence) when either string is empty.
- **Signals and distinctiveness.** See the table in `be/README.md`.
  Handle/stem/token/fuzzy evidence needs ≥ 6 stem letters on both sides and no
  generic stem or handle. Numbers count only alongside other evidence.
- **Email score.** The strongest applicable evidence: 95 / 65 / 60 / 50 / 45,
  or fuzzy 30 + round((s − 0.8) / 0.2 × 20). The correlation threshold is 30.
- **Account score.** max(browser, email); browser scoring is unchanged
  (100 / 80 / 50).
- **Risk score.** Unchanged: the max over linked accounts with an approved
  redemption of the same promotion.
- **Decision.** Unchanged: denied on duplicate, pending_review at ≥ 80,
  otherwise approved.
- **Design change during the work.** At first, a handle match only required
  some letters in the handle. Then `e2eab2026…` vs `e2eac2026…` (stem of 4
  letters) produced a fuzzy match carried mostly by digits. Requiring a
  6-letter stem for every non-canonical signal follows the rule "never
  correlate on numbers alone", and it lets the V1 driver run unchanged.

## 9. Detection integration

Redemption order:

1. Promotion lock.
2. Current account's features.
3. Browser correlation with the graph (unchanged).
4. Email candidates, then `FindEmailLinkedAccounts`.
5. `MergeLinkedAccounts`: one entry per account, with graph path and path
   evidence preserved.
6. Approved redemptions of the merged accounts.
7. `AssessRedemption`.
8. Persist.

The engine stays pure: the email package is imported, the database is not.
Email links are never graph edges. Email-only accounts have type `email`,
depth 0 and an empty path. The reason code names the strongest family. The
disposable flag is an account-level value in the development details only; it
is not a reason and not a link.

## 10. Test results

**Executed:**

| Suite | Result |
|---|---|
| `go test -count=1 ./...` (Supabase from `be/.env`) | **all packages ok**: 97 top-level tests, 283 including subtests, 0 failed, 0 skipped (`raw/go-test-all.txt`) |
| Pure unit tests (`src/signals/email`, `src/detection`) | pass, no database or network |
| DAO integration (`DAO/email`) | persistence, text arrays, upsert idempotency, exact retrieval, trigram retrieval (with a 0.5-threshold check), limit and truncation, NULL features, threshold not leaking: pass |
| Signup (`handler/auth`), backfill (`cmd/…`), route (`redeem_email_test.go`) | rollback, idempotency, email evidence persistence: pass |
| `gofmt -l .`, `go vet ./...` | clean |
| E2E email run `202612010355` (Chrome + frontend + backend + Supabase) | **33/33** attempts pass |
| Regression V1 `202612010352` / graph `202612010353` | **12/12**, **10/10**, identical to the original reports, no email evidence |

**Not executed:**

- No load or concurrency test of email retrieval (the existing concurrency
  route tests pass).
- No controlled A/B latency measurement, so the email overhead is bounded but
  not isolated.
- No test on a large table, so the EXPLAIN index plan is shown only with
  `enable_seqscan = off`.
- No frontend unit tests (none exist); the honeypage was verified through the
  E2E DOM reads and the screenshots.

## 11. End-to-end and performance summary

- **Scenarios.**
  - A–D canonical → 95, pending_review.
  - E handle → 65; F stem + numbers → 60; G tokens → 50; H fuzzy → 45: all
    approved and correlated.
  - I, K: no link (K retrieved 5 candidates and linked none).
  - J disposable: flagged, 0.
  - L: linked, 0.
  - M: browser + email on one account → 100.
  - N: browser and email on different accounts → 65.
  - O: indirect + email on one account → 65.
  - P: false-positive common-name link → 39, approved.
  - Q: duplicate → denied.
- **Performance.** Email retrieval took 170 ms mean (2 round trips, timed),
  plus 1 untimed features lookup. The query itself runs in about 2 ms in
  PostgreSQL. End-to-end redemption took 1031 ms mean in this session, versus
  566 ms in the earlier graph report; the latency variance across sessions
  prevents an exact attribution.

## 12. Known limitations

- Common-name false positives (handle 65, fuzzy 30–50).
- Six-domain canonical rules; unresolvable aliases.
- Dated disposable snapshot.
- 3 extra round trips inside the locked transaction.
- Unbounded canonical matches.
- n = 1 synthetic scenarios.

The `README.md` limitations section has the details.

## 13. Remaining synthetic data

163 synthetic accounts, 321 observations and 145 redemptions were added
across 8 runs (table counts 91 / 179 / 78 → 254 / 500 / 223). All have email features. They are identifiable by
`last_name = 'Synthetic-<run>'` (email runs) or the `e2e-%` / `gr-%`
`@argus.test` prefixes (regression). Nothing was deleted. The breakdown is in
`README.md`.
