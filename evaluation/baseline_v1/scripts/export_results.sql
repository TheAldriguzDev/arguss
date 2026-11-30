-- Read-only export of the persisted outcome of every redemption of one
-- end-to-end run, one CSV row per redemption. Used by build_results_csv.mjs.
-- Usage: psql "$DATABASE_URL" -X -q --csv -v run=<RUN_ID> -f export_results.sql
create temp view acc as
  select id, upper(split_part(email,'-',2)) as scenario,
         upper(split_part(email,'-',2))||'/'||upper(split_part(email,'-',3)) as label
  from accounts where email like 'e2e-%-' || :'run' || '@argus.test';

select a.scenario,
  a.label as account,
  row_number() over (partition by r.account_id order by r.created_at) as attempt,
  r.status,
  r.risk_score,
  -- Linked accounts as LABEL[signal+signal], ';'-separated, sorted by label.
  coalesce((select string_agg(la.label||'['||(select string_agg(s,'+') from jsonb_array_elements_text(l->'matchingSignals') s)||']', ';' order by la.label)
            from jsonb_array_elements(r.potential_linked_accounts) l join acc la on la.id::text = l->>'accountId'), '') as linked,
  -- Reasons as code or code:LABEL[signals], ';'-separated, in stored order.
  coalesce((select string_agg((x->>'code')||coalesce(':'||ra.label,'')||coalesce('['||(select string_agg(s,'+') from jsonb_array_elements_text(x->'matchingSignals') s)||']',''), ';' order by n)
            from jsonb_array_elements(r.reasons) with ordinality as t(x, n) left join acc ra on ra.id::text = x->>'matchedAccountId'), '') as reasons,
  -- Integrity: own redeem observation, same account, referenced only once.
  (o.account_id = r.account_id and o.event_type = 'redeem'
   and (select count(*) from redemptions r2 where r2.observation_id = o.id) = 1) as observation_ok,
  o.device_cookie_id,
  o.local_storage_id,
  r.id as redemption_id,
  o.id as observation_id,
  r.account_id,
  r.created_at
from redemptions r
join acc a on a.id = r.account_id
join observations o on o.id = r.observation_id
order by a.scenario, r.created_at;
