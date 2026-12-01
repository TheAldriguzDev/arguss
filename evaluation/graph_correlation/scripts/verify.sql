-- Read-only verification of one graph correlation run.
-- Usage: psql "$DATABASE_URL" -X -q -v run=<RUN_ID> -f verify.sql
-- All queries are SELECTs (plus session-local temp views): nothing is modified.
\pset pager off
create temp view acc as
  select id, upper(split_part(email,'-',2))||'/'||upper(split_part(email,'-',3)) as label
  from accounts where email like 'graph-%-' || :'run' || '@argus.test';

\echo '=== Observations: identifiers per account and event (shortened) ==='
select a.label, o.event_type, left(o.device_cookie_id::text, 8) as cookie, left(o.local_storage_id::text, 8) as local
from observations o join acc a on a.id = o.account_id order by a.label, o.created_at;

\echo '=== Redemptions: status, score, linked accounts (type, depth, path) and reason codes ==='
select a.label, r.status, r.risk_score,
  coalesce((select string_agg(la.label||' '||(l->>'correlationType')||' d'||(l->>'depth')||' path '||
              (select string_agg(coalesce(pa.label,'?'), ' > ' order by n) from jsonb_array_elements_text(l->'path') with ordinality p(v,n) left join acc pa on pa.id::text = p.v),
              '; ' order by (l->>'depth')::int, la.label)
            from jsonb_array_elements(r.potential_linked_accounts) l join acc la on la.id::text = l->>'accountId'), '-') as linked,
  coalesce((select string_agg((x->>'code')||coalesce(' '||ra.label,''), '; ')
            from jsonb_array_elements(r.reasons) x left join acc ra on ra.id::text = x->>'matchedAccountId'), '-') as reasons
from redemptions r join acc a on a.id = r.account_id order by a.label, r.created_at;

\echo '=== Integrity: every redemption references its own redeem observation of the same account ==='
select count(*) as redemptions,
  count(*) filter (where o.account_id = r.account_id and o.event_type = 'redeem') as own_redeem_observation,
  count(*) filter (where o.device_cookie_id is not null and o.local_storage_id is not null) as both_ids_present
from redemptions r join observations o on o.id = r.observation_id join acc a on a.id = r.account_id;

\echo '=== Indirect entries never claim signals shared with the current account; direct ones always do ==='
select l->>'correlationType' as type, count(*) as entries,
  count(*) filter (where jsonb_array_length(l->'matchingSignals') = 0) as without_signals,
  count(*) filter (where l ? 'pathEvidence') as with_path_evidence,
  count(*) filter (where jsonb_array_length(l->'path') = (l->>'depth')::int + 1) as path_length_ok
from redemptions r join acc a on a.id = r.account_id, jsonb_array_elements(r.potential_linked_accounts) l
group by 1 order by 1;

\echo '=== No duplicate or self links ==='
select a.label, count(*) as entries, count(distinct l->>'accountId') as distinct_accounts,
  count(*) filter (where l->>'accountId' = r.account_id::text) as self_links
from redemptions r join acc a on a.id = r.account_id, jsonb_array_elements(r.potential_linked_accounts) l
group by a.label, r.id order by a.label;

\echo '=== At most one approved redemption per account and promotion (whole table) ==='
select account_id, promotion_id, count(*) from redemptions where status = 'approved' group by 1,2 having count(*) > 1;

\echo '=== Distinct reason codes stored in this run ==='
select distinct x->>'code' as code from redemptions r join acc a on a.id = r.account_id, jsonb_array_elements(r.reasons) x order by 1;

\echo '=== Raw JSONB of the attempts with an indirect link ==='
select a.label, r.status, r.risk_score, r.reasons, r.potential_linked_accounts
from redemptions r join acc a on a.id = r.account_id
where r.potential_linked_accounts @> '[{"correlationType":"indirect"}]' order by a.label;
