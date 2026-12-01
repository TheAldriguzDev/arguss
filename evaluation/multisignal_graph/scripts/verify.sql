-- Read-only integrity checks of one run of e2e_multisignal.mjs: the stored
-- assessments are consistent with the scoring policy and with the redemptions
-- that existed when each attempt was assessed.
-- Usage: node safe_psql.mjs -q -v run=<RUN> -f verify.sql
\pset pager off
\echo '== accounts of the run, with stored email features'
select count(*) as accounts, count(f.account_id) as with_features
from accounts a left join account_email_features f on f.account_id = a.id
where a.last_name = 'Synthetic-' || :'run';

\echo '== redemptions by status, each referencing its own redeem observation'
select r.status, count(*) as redemptions,
       count(*) filter (where o.account_id = r.account_id and o.event_type = 'redeem'
                        and o.device_cookie_id is not null and o.local_storage_id is not null) as own_observation
from redemptions r join accounts a on a.id = r.account_id join observations o on o.id = r.observation_id
where a.last_name = 'Synthetic-' || :'run' group by 1 order by 1;

-- Every linked account entry of the run's redemptions.
create temp view linked as
  select r.id as redemption_id, r.account_id, r.promotion_id, r.created_at, r.risk_score, r.status, e
  from redemptions r join accounts a on a.id = r.account_id, jsonb_array_elements(r.potential_linked_accounts) e
  where a.last_name = 'Synthetic-' || :'run';

\echo '== linked entries by correlation type and previous redemption status'
select e->>'correlationType' as type, (e->>'depth')::int as depth, e->>'previousRedemptionStatus' as previous,
       count(*) as entries,
       count(*) filter (where (e->>'statusWeight')::numeric = case e->>'previousRedemptionStatus'
                          when 'approved' then 1 when 'pending_review' then 0.9 else 0 end) as weight_ok,
       count(*) filter (where (e->>'riskContribution')::int <= (e->>'correlationScore')::int) as contribution_le_correlation
from linked group by 1, 2, 3 order by 1, 2, 3;

\echo '== stored previous status matches the redemptions that existed before the attempt (approved > pending_review > denied > none)'
select count(*) as entries,
       count(*) filter (where e->>'previousRedemptionStatus' = coalesce((
         select case max(case p.status when 'approved' then 3 when 'pending_review' then 2 when 'denied' then 1 end)
                  when 3 then 'approved' when 2 then 'pending_review' when 1 then 'denied' end
         from redemptions p
         where p.account_id = (e->>'accountId')::uuid and p.promotion_id = l.promotion_id and p.created_at < l.created_at), 'none')) as status_ok
from linked l;

\echo '== risk score = highest single contribution, never a sum (the denied duplicate has no linked account: 0)'
select count(*) as redemptions,
       count(*) filter (where r.risk_score = coalesce((select max((e->>'riskContribution')::int)
         from jsonb_array_elements(r.potential_linked_accounts) e), 0)) as risk_is_max_contribution
from redemptions r join accounts a on a.id = r.account_id
where a.last_name = 'Synthetic-' || :'run';

\echo '== mixed-signal paths: pathScore = round(0.9 * weakest edge); browser-only indirect paths = 50'
select case when exists (select 1 from jsonb_array_elements(e->'pathEvidence') s where s->'matchingSignals' ? 'canonical_email_match')
            then 'mixed' else 'browser-only' end as path,
       count(*) as indirect_entries,
       count(*) filter (where (e->>'pathScore')::int = case
         when exists (select 1 from jsonb_array_elements(e->'pathEvidence') s where s->'matchingSignals' ? 'canonical_email_match')
         then round(0.9 * (select min((s->>'score')::int) from jsonb_array_elements(e->'pathEvidence') s)) else 50 end) as path_score_ok,
       count(*) filter (where jsonb_array_length(e->'matchingSignals') = 0) as no_direct_signal_claimed
from linked where e->>'correlationType' = 'indirect' group by 1 order by 1;

\echo '== canonical email graph edges: depth-1 email entries have path [current, account]; weaker email entries depth 0 and no path'
select (e->>'depth')::int as depth, count(*) as email_entries,
       count(*) filter (where e->'emailEvidence'->'signals' ? 'canonical_email_match') as canonical,
       count(*) filter (where jsonb_array_length(e->'path') = case when (e->>'depth')::int = 1 then 2 else 0 end) as path_ok
from linked where e->>'correlationType' = 'email' group by 1 order by 1;

\echo '== reasons: one per contributing linked account, with its contribution'
select x->>'code' as code, count(*) as reasons,
       count(*) filter (where exists (select 1 from jsonb_array_elements(r.potential_linked_accounts) e
         where e->>'accountId' = x->>'matchedAccountId' and e->'riskContribution' = x->'riskContribution'
           and e->'previousRedemptionStatus' = x->'previousRedemptionStatus')) as matches_linked_entry
from redemptions r join accounts a on a.id = r.account_id, jsonb_array_elements(r.reasons) x
where a.last_name = 'Synthetic-' || :'run' group by 1 order by 1;

\echo '== self links and duplicate linked accounts within one redemption (must be 0)'
select (select count(*) from linked where (e->>'accountId')::uuid = account_id) as self_links,
       (select count(*) from (select redemption_id, e->>'accountId' from linked group by 1, 2 having count(*) > 1) d) as duplicates;
