-- Read-only export of one run (accounts with last name Synthetic-<run>):
-- accounts, every observation with its signals, and redemptions with their
-- promotion code and stored assessment, as one JSON document.
-- Usage: node safe_psql.mjs -q -At -v run=<RUN> -f export_results.sql > db-<RUN>.json
with run_accounts as (
  select id, email, created_at from accounts where last_name = 'Synthetic-' || :'run'
)
select json_build_object(
  'run', :'run',
  'accounts', (select coalesce(json_agg(json_build_object('id', id, 'email', email) order by created_at), '[]') from run_accounts),
  'observations', (select coalesce(json_agg(json_build_object(
      'id', o.id, 'accountId', o.account_id, 'eventType', o.event_type, 'createdAt', o.created_at,
      'deviceCookieId', o.device_cookie_id, 'localStorageId', o.local_storage_id,
      'fingerprintId', o.fingerprint_id, 'fingerprintVersion', o.fingerprint_version,
      'fingerprintComponents', o.fingerprint_components, 'deviceHash', o.device_hash,
      'ipAddress', o.ip_address, 'userAgent', o.user_agent, 'acceptLanguage', o.accept_language,
      'address', o.address, 'normalizedAddress', o.normalized_address) order by o.created_at, o.id), '[]')
    from observations o join run_accounts a on a.id = o.account_id),
  'redemptions', (select coalesce(json_agg(json_build_object(
      'id', r.id, 'accountId', r.account_id, 'promotion', p.code, 'observationId', r.observation_id,
      'status', r.status, 'riskScore', r.risk_score, 'reasons', r.reasons,
      'potentialLinkedAccounts', r.potential_linked_accounts, 'createdAt', r.created_at) order by r.created_at), '[]')
    from redemptions r join run_accounts a on a.id = r.account_id join promotions p on p.id = r.promotion_id)
);
