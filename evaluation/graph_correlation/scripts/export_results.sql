-- Read-only export of the persisted outcome of every redemption of one graph
-- correlation run, one CSV row per redemption. Used by build_results_csv.mjs.
-- Usage: psql "$DATABASE_URL" -X -q --csv -v run=<RUN_ID> -f export_results.sql
-- Accounts are labelled by their letter (graph-<scenario>-<letter>-<run>@argus.test).
create temp view acc as
  select id, upper(split_part(email,'-',2)) as scenario,
         upper(split_part(email,'-',3)) as letter
  from accounts where email like 'graph-%-' || :'run' || '@argus.test';

-- Letters of a JSON array of account IDs, '>'-separated, in order.
create temp view path_letters as
  select r.id as redemption_id, l.value as linked, (
    select string_agg(coalesce(pa.letter, '?'), '>' order by p.n)
    from jsonb_array_elements_text(l.value->'path') with ordinality as p(v, n)
    left join acc pa on pa.id::text = p.v) as path
  from redemptions r, jsonb_array_elements(r.potential_linked_accounts) l;

select a.scenario,
  a.letter as account,
  row_number() over (partition by r.account_id order by r.created_at) as attempt,
  r.status,
  r.risk_score,
  -- Linked accounts as LETTER:type:depth[signals] (direct) or
  -- LETTER:type:depth(path) (indirect), ';'-separated, by depth then letter.
  coalesce((select string_agg(la.letter||':'||(p.linked->>'correlationType')||':'||(p.linked->>'depth')||
              case when p.linked->>'correlationType' = 'indirect' then '('||p.path||')'
                   else '['||coalesce((select string_agg(s,'+') from jsonb_array_elements_text(p.linked->'matchingSignals') s),'')||']' end,
              ';' order by (p.linked->>'depth')::int, la.letter)
            from path_letters p join acc la on la.id::text = p.linked->>'accountId'
            where p.redemption_id = r.id), '') as linked,
  -- Path evidence of the indirect accounts: LETTER{FROM>TO[signals],...}.
  coalesce((select string_agg(la.letter||'{'||(
              select string_agg(coalesce(fa.letter,'?')||'>'||coalesce(ta.letter,'?')||'['||
                       (select string_agg(s,'+') from jsonb_array_elements_text(e->'matchingSignals') s)||']', ',' order by n)
              from jsonb_array_elements(p.linked->'pathEvidence') with ordinality as t(e, n)
              left join acc fa on fa.id::text = e->>'fromAccountId'
              left join acc ta on ta.id::text = e->>'toAccountId')||'}', ';' order by la.letter)
            from path_letters p join acc la on la.id::text = p.linked->>'accountId'
            where p.redemption_id = r.id and p.linked->>'correlationType' = 'indirect'), '') as path_evidence,
  -- Reasons as code, code:LETTER[signals] (direct) or code:LETTER:depth(path) (indirect).
  coalesce((select string_agg((x->>'code')||coalesce(':'||ra.letter,'')||
              case when x ? 'path' then ':'||(x->>'depth')||'('||(
                     select string_agg(coalesce(pa.letter,'?'), '>' order by n)
                     from jsonb_array_elements_text(x->'path') with ordinality as q(v, n)
                     left join acc pa on pa.id::text = q.v)||')'
                   when x ? 'matchingSignals' then '['||(select string_agg(s,'+') from jsonb_array_elements_text(x->'matchingSignals') s)||']'
                   else '' end, ';' order by n)
            from jsonb_array_elements(r.reasons) with ordinality as t(x, n)
            left join acc ra on ra.id::text = x->>'matchedAccountId'), '') as reasons,
  (o.account_id = r.account_id and o.event_type = 'redeem'
   and (select count(*) from redemptions r2 where r2.observation_id = o.id) = 1) as observation_ok,
  o.device_cookie_id,
  o.local_storage_id,
  r.id as redemption_id,
  r.account_id,
  r.created_at
from redemptions r
join acc a on a.id = r.account_id
join observations o on o.id = r.observation_id
order by a.scenario, r.created_at;
