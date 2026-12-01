-- Read-only export of one run of e2e_multisignal.mjs, as one JSON document:
-- the run's accounts (last name Synthetic-<run>) with their email features,
-- observations and redemptions (full stored assessment).
-- Usage: node safe_psql.mjs -q -At -v run=<RUN> -f export_results.sql > db-<RUN>.json
select json_build_object(
  'run', :'run',
  'accounts', (
    select coalesce(json_agg(json_build_object(
      'id', a.id, 'email', a.email, 'createdAt', a.created_at,
      'features', (select row_to_json(f) from account_email_features f where f.account_id = a.id),
      'observations', (select coalesce(json_agg(json_build_object('id', o.id, 'eventType', o.event_type,
          'deviceCookieId', o.device_cookie_id, 'localStorageId', o.local_storage_id) order by o.created_at), '[]')
        from observations o where o.account_id = a.id),
      'redemptions', (select coalesce(json_agg(json_build_object('id', r.id, 'status', r.status, 'riskScore', r.risk_score,
          'reasons', r.reasons, 'potentialLinkedAccounts', r.potential_linked_accounts, 'observationId', r.observation_id,
          'createdAt', r.created_at) order by r.created_at), '[]')
        from redemptions r where r.account_id = a.id)
    ) order by a.created_at), '[]')
    from accounts a where a.last_name = 'Synthetic-' || :'run'
  )
);
