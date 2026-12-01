-- Read-only integrity checks of one run of e2e_email.mjs.
-- Usage: psql "$DATABASE_URL" -X -q -v run=<RUN> -f verify.sql
\pset pager off
\echo '== accounts of the run, with stored email features'
select count(*) as accounts,
       count(f.account_id) as with_features,
       count(*) filter (where f.is_disposable) as disposable
from accounts a left join account_email_features f on f.account_id = a.id
where a.last_name = 'Synthetic-' || :'run';

\echo '== redemptions referencing their own redeem observation (both identifiers set)'
select count(*) as redemptions,
       count(*) filter (where o.account_id = r.account_id and o.event_type = 'redeem'
                        and o.device_cookie_id is not null and o.local_storage_id is not null) as ok
from redemptions r join accounts a on a.id = r.account_id join observations o on o.id = r.observation_id
where a.last_name = 'Synthetic-' || :'run';

\echo '== linked account entries by correlation type (and invariants)'
with linked as (
  select r.id as redemption_id, r.account_id, e
  from redemptions r join accounts a on a.id = r.account_id,
       jsonb_array_elements(r.potential_linked_accounts) e
  where a.last_name = 'Synthetic-' || :'run'
)
select e->>'correlationType' as type, count(*) as entries,
       count(*) filter (where e ? 'emailEvidence') as with_email_evidence,
       count(*) filter (where (e->>'correlationScore')::int >= greatest(coalesce((e->'emailEvidence'->>'score')::int, 0), 0)) as score_ge_email,
       count(*) filter (where e->>'correlationType' = 'email' and (e->>'depth')::int = 0 and jsonb_array_length(e->'path') = 0
                        and (e->>'correlationScore')::int = (e->'emailEvidence'->>'score')::int) as email_invariants_ok,
       count(*) filter (where e->>'correlationType' <> 'email' and jsonb_array_length(e->'path') = (e->>'depth')::int + 1) as path_invariants_ok,
       count(*) filter (where (e->>'accountId')::uuid = account_id) as self_links
from linked group by 1 order by 1;

\echo '== duplicate linked accounts within one redemption (must be 0)'
select count(*) as duplicates from (
  select r.id, e->>'accountId'
  from redemptions r join accounts a on a.id = r.account_id, jsonb_array_elements(r.potential_linked_accounts) e
  where a.last_name = 'Synthetic-' || :'run'
  group by 1, 2 having count(*) > 1) d;

\echo '== reason codes stored by the run'
select x->>'code' as code, count(*) as n, count(*) filter (where x ? 'emailEvidence') as with_email_evidence
from redemptions r join accounts a on a.id = r.account_id, jsonb_array_elements(r.reasons) x
where a.last_name = 'Synthetic-' || :'run' group by 1 order by 1;

\echo '== accounts sharing a canonical email inside the run'
select f.canonical_email, count(*) as accounts
from account_email_features f join accounts a on a.id = f.account_id
where a.last_name = 'Synthetic-' || :'run' group by 1 having count(*) > 1 order by 1;

\echo '== accounts with more than one approved redemption of a promotion (whole table, must be 0)'
select count(*) as violations from (
  select account_id, promotion_id from redemptions where status = 'approved' group by 1, 2 having count(*) > 1) v;

\echo '== trigram threshold of this session (set_config is transaction-local: default expected)'
select current_setting('pg_trgm.similarity_threshold', true) as similarity_threshold;
