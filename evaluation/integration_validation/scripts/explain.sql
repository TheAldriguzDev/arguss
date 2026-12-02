-- Read-only plans of the tiered direct retrieval (GetMatchingObservations,
-- same SQL shape and limits as the backend) for the signals of one stored
-- redeem observation, and of the graph batch query by account.
-- Usage: node safe_psql.mjs -q -v observation=<OBSERVATION_ID> -f explain.sql
\pset pager off
select device_cookie_id as c, local_storage_id as l, fingerprint_id as f, fingerprint_version as v,
       device_hash as h, account_id as a, created_at as t
from observations where id = :'observation' \gset

\echo '== Tiered direct retrieval (identifiers 500, fingerprint 100)'
explain (analyze, buffers, costs off)
select * from (
  (select *, 0 as tier from observations
   where ((device_cookie_id = :'c') or (local_storage_id = :'l'))
     and created_at < :'t'
   order by created_at desc, id limit 501)
  union all
  (select *, 1 as tier from observations
   where ((fingerprint_id = :'f' and fingerprint_version = :'v') or (device_hash = :'h'))
     and ((device_cookie_id = :'c') or (local_storage_id = :'l')) is not true
     and created_at < :'t'
   order by created_at desc, id limit 101)
) as matches order by tier, created_at desc, id;

\echo '== Graph batch query by account (limit 1000)'
explain (analyze, buffers, costs off)
select * from observations where account_id in (:'a') order by created_at desc, id limit 1001;
