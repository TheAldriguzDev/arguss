# Arguss

Prototype for detecting multi-account and promotion abuse.

| Directory | Responsibility |
| --- | --- |
| `backend/` | Flask application, database access, dependencies, local configuration and Python tests |
| `database/` | SQL migrations, schema notes and database tests |
| `docs/` | Shared [system design](../docs/system_design.md) and detection research |
| `notes/` | Local working notes; ignored by Git |

Frontend pages live in `fe/`; see the [frontend setup](../fe/README.md).

## Run the backend

Run these commands from the repository root with Python 3.11+:

```sh
python3 -m venv .venv
.venv/bin/python -m pip install -r backend/requirements.txt
```

For a fresh checkout, copy `backend/.env.example` to `backend/.env` and fill in
`SUPABASE_URL` and the server-only `SUPABASE_SECRET_KEY`. Set `ARGUS_PROMOTION_CODE` to an existing promotion code (the migration seeds
`WELCOME20`). Address-only customer requests use this server-selected promotion.
Set `COOKIE_SECURE=true` when deployed over HTTPS. Shell environment variables take precedence.
The `.env` file and local `.venv/` are ignored by Git.

```sh
.venv/bin/python -m backend.app
```

`http://127.0.0.1:5000/health` checks app startup, not database access.

## Verify

```sh
.venv/bin/python -m unittest discover -s backend/tests -v
.venv/bin/python -m flask --app backend.app:create_app check-db
```

`check-db` inserts, reads and removes only its own temporary verification row.
Database migrations and schema tests are documented in [database/README.md](../database/README.md).
Keep backend secrets out of the frontend.

## Customer frontend integration

The frontend keeps only signup, login, and address-only coupon requests. Vite
proxies `/api` to Flask on port 5000 with the original Host header, preserving
session cookies and the existing Origin check. See [INTEGRATION.md](../INTEGRATION.md)
for both servers and [API_CONTRACTS.md](../API_CONTRACTS.md) for actual JSON shapes.
Older API clients may still submit `couponCode`; the customer form does not.
Existing admin endpoints and database logic remain available without admin UI.
