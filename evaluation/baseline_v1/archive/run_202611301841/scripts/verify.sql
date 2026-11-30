-- Read-only verification of one end-to-end run.
-- Usage: psql "$DATABASE_URL" -X -q -v run=<RUN_ID> -f verify.sql
-- Identical to the queries executed for the baseline, except that the run ID
-- (originally hard-coded) is now the psql variable :run.
\pset pager off
-- Short label per synthetic account: scenario/account letter.
create temp view acc as
  select id, email, upper(split_part(email,'-',2))||'/'||upper(split_part(email,'-',3)) as label, created_at
  from accounts where email like 'e2e-%-' || :'run' || '@argus.test';

\echo '=== Observations (identifiers per event) ==='
select a.label, o.event_type, o.device_cookie_id, o.local_storage_id
from observations o join acc a on a.id = o.account_id order by a.label, o.created_at;

\echo '=== Redemptions (assessment, linked accounts and reasons resolved to labels) ==='
select a.label, r.status, r.risk_score,
  coalesce((select string_agg(la.label||'['||(select string_agg(s,'+') from jsonb_array_elements_text(l->'matchingSignals') s)||']', ', ' order by la.label)
            from jsonb_array_elements(r.potential_linked_accounts) l join acc la on la.id::text = l->>'accountId'), '-') as linked,
  coalesce((select string_agg((x->>'code')||coalesce(' '||ra.label,'')||coalesce(' ['||(select string_agg(s,'+') from jsonb_array_elements_text(x->'matchingSignals') s)||']',''), '; ')
            from jsonb_array_elements(r.reasons) x left join acc ra on ra.id::text = x->>'matchedAccountId'), '-') as reasons
from redemptions r join acc a on a.id = r.account_id order by a.label, r.created_at;

\echo '=== Integrity: every redemption references its own redeem observation of the same account, with matching identifiers ==='
select count(*) as redemptions,
  count(*) filter (where o.account_id = r.account_id) as same_account,
  count(*) filter (where o.event_type = 'redeem') as redeem_event,
  count(*) filter (where o.device_cookie_id is not null and o.local_storage_id is not null) as both_ids_present,
  (select count(*) from redemptions r2 join observations o2 on o2.id = r2.observation_id where (select count(*) from redemptions r3 where r3.observation_id = o2.id) > 1) as shared_observations
from redemptions r join observations o on o.id = r.observation_id join acc a on a.id = r.account_id;

\echo '=== At most one approved redemption per account and promotion (whole table) ==='
select account_id, promotion_id, count(*) from redemptions where status = 'approved' group by 1,2 having count(*) > 1;

\echo '=== Raw JSONB for scenario C/B (pending) and G (denied) ==='
select a.label, r.status, r.reasons, r.potential_linked_accounts from redemptions r join acc a on a.id = r.account_id
where a.label in ('C/B','G/A') order by a.label, r.created_at;
