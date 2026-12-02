# Argus — Final scoring function (demo validation)

Runs (2026-12-02, UTC): **`202612021629`** (cases A–H3, default backend) and
**`202612021720`** (H4, H5, backend behind a simulated trusted proxy). Real
frontend, real backend, headless Chrome 158, Supabase. Scoring policy
`weighted-logistic-v1`. The formulas, parameters and test results are in
[`TECHNICAL_REPORT.md`](TECHNICAL_REPORT.md).

> **One physical device.** Every profile ran on the same MacBook, so all fresh
> Chrome profiles report the same FingerprintJS visitor ID and device hash.
> Cases that isolate another mechanism (persistent storage, email, graph,
> multiplicity, household, fuzzy email, shared IP) **block the FingerprintJS
> CDN** by request interception. "Other devices" are only isolated profiles:
> no physical cross-device experiment was run. n = 1 per case, hand-designed:
> these are functional checks, not detection rates.

## Results

Each case redeems its own synthetic promotion (`FS-<run>-<case>`, deactivated
afterwards). Checked attempt = the last redemption of the case.

| Case | Setup | Evidence of the checked attempt | Score | Decision | Expected |
|---|---|---|---:|---|---|
| **A** Persistent storage | A2 signs up in A1's browser after logout (real fingerprint) | A1: cookie + local + visitor ID + hash + headers, z = 7.2 | **100** | pending_review | ✅ |
| **A-iso** same, CDN blocked | persistent identifiers only | A1: cookie + local + headers, z = 3.7 | **98** | pending_review | ✅ |
| **B** Fingerprinting | B2 in a fresh profile, same machine | B1: visitor ID + hash + headers, z = 0.7 (no persistent ID) | **67** | approved (below review, by design) | ✅ |
| **C** Email aliasing | two isolated profiles, `abcd.efghij@gmail.com` vs `abcdefghij+promo@gmail.com` | C1: canonical email (95.26) | **95** | pending_review | ✅ |
| **D** Storage graph | A on env1 and env2; B (env1) redeems; C (env2) redeems | C→A direct (cookie + local, 97.6, no redemption); **C→A→B indirect, 0.9 × min(100, 100) = 90**, selected over direct 0 | **90** | pending_review | ✅ |
| **E** Mixed-signal graph | A redeems; B (A's browser, Gmail alias of C) pending; C isolated | B: canonical 95.26 × 0.9 = 85.73 (base); A: C→B→A 0.9 × min(95, 100) = 85.5, qualifies; bonus 5·log2(1.855) = 4.46 | **90** | pending_review | ✅ |
| **Fa** Complementary: handle only | `x69@gmail.com` / `x69@outlook.com`, CDN blocked | email handle (65 → feature 0.68) | **75** | approved | ✅ |
| **Fb** fingerprint only | fresh profiles, unrelated emails | visitor ID + hash + headers | **67** | approved | ✅ |
| **Fc** handle + fingerprint | both of the above | z = −3 + 4.11 + 3.5 + 0.2 = 4.81 | **99** | pending_review | ✅ |
| **Fd** + shared address | + same address | z = 7.41 | **100** | pending_review | ✅ |
| **G1** Multiplicity, 1 account | Gmail aliases from isolated profiles | base 95.26, no other account | **95** | pending_review | ✅ |
| **G3** 3 accounts | R1 approved, R2–R3 pending (sent to review by R1) | 95.26 + 5·log2(1 + 1.715) = 95.26 + **7.20**, cap | **100** | pending_review | ✅ |
| **G10** 10 accounts | R1 approved, R2–R10 pending | 95.26 + min(15, 5·log2(8.716) = 15.6) = 95.26 + **15**, cap | **100** | pending_review | ✅ |
| **H1** Unrelated accounts | fresh profiles, unrelated emails | not linked (headers alone never link) | **0** | approved | ✅ |
| **H2** Shared address (household) | same address, CDN blocked | address + headers, z = −0.2 | **45** | approved | ✅ |
| **H3** Weak email | `<stem>@gmail.com` / `<stem>x@outlook.com` (fuzzy) | fuzzy similarity (email score 40 → 39.9) | **40** | approved | ✅ |
| **H4** Shared IP only | trusted proxy **simulated**, same X-Forwarded-For | not linked (network evidence alone) | **0** | approved | ✅ |
| **H5** Shared IP + same-machine fingerprint | trusted proxy **simulated** | visitor ID + hash + IP + headers, z = 0.9 | **71** | approved | ✅ |

- **18/18 cases met every expectation** (status, score, signals, correlation,
  selected path, multiplicity bonus and qualifying accounts, absent accounts).
- For every checked attempt: API score = honeypage score = stored
  `risk_score`, and API status = stored status (`results.csv`).
- Multiplicity: risk 95 → 100 → 100 and bonus 0 → 7.20 → 15.00 (capped) for 1,
  3 and 10 previously redeemed accounts: non-decreasing and bounded.
- Fingerprint-only evidence (B, Fb, H5) stays below review by design; the
  same evidence with an email handle (Fc) reaches review.

## Execution note: the 60 s Chrome stall

The first run took about 40 minutes. Diagnosis (2026-12-02): every fresh
Chrome profile waited exactly 60 s on its first HTTP request (a `data:` URL
loaded in 1 s), because macOS has automatic proxy configuration enabled
(`http://wpad/wpad.dat`) and Chrome tried to fetch the PAC file. It was not an
Argus or driver hang: each case took ~64 s per browser launched (G10, 11
browsers: 704 s). The driver now launches Chrome with `--no-proxy-server`
(H4 + H5 then took 21 s in total). Results of the first run are unaffected
(only timing). **For the live demo:** an existing Chrome profile has already
resolved the proxy; a fresh profile or another browser may show the same
60 s delay on its first page unless automatic proxy configuration is turned
off in System Settings → Network, or Chrome is started with
`--no-proxy-server`.

## Reproduce

```sh
cd be && go build -o /tmp/argus-be . && (/tmp/argus-be 2>&1 | node ../evaluation/final_scoring/scripts/redact_log.mjs > /tmp/backend.log &)
python3 fe/server.py &
S=evaluation/final_scoring/scripts
node $S/e2e_final_scoring.mjs /tmp/fs                      # A-H3, prints the run ID
# H4, H5: restart the backend with TRUSTED_PROXIES=127.0.0.1/32,::1/128
node $S/e2e_final_scoring.mjs /tmp/fs-proxy "" --proxy
node $S/safe_psql.mjs -q -At -v run=<RUN> -f $S/export_results.sql > /tmp/fs/db-<RUN>.json
node $S/build_results_csv.mjs /tmp/fs/results-<RUN>.json /tmp/fs/db-<RUN>.json \
  /tmp/fs-proxy/results-<RUN2>-proxy.json /tmp/fs-proxy/db-<RUN2>.json > results.csv
cd be && go test -count=1 ./... && gofmt -l . && go vet ./...
```

`node $S/e2e_final_scoring.mjs /tmp/fs D` runs a single case (prefix match).

## Files

```text
final_scoring/
├── README.md, TECHNICAL_REPORT.md
├── results.csv          one row per case (checked attempt): API / UI / DB scores, scoring, named linked accounts
├── screenshots/         <case>-<account>.png, the honeypage result of each checked attempt (height capped at 2600 px)
├── raw/                 driver output (e2e-results-*.json), driver log, DB exports (run accounts only),
│                        backend logs (redacted), go test output
└── scripts/             e2e_final_scoring.mjs, export_results.sql, build_results_csv.mjs,
                         safe_psql.mjs, redact_log.mjs (copied from integration_validation)
```
