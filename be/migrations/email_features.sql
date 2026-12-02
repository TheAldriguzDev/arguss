-- Email correlation features, one row per account (emailDAO). Reconstructed
-- from the live Supabase schema; idempotent. Requires baseline.sql.
--
-- pg_trgm provides similarity() and gin_trgm_ops for the fuzzy handle and
-- stem retrieval. On Supabase extensions live in the "extensions" schema,
-- which the email DAO references explicitly.
CREATE SCHEMA IF NOT EXISTS extensions;
CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA extensions;

CREATE TABLE IF NOT EXISTS account_email_features (
  account_id        uuid        PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
  is_disposable     boolean     NOT NULL DEFAULT false,
  canonical_email   text        NOT NULL,
  domain            text        NOT NULL,
  handle            text        NOT NULL,
  normalized_handle text,
  alphabetic_stem   text,
  alphabetic_tokens text[]      NOT NULL DEFAULT '{}',
  numeric_tokens    text[]      NOT NULL DEFAULT '{}',
  token_key         text,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now()
);
-- Exact retrieval (canonical email, handle, stem, token key) and graph edges.
CREATE INDEX IF NOT EXISTS account_email_canonical_idx ON account_email_features (canonical_email);
CREATE INDEX IF NOT EXISTS account_email_handle_idx ON account_email_features (normalized_handle);
CREATE INDEX IF NOT EXISTS account_email_stem_idx ON account_email_features (alphabetic_stem);
CREATE INDEX IF NOT EXISTS account_email_token_key_idx ON account_email_features (token_key);
-- Fuzzy retrieval (pg_trgm similarity).
CREATE INDEX IF NOT EXISTS account_email_handle_trgm_idx
  ON account_email_features USING gin (normalized_handle extensions.gin_trgm_ops);
CREATE INDEX IF NOT EXISTS account_email_stem_trgm_idx
  ON account_email_features USING gin (alphabetic_stem extensions.gin_trgm_ops);

ALTER TABLE account_email_features ENABLE ROW LEVEL SECURITY;
