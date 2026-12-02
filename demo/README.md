# Argus — Live demo

Three independent scripts drive a **headed** Chrome through the real
frontend, backend and Supabase database: signup, login state, logout and
redemption happen through the actual pages. Scores and decisions are the
backend's own: nothing is mocked. The terminal says what happens next and
waits for **Enter** at each presentation checkpoint.

| Script | Shows | Expected |
|---|---|---|
| `01_persistent_storage.mjs` | Device cookie + local storage ID survive logout | **Pending review, 98** |
| `02_email_correlation.mjs` | Gmail alias, same canonical email, isolated browser | **Pending review, 95** |
| `03_fingerprint_correlation.mjs` | Same device fingerprint, different identifiers and emails | **Approved, 67** (below 80 by design) |

## Requirements

- Node.js ≥ 22 (built-in `fetch` and `WebSocket`; no `npm install`, no dependencies).
- Google Chrome in `/Applications` (or set `CHROME_PATH`).
- `psql` (the scripts create each run's promotion through `demo/safe_psql.mjs`,
  which reads `DATABASE_URL` from `be/.env` and never prints it).
- `be/.env` with `APP_ENV=development` (detection details are returned only in development mode).

## Start the servers (two terminals)

```sh
cd be && PORT=3000 go run .        # backend on http://localhost:3000 (be/.env says 8080: override it)
python3 fe/server.py               # frontend on http://localhost:5173
```

## Run the demo (third terminal, repository root)

```sh
node demo/01_persistent_storage.mjs
node demo/02_email_correlation.mjs
node demo/03_fingerprint_correlation.mjs
```

Each run uses a unique run ID: its own promotion (`DEMO01-<run>`, …, created
at start, deactivated at the end) and new random accounts. Scripts can be run
any number of times without resetting the database.

## Presentation checkpoints

| Script | ⏸ 1 | ⏸ 2 | ⏸ 3 | ⏸ 4 |
|---|---|---|---|---|
| 01 | A approved | Terminal: cookie and local ID **unchanged** across logout; B **pending review 98** | Evidence open: *Device cookie + Local storage* chips, correlation model, *Persistent identifiers* section | Enter closes the browser |
| 02 | A approved (`ab.cd@gmail.com`) | Second window; terminal: identifiers **different**, B (`abcd+promo@gmail.com`) **pending review 95**, canonical email | Evidence open: *Canonical email* chip, email evidence, *Email analysis* section | Enter closes the browsers |
| 03 | A approved | Second window; terminal: identifiers **different**, visitor ID **same**, B **approved 67** | Evidence open: *Browser fingerprint + Device profile* chips, correlation model (z = 0.7), *Browser fingerprint components* section | Enter closes the browsers |

Automated time is about 13–16 s per script (measured): the three scenarios fit in
about two minutes including the explanations.

## Signal isolation (per scenario)

| | Persistent identifiers | Fingerprint (FingerprintJS) | Email | Address / IP |
|---|---|---|---|---|
| 01 | shared (same browser) | **blocked** (CDN request fails) | random, unrelated | none / not stored on localhost |
| 02 | different (fresh profile each) | **blocked** in both | canonical Gmail alias | none / not stored |
| 03 | different (fresh profile each) | **enabled** in both | random, unrelated | none / not stored |

"User agent and language" (network) matches in every same-machine pair: it is
weak supporting evidence and never links accounts on its own.

Fresh profiles on the same machine share the fingerprint, so scenario 03
also lists the scenario-03 accounts of **earlier runs**. They never redeemed
this run's promotion: their contribution is 0, the score stays 67, and the
terminal counts them separately. Each run adds two such accounts: reset after
rehearsing (below).

## Reset after rehearsal

```sh
node demo/safe_psql.mjs -f demo/reset_demo.sql
```

Deletes only what the demo scripts created (accounts `Demo / Synthetic-<run>`
with their observations, email features and redemptions, and the `DEMO*`
promotions) in one transaction, and prints the remaining counts. Expected on
the cleaned database: 13 accounts, 27 observations, 1 promotion (WELCOME20),
14 redemptions.

## Troubleshooting

| Symptom | Fix |
|---|---|
| `timeout … browser identification` or `Unable to reach the server` | Backend not running on **:3000**: start it with `PORT=3000 go run .` |
| `the backend returned no detection details` | Set `APP_ENV=development` in `be/.env`, restart the backend |
| `timeout … load /signup` | Frontend not running: `python3 fe/server.py` |
| `Chrome did not start` | Close other Chrome windows started by the demo; check `CHROME_PATH` |
| First page takes 60 s | Proxy auto-configuration: the scripts already pass `--no-proxy-server`; do not remove it |
| `timeout … FingerprintJS collection` (03) | jsDelivr unreachable (no internet / blocked network): use a hotspot |
| `safe_psql failed` | Check the internet connection and `DATABASE_URL` in `be/.env` |
| Stray promotion in the list | Harmless; the next run deactivates earlier `DEMO*` promotions |

On error the browser stays open for inspection; Enter closes it. Ctrl+C also
closes the browsers and deactivates the promotion.

Optional: `DEMO_SCREENSHOTS=<dir> node demo/0X_….mjs` saves a screenshot at
every checkpoint (backup slides).
