-- Read-only profile of the signal columns before the experiments.
-- Usage: node safe_psql.mjs -q -f data_profile.sql
\pset pager off
\echo '== RLS policies'
select tablename, policyname from pg_policies where schemaname = 'public';
\echo '== Observation signal coverage'
select count(*) as observations,
  count(fingerprint_id) as with_visitor_id,
  count(fingerprint_version) as with_version,
  count(device_hash) as with_device_hash,
  count(ip_address) as with_ip,
  count(user_agent) as with_user_agent,
  count(normalized_address) as with_address
from observations;
\echo '== Distinct fingerprint versions'
select fingerprint_version, count(*) from observations where fingerprint_id is not null group by 1 order by 1;
\echo '== Stored IP addresses (class only)'
select case when ip_address in ('127.0.0.1','::1') then 'loopback'
            when ip_address = '0.0.0.0' then 'unspecified'
            when ip_address is null then 'null' else 'other' end as class, count(*)
from observations group by 1 order by 1;
\echo '== Historical device hashes by number of components'
select jsonb_array_length(jsonb_path_query_array(fingerprint_components, '$.keyvalue()')) as components, count(*)
from observations where device_hash is not null group by 1 order by 1;
\echo '== Historical normalized addresses with an empty required field'
select count(*) from observations where normalized_address is not null
  and (coalesce(normalized_address->>'street','') = '' or coalesce(normalized_address->>'number','') = ''
    or coalesce(normalized_address->>'postalCode','') = '' or coalesce(normalized_address->>'city','') = ''
    or coalesce(normalized_address->>'country','') = '');
