-- Read-only verification of one run against the stored data.
-- Usage: node safe_psql.mjs -q -v run=<RUN> -f verify.sql
\pset pager off
\set accounts '(select id from accounts where last_name = ''Synthetic-'' || :''run'')'

\echo '== 1. Redemptions referencing their own redeem observation (same account)'
select count(*) as redemptions,
  count(*) filter (where o.account_id = r.account_id and o.event_type = 'redeem') as own_redeem_observation
from redemptions r join observations o on o.id = r.observation_id where r.account_id in :accounts;

\echo '== 2. Stored visitor IDs: always with a valid version and a 32-hex ID'
select count(*) filter (where fingerprint_id is not null) as with_visitor_id,
  count(*) filter (where fingerprint_id is not null and fingerprint_version ~ '^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}$'
                   and fingerprint_id ~ '^[0-9a-f]{32}$') as valid,
  count(*) filter (where fingerprint_id is null and fingerprint_version is not null) as version_without_id
from observations where account_id in :accounts;

\echo '== 3. Device hashes: only with >= 5 valid components, screen resolution and every group'
select count(*) filter (where device_hash is not null) as with_hash,
  count(*) filter (where device_hash is not null and (select count(*) from jsonb_object_keys(fingerprint_components)) >= 5
                   and fingerprint_components ? 'screenResolution'
                   and (fingerprint_components ?| array['hardwareConcurrency','touchSupport'])
                   and (fingerprint_components ?| array['timezone','platform'])) as meeting_requirements,
  count(*) filter (where device_hash is null and fingerprint_components is not null) as components_without_hash
from observations where account_id in :accounts;

\echo '== 4. Stored component keys (only the 7 supported ones may appear)'
select k as component, count(*) from observations, jsonb_object_keys(fingerprint_components) k
where account_id in :accounts group by 1 order by 1;

\echo '== 5. IP addresses (class) and HTTP headers'
select case when ip_address is null then 'null' when ip_address in ('127.0.0.1','::1') then 'loopback'
            else ip_address end as ip, count(*), count(user_agent) as with_user_agent, count(accept_language) as with_accept_language
from observations where account_id in :accounts group by 1 order by 1;

\echo '== 6. Shipping addresses: stored with every normalized field non-empty'
select count(*) as with_address,
  count(*) filter (where coalesce(normalized_address->>'street','') <> '' and coalesce(normalized_address->>'number','') <> ''
    and coalesce(normalized_address->>'postalCode','') <> '' and coalesce(normalized_address->>'city','') <> ''
    and coalesce(normalized_address->>'country','') <> '') as complete
from observations where account_id in :accounts and normalized_address is not null;

\echo '== 7. Visitor ID / device hash per browser profile family (distinct values per account)'
select a.email, count(o.*) as observations, count(distinct o.fingerprint_id) as visitor_ids,
  count(distinct o.fingerprint_version) as versions, count(distinct o.device_hash) as hashes,
  min(left(o.fingerprint_id, 8)) as visitor, min(o.fingerprint_version) as version, min(left(o.device_hash, 8)) as hash
from accounts a join observations o on o.account_id = a.id where a.id in :accounts
group by a.email, a.created_at order by a.created_at;

\echo '== 8. Fingerprint evidence is version-consistent: every stored fingerprint_id link has an observation'
\echo '      of the linked account with the same visitor ID and version as the redeem observation'
with links as (
  select r.id, o.fingerprint_id, o.fingerprint_version, (l->>'accountId')::uuid as linked
  from redemptions r join observations o on o.id = r.observation_id,
       jsonb_array_elements(r.potential_linked_accounts) l
  where r.account_id in :accounts and l->'matchingSignals' ? 'fingerprint_id')
select count(*) as fingerprint_links,
  count(*) filter (where exists (select 1 from observations h where h.account_id = links.linked
    and h.fingerprint_id = links.fingerprint_id and h.fingerprint_version = links.fingerprint_version)) as same_version_observation
from links;

\echo '== 9. Same visitor ID, other version: never linked by fingerprint_id'
select count(*) as cross_version_pairs,
  count(*) filter (where l.value -> 'matchingSignals' ? 'fingerprint_id') as linked_by_visitor_id
from redemptions r join observations o on o.id = r.observation_id
join observations h on h.fingerprint_id = o.fingerprint_id and h.fingerprint_version <> o.fingerprint_version and h.account_id <> r.account_id
left join lateral jsonb_array_elements(r.potential_linked_accounts) l on (l.value->>'accountId')::uuid = h.account_id
where r.account_id in :accounts and h.created_at < r.created_at;

\echo '== 10. risk_score = highest riskContribution; no self links; no duplicate linked accounts'
select count(*) as redemptions,
  count(*) filter (where risk_score = coalesce((select max((l->>'riskContribution')::int) from jsonb_array_elements(potential_linked_accounts) l), 0)
                   or status = 'denied') as score_is_max_contribution,
  count(*) filter (where exists (select 1 from jsonb_array_elements(potential_linked_accounts) l where (l->>'accountId')::uuid = account_id)) as self_links,
  count(*) filter (where (select count(*) from jsonb_array_elements(potential_linked_accounts)) <>
                         (select count(distinct l->>'accountId') from jsonb_array_elements(potential_linked_accounts) l)) as duplicate_links
from redemptions where account_id in :accounts;

\echo '== 11. Supporting signals never link alone (ip_address / http_headers only)'
select count(*) as entries_with_only_supporting_signals
from redemptions r, jsonb_array_elements(r.potential_linked_accounts) l
where r.account_id in :accounts and l->>'correlationType' = 'direct'
  and not (l->'matchingSignals' ?| array['device_cookie_id','local_storage_id','fingerprint_id','device_hash','shipping_address',
                                          'canonical_email_match','email_handle_match','email_numeric_match','email_token_match',
                                          'email_stem_match','email_handle_similarity','email_stem_similarity']);

\echo '== 12. Redemptions and redeem observations per account (rejected attempts store nothing)'
select a.email, count(distinct r.id) as redemptions, count(distinct o.id) filter (where o.event_type = 'redeem') as redeem_observations,
  count(distinct o.id) filter (where o.event_type = 'login') as logins
from accounts a left join redemptions r on r.account_id = a.id left join observations o on o.account_id = a.id
where a.id in :accounts group by a.email, a.created_at order by a.created_at;

\echo '== 13. Promotions of the run (created for the run, deactivated afterwards)'
select code, active, (select count(*) from redemptions r where r.promotion_id = p.id) as redemptions
from promotions p where code like 'IV-' || :'run' || '-%' order by code;
