-- Read-only verification of one end-to-end run.
-- Usage: psql "$DATABASE_URL" -X -q -v run=<RUN_ID> -f verify.sql
-- All queries are SELECTs (plus a session-local temp view): nothing is modified.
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

\echo '=== Only V1 signals: distinct matchingSignals stored in this run (expected: device_cookie_id, local_storage_id) ==='
select distinct s as signal, src from (
  select s, 'potential_linked_accounts' as src from redemptions r join acc a on a.id = r.account_id,
    jsonb_array_elements(r.potential_linked_accounts) l, jsonb_array_elements_text(l->'matchingSignals') s
  union all
  select s, 'reasons' from redemptions r join acc a on a.id = r.account_id,
    jsonb_array_elements(r.reasons) x, jsonb_array_elements_text(coalesce(x->'matchingSignals','[]'::jsonb)) s) t
order by 1, 2;

\echo '=== Only V1 signals: identifier columns of the observations table (expected: device_cookie_id, local_storage_id) ==='
select column_name, data_type from information_schema.columns
where table_schema = 'public' and table_name = 'observations' order by ordinal_position;

\echo '=== Distinct reason codes stored in this run ==='
select distinct x->>'code' as code from redemptions r join acc a on a.id = r.account_id, jsonb_array_elements(r.reasons) x order by 1;

\echo '=== Raw JSONB of the flagged attempts (C/B, D/B, E/B pending; G/A second attempt denied) ==='
select a.label, r.status, r.risk_score, r.reasons, r.potential_linked_accounts from redemptions r join acc a on a.id = r.account_id
where r.status <> 'approved' order by a.label, r.created_at;
