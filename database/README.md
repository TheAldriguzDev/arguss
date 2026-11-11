# Database

SQL migrations belong in `migrations/`; apply each once, in order, through the
Supabase plugin. Moving an already-applied file does not require reapplying it.
Filenames match the hosted migration history. Python database access belongs in
`backend/db.py`.

| Table | Stores |
| --- | --- |
| `accounts` | Account IDs, normalized email and verification time |
| `observations` | Account-linked browser/fingerprint identifiers, IP, signals and collection times |
| `claims` | One claim per account/promotion, decision, pending deadline, coupon and redemption |
| `check_results` | Individual check attempts, versions, stage, outcome, evidence and duration |

Relationships: account → observations/claims → check results. A claim's initial
observation must belong to the same account. Missing browser signals are allowed.
Claims start pending; approval requires a decision and coupon, and redemption
requires a timestamp before expiry. Claim updates increment `version` and refresh
`updated_at`. The two-minute check deadline is a default the backend can override.

All four tables have RLS enabled, with access limited to the backend service role.
The pages use Flask; no direct browser access is granted. Account deletion is
restricted while linked history exists. Future API handlers must enforce account
ownership, state transitions and atomic redemption; the schema alone is not that flow.

Run `tests/core_tables.sql` through Supabase to verify relationships, constraints,
versions and permissions. Its fixtures are rolled back, leaving existing data intact.
The earlier `arguss_connection_checks` table remains for the backend's `check-db` command.

Supabase's [RLS-without-policy notice](https://supabase.com/docs/guides/database/database-linter?lint=0008_rls_enabled_no_policy)
is intentional for these backend-only tables. [Unused-index notices](https://supabase.com/docs/guides/database/database-linter?lint=0005_unused_index)
are expected before the detection queries receive traffic.
