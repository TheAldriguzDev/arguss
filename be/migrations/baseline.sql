-- Baseline schema of Argus: accounts, promotions, observations (browser
-- identifiers only; signals.sql adds the fingerprint, network and address
-- columns) and redemptions. Reconstructed from the live Supabase schema
-- (evaluation/integration_validation/raw/schema-inspection.txt) so that a
-- fresh database can be reproduced. Idempotent: running it on the live
-- database changes nothing.
--
-- Order: baseline.sql, email_features.sql, signals.sql.
-- gen_random_uuid() is built into PostgreSQL 13+.

CREATE TABLE IF NOT EXISTS accounts (
  id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
  email              text        NOT NULL UNIQUE,
  email_verified_at  timestamptz,
  created_at         timestamptz NOT NULL DEFAULT now(),
  first_name         text        NOT NULL DEFAULT '',
  last_name          text        NOT NULL DEFAULT '',
  middle_names       text        NOT NULL DEFAULT '',
  password_hash      text        NOT NULL,
  role               text        NOT NULL DEFAULT 'customer',
  status             text        NOT NULL DEFAULT 'active',
  phone_number       text,
  -- Legacy columns, present on Supabase and unused by the code
  -- (account_email_features.canonical_email is the source of truth).
  canonical_email    text,
  password_reuse_tag text,
  CONSTRAINT accounts_normalized_email CHECK (email = lower(btrim(email)) AND email <> ''),
  CONSTRAINT accounts_role_check CHECK (role IN ('customer', 'admin')),
  CONSTRAINT accounts_status_check CHECK (status IN ('active', 'suspended'))
);
CREATE INDEX IF NOT EXISTS accounts_canonical_email_idx ON accounts (canonical_email);
CREATE INDEX IF NOT EXISTS accounts_password_reuse_tag_idx ON accounts (password_reuse_tag);

CREATE TABLE IF NOT EXISTS promotions (
  id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
  code        text        NOT NULL UNIQUE,
  description text        NOT NULL DEFAULT '',
  active      boolean     NOT NULL DEFAULT true,
  created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS observations (
  id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id       uuid        NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  event_type       text        NOT NULL,
  device_cookie_id uuid,
  local_storage_id uuid,
  created_at       timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT observations_event_type_check CHECK (event_type IN ('signup', 'login', 'redeem'))
);
-- Graph exploration and direct retrieval by browser identifier.
CREATE INDEX IF NOT EXISTS observations_account_id_idx ON observations (account_id);
CREATE INDEX IF NOT EXISTS observations_device_cookie_id_idx ON observations (device_cookie_id);
CREATE INDEX IF NOT EXISTS observations_local_storage_id_idx ON observations (local_storage_id);

CREATE TABLE IF NOT EXISTS redemptions (
  id                        uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
  account_id                uuid        NOT NULL REFERENCES accounts (id),
  promotion_id              uuid        NOT NULL REFERENCES promotions (id),
  observation_id            uuid        NOT NULL UNIQUE REFERENCES observations (id),
  risk_score                integer     NOT NULL,
  reasons                   jsonb       NOT NULL DEFAULT '[]'::jsonb,
  status                    text        NOT NULL,
  created_at                timestamptz NOT NULL DEFAULT now(),
  potential_linked_accounts jsonb       NOT NULL DEFAULT '[]'::jsonb,
  CONSTRAINT redemptions_risk_score_check CHECK (risk_score >= 0 AND risk_score <= 100),
  CONSTRAINT redemptions_status_check CHECK (status IN ('approved', 'pending_review', 'denied'))
);
CREATE INDEX IF NOT EXISTS redemptions_account_id_idx ON redemptions (account_id);
CREATE INDEX IF NOT EXISTS redemptions_promotion_id_idx ON redemptions (promotion_id);
-- At most one approved redemption per account and promotion (last line of
-- defence behind the promotion row lock).
CREATE UNIQUE INDEX IF NOT EXISTS redemptions_single_approval_idx
  ON redemptions (account_id, promotion_id) WHERE status = 'approved';

-- Supabase exposes the public schema through its Data API: row-level
-- security without policies denies that access. The backend connects as the
-- table owner and is not affected.
ALTER TABLE accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE promotions ENABLE ROW LEVEL SECURITY;
ALTER TABLE observations ENABLE ROW LEVEL SECURITY;
ALTER TABLE redemptions ENABLE ROW LEVEL SECURITY;
