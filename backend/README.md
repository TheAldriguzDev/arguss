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
`SUPABASE_URL` and the server-only `SUPABASE_SECRET_KEY`. The existing local
configuration has been moved there. Shell environment variables take precedence.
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
