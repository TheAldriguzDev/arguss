-- Read-only export of one run's redemptions (promotions FS-<run>-*), with the
-- stored assessment: status, risk score, reason codes, the multiplicity
-- scoring summary (when a bonus applied) and, for the linked accounts created
-- by the same run only, the stored correlation breakdown. Linked accounts of
-- earlier runs (same machine fingerprint) are counted, not exported.
-- Usage: node safe_psql.mjs -q -At -v run=<RUN> -f export_results.sql > db-<RUN>.json
with run_accounts as (
  select id, email from accounts where last_name = 'Synthetic-' || :'run'
), run_redemptions as (
  select r.*, p.code as promotion, a.email
  from redemptions r join promotions p on p.id = r.promotion_id join run_accounts a on a.id = r.account_id
  where p.code like 'FS-' || :'run' || '-%'
)
select json_build_object(
  'run', :'run',
  'redemptions', (select coalesce(json_agg(json_build_object(
      'promotion', r.promotion, 'email', r.email, 'status', r.status, 'riskScore', r.risk_score, 'createdAt', r.created_at,
      'reasonCodes', (select coalesce(json_agg(x->>'code'), '[]') from jsonb_array_elements(r.reasons) x),
      'scoring', (select x->'scoring' from jsonb_array_elements(r.reasons) x where x ? 'scoring' limit 1),
      'linkedTotal', jsonb_array_length(r.potential_linked_accounts),
      'linked', (select coalesce(json_agg(json_build_object(
          'email', a.email, 'correlationType', l->>'correlationType', 'matchingSignals', l->'matchingSignals',
          'correlationScore', l->'correlationScore', 'correlation', l->'correlation',
          'previousRedemptionStatus', l->>'previousRedemptionStatus', 'riskContribution', l->'riskContribution')), '[]')
        from jsonb_array_elements(r.potential_linked_accounts) l join run_accounts a on a.id = (l->>'accountId')::uuid)
    ) order by r.created_at), '[]') from run_redemptions r)
);
