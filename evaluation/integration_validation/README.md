# Argus — Fingerprinting integration: fixes and validation

Reported runs (2026-12-01, UTC): **`202612012211`** (scenarios A–M, default
backend), **`202612012218`** (scenario I behind a simulated trusted proxy) and
**`202612012219`** (scenario I, default backend, rerun only to regenerate its
screenshots, see [Preliminary runs](#preliminary-runs)). Real frontend, real
backend, headless Chrome 158 (and Brave 1.99, Chromium 157, for C), Supabase. The regression
reran the four earlier drivers twice (fingerprinting blocked, then enabled):
see [Regression](#regression).

The full write-up (problems, decisions, database, tests, limitations) is in
[`TECHNICAL_REPORT.md`](TECHNICAL_REPORT.md). This README summarizes the
experiments.

> **One physical device.** Every browser profile ran on the same MacBook. Two
> fresh Chrome profiles of this machine report the **same** visitor ID and
> device hash: "different devices" (D, I2) are **simulated** with CDP
> emulation, and tampered, slow or missing libraries (E–H, J, K) with CDP
> request interception. Nothing here measures cross-device stability or
> production detection accuracy. n = 1 per scenario, hand-designed.

## Summary

Each scenario redeems its own synthetic promotion (`IV-<run>-<S>`, created for
the scenario and deactivated afterwards), so accounts of other scenarios —
all sharing this machine's fingerprint — are correlated but add no risk.
Weights are unchanged: cookie 80, local storage 80, visitor ID 50, address 40,
device hash 30, IP 15, headers 10 (sum capped at 100).

| Scenario | Kind | Checked attempt: evidence | Expected → observed | Result |
|---|---|---|---|---|
| **A** Same browser | real | A2 → A1: cookie + local + visitor ID + hash + headers; A1's 3 observations (signup, redeem, login) and A2's 2 share one visitor ID and one hash | 100 → **100**, pending_review | ✅ |
| **B** Cookie and local storage deleted | real | B2 → B1: visitor ID 50 + hash 30 + headers 10 | 90 → **90**, pending_review | ✅ |
| **C** Chrome vs Brave, same device | real, 2 browsers | visitor IDs differ; Brave reported screen 1680×1050 vs Chrome's 800×600 → hashes differ; not linked | exploratory → **0**, approved | recorded |
| **D** Other devices | **simulated** | D2 (Windows touch laptop) and D3 (only timezone changed): other visitor ID and hash; D1 not linked | 0 → **0**, approved (both) | ✅ |
| **E** CDN unavailable | real, CDN blocked | E2 sends no fingerprint; E1 still linked by cookie + local + headers | 100 → **100**, pending_review | ✅ |
| **F** Invalid / incomplete fingerprint | **simulated** library | F1/F2: same 3 components, no hash stored (the previous code would have hashed them identically: derived from the code, not executed); F3: F0's real visitor ID with version `5.3` and mistyped components, nothing stored | 0 → **0**, approved (F2, F3) | ✅ |
| **G** Incompatible versions | real 4.6.2 + **simulated** 5.4.0 | G2 (real FingerprintJS 4.6.2): other visitor ID, **same hash**; G3 (G1's visitor ID as 5.4.0): visitor ID not compared, hash 30 + headers 10 | 40 → **40**, approved (G2, G3) | ✅ |
| **H** Slow CDN (20 s) | real, CDN delayed | signup sent **1,856 ms** after submit, promotions **2,048 ms** after navigation, without fingerprint; redemption works | 0 → **0**, approved | ✅ |
| **I** Shared IP, no proxy | spoofed `X-Forwarded-For` | IP never stored (loopback peer, header ignored); I2 (simulated device) not linked; I3 → I1: 90 | 90 → **90** | ✅ |
| **I** Shared IP, trusted proxy | proxy **simulated** | IP `198.51.100.23` stored for all; I2 shares only the IP → **not linked**; I3 → I1: 50+30+15+10 → 100 | 100 → **100** | ✅ |
| **J** Matching addresses | real, fingerprint blocked | J2 ("C.so Buenos Aires", "20 124", "Milan", "it") and J3 (typo "Aries") → J1: address 40 + headers 10 | 50 → **50**, approved (both) | ✅ |
| **K** Unrelated addresses | real, fingerprint blocked | K2 (same postal code, other street/number), K3 (other city): no link | 0 → **0**, approved (both) | ✅ |
| **L** Invalid address | real | street `". , ;"` and number `"  "`, then number `"-"`: **400**, "Redemption failed", nothing stored; valid address afterwards: approved | 400, 400, 0 → **same** | ✅ |
| **M** Retrieval limits | real | after 105 logins of M1, M2 (fresh profile) is retrieved through the **truncated** fingerprint tier (newest 100 rows) → M1: 90; M3 (M1's browser) → identifier tier, 100; truncation in API, log and honeypage note | 90 / 100 → **90 / 100** | ✅ |

- **13/13 scenarios executed, 37 attempts** (34 in `202612012211`, 3 in
  `202612012218`). **12/12 checked scenarios (21/21 checked attempts)** met every expectation
  (`check()` in the driver: status, score, signals of named accounts,
  absent accounts and signals, truncation, rejected attempts, timing).
  For every attempt, API = Supabase = honeypage (score and status).
- The checks are functional: they show that each rule behaves as specified
  on synthetic data. They are **not** detection rates.

### Collected signals (this machine)

Headless Chrome 158 reported `screenResolution [800,600]`, colorDepth 24,
`srgb`, 12 threads, `America/Chicago`, `MacIntel`, no touch: all 7 components
valid, so every real observation stored a visitor ID (`0f687c4c…`, 5.3.0) and
a device hash (`38528015…`). Brave reported a different screen resolution
(1680×1050 here; 900×1440 and 4 threads in a preliminary run: Brave varies
these values across sessions), hence another visitor ID and hash.

### Unexpected results and false positives

- **Fresh profiles of one machine are one "device".** Every fresh Chrome
  profile here is linked to every other at 90 (visitor ID + hash + headers):
  with a shared promotion, two different people using this machine would be
  sent to review. That is the designed same-device behaviour, but it is
  indistinguishable from a false positive on shared or identical machines. It
  also changes most regression scores (below).
- **The fingerprint tier saturates on a busy device.** This machine's
  visitor ID had ~300 observations by the end of the reported run (EXPLAIN: 298 index entries), so the fingerprint
  tier hit its 100-row limit in 21/37 attempts. Truncation was reported each
  time; the scenario's own (newest) accounts were always retrieved, older
  same-machine accounts were not. Real but different devices are unaffected.
- **Device hash is not stable across browsers** (C), nor across a timezone
  change (D3): it is an exact hash, by design (no fuzzy matching yet).
- **Bug found by this experiment and fixed:** a preliminary run of M showed
  0 linked accounts with a truncated fingerprint tier. The tier query was
  `(visitor) OR (hash) AND NOT (identifiers)`: SQL precedence applied the
  exclusion to the hash branch only, so the current browser's own rows filled
  the fingerprint tier. Fixed by parenthesizing the disjunction; the DAO test
  now also covers a strong row matching by visitor ID (verified to fail on the
  old query). The reported runs use the fixed build.

## Database verification

`scripts/verify.sql` → `raw/supabase-verification-<run>.txt` (read-only):

| Check (run `202612012211`) | Result |
|---|---|
| Redemptions referencing their own redeem observation | 32 / 32 |
| Stored visitor IDs with a valid 32-hex ID and `major.minor.patch` version; versions without ID | 156 / 156; 0 |
| Device hashes meeting the requirements (≥ 5 components, screen resolution, every group) | 152 / 152 (4 observations kept components without a hash: F1, F2) |
| Stored component keys | only the 7 supported ones |
| IP addresses stored (default backend) | 0 / 170 (all NULL); proxy run: 6 / 6 = `198.51.100.23` |
| Stored addresses complete after normalization | 7 / 7 |
| Fingerprint links with a same-version observation of the linked account | 173 / 173 (proxy run 14 / 14) |
| Same visitor ID with another version: linked by `fingerprint_id` | 0 of 243 pairs (proxy run 0 / 12) |
| `risk_score` = highest contribution; self links; duplicate links | 32 / 32; 0; 0 |
| Linked entries with only supporting signals (IP, headers) | 0 |
| Rejected attempts (L) storing a redemption or observation | 0 |
| Run promotions deactivated after the run | 13 / 13 |

`raw/explain-retrieval.txt`: the tiered query for M3 (209 rows) uses the
cookie, local storage, fingerprint and device hash indexes and executes in
**1.0 ms** on the server.

## Latency and query count

- Direct retrieval is still **one** query (two tiers here, three with an
  address); graph queries are unchanged (0–3 per attempt in this run).
- Redemption API latency was 0.8–2.9 s per attempt (median 1.5 s, CDP timestamps). Supabase
  round trips were slow during the session: 100 single-row observation
  inserts were logged at ≥ 200 ms (mean 348 ms), and the tiered retrieval at
  ≥ 200 ms in 23 of 32 redemptions (mean 396 ms, max 689 ms) against a 1 ms
  server execution, i.e. network and transfer of up to ~200 rows with JSONB.
  No controlled comparison was made, so **no latency overhead is claimed**.
- Frontend: with a reachable CDN, requests waited 1–300 ms for the fingerprint;
  with a 20 s CDN, signup waited 1,856 ms and the promotions request was sent
  2,048 ms after navigation (2 s timeout).

## Regression

Full tables in [`TECHNICAL_REPORT.md`](TECHNICAL_REPORT.md#13-regression-testing);
outputs in `regression/`. The four earlier drivers (V1, graph, email,
multi-signal: 76 attempts) were rerun twice against the fixed backend:

| Pass | Decision or score changes vs the last pre-integration reruns | Attribution |
|---|---|---|
| FingerprintJS blocked (driver copies, one Chrome flag) | **0 decisions**; 2 scores (V1 single identifier 80 → 90) | `http_headers` +10 (Giovanni's weighting); 19 signal-only changes; 0 unexplained |
| FingerprintJS enabled (original drivers) | **72/76** (53 approved → pending_review, 3 denied → pending_review, 16 other pending scores) | all `fingerprint_id` + `device_hash` links between fresh profiles of one machine redeeming the shared `WELCOME20`; 0 unexplained |

No unexpected regression was found. The enabled pass shows the
same-device false-positive pattern described above, not a code error.

## Data and security

- Synthetic accounts only (first name `Integration`, last name
  `Synthetic-<run>`, random `@example.com` addresses), random password per
  run never stored; synthetic promotions `IV-<run>-<S>` deactivated after use.
  Nothing was deleted: `raw/db-counts-pre-run.txt` →
  `raw/db-counts-post-run.txt`.
- IP addresses are documentation addresses (198.51.100.0/24) or NULL.
- Database access only through `scripts/safe_psql.mjs` (connection through
  `PG*` variables, redacted output); backend logs through
  `scripts/redact_log.mjs`; Go connection errors are sanitized by
  `database.SanitizeError`. Every saved file was scanned for credentials (see
  the technical report).

## Preliminary runs

| Run | What | Outcome | Why not reported |
|---|---|---|---|
| `202612012153` | A | backend `context deadline exceeded` on signup (transient Supabase latency) | failed; results not kept |
| `202612012154`–`57` | A, C F G H I, G, B D E J K L M | harness debugging: 4.6.2 `dist/fp.esm.js` cannot load in a browser (bare `tslib` import; switched to jsDelivr `+esm`), promotions timer, launch retry; **M exposed the SQL precedence bug** | superseded (`raw/preliminary_runs/`) |
| `202612012217` | I (proxy) | as expected | its screenshots overwrote the default run's I screenshots (same names); rerun as `202612012218` (proxy, `-proxy` suffix) and `202612012219` (default, provides `screenshots/I-*-1.png`) |

## Reproduce

```sh
cd be && go build -o /tmp/argus-be . && (/tmp/argus-be 2>&1 | node ../evaluation/integration_validation/scripts/redact_log.mjs > /tmp/backend.log &)
python3 fe/server.py &
S=evaluation/integration_validation/scripts
node $S/e2e_integration.mjs /tmp/iv ABCDEFGHIJKLM                     # prints the run ID
# scenario I behind a trusted proxy: restart the backend with TRUSTED_PROXIES=127.0.0.1/32,::1/128
node $S/e2e_integration.mjs /tmp/iv-proxy I --proxy
node $S/safe_psql.mjs -q -At -v run=<RUN> -f $S/export_results.sql > /tmp/iv/db-<RUN>.json
node $S/safe_psql.mjs -q -v run=<RUN> -f $S/verify.sql
node $S/build_results_csv.mjs /tmp/iv/results-<RUN>.json /tmp/iv/db-<RUN>.json /tmp/iv-proxy/results-<RUN2>-proxy.json /tmp/iv-proxy/db-<RUN2>.json > results.csv
node $S/safe_psql.mjs -q -v observation=<OBSERVATION_ID> -f $S/explain.sql
node $S/safe_psql.mjs -q -f $S/schema_inspect.sql; node $S/safe_psql.mjs -q -f $S/data_profile.sql
cd be && go test -count=1 ./... && gofmt -l . && go vet ./...
```

## Files

```text
integration_validation/
├── README.md, TECHNICAL_REPORT.md
├── results.csv                one row per attempt (runs 202612012211 and 202612012218)
├── screenshots/               <S>-<ACCOUNT>-<N>.png, I-*-proxy.png (proxy run)
├── raw/                       driver output, DB exports, verifications, schema inspection,
│                              migration check, EXPLAIN, backend logs (redacted), go test output
├── regression/                fingerprint-blocked and fingerprint-enabled reruns of the earlier drivers
└── scripts/
    ├── e2e_integration.mjs, build_results_csv.mjs, export_results.sql, verify.sql, explain.sql
    ├── schema_inspect.sql, data_profile.sql, safe_psql.mjs, redact_log.mjs
    ├── classify_regression.mjs, check_ui_signals.mjs
    └── regression/            copies of the four earlier drivers with FingerprintJS blocked
```
