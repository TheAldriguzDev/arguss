-- Fingerprint, network and shipping address signals (branch `fingerprinting`).
-- Additive and nullable: the code on `v2` keeps working on the migrated schema.
ALTER TABLE observations
  ADD COLUMN IF NOT EXISTS fingerprint_id         text,
  ADD COLUMN IF NOT EXISTS fingerprint_version    text,
  ADD COLUMN IF NOT EXISTS fingerprint_components jsonb,
  ADD COLUMN IF NOT EXISTS device_hash            text,
  ADD COLUMN IF NOT EXISTS ip_address             text,
  ADD COLUMN IF NOT EXISTS user_agent             text,
  ADD COLUMN IF NOT EXISTS accept_language        text,
  ADD COLUMN IF NOT EXISTS address                jsonb,
  ADD COLUMN IF NOT EXISTS normalized_address     jsonb;

-- Lookups of GetMatchingObservations (IP and headers are never searched).
CREATE INDEX IF NOT EXISTS observations_fingerprint_id_idx ON observations (fingerprint_id);
CREATE INDEX IF NOT EXISTS observations_device_hash_idx ON observations (device_hash);
CREATE INDEX IF NOT EXISTS observations_postal_code_idx
  ON observations ((normalized_address->>'country'), (normalized_address->>'postalCode'));
