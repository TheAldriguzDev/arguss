-- EXPLAIN of the email candidate query (same SQL and parameters as
-- emailDAO.GetEmailCandidates) for one account, read-only.
-- Usage: psql "$DATABASE_URL" -X -q -v account=<ACCOUNT_ID> -f explain.sql
\pset pager off
select account_id, canonical_email, normalized_handle, alphabetic_stem, token_key
from public.account_email_features where account_id = :'account' \gset
begin;
select set_config('pg_trgm.similarity_threshold', '0.5', true);
prepare candidates(text, uuid, uuid, text, text, text, text, text, text, text, text, text, text, int) as
(SELECT * FROM public.account_email_features WHERE canonical_email = $1 AND account_id <> $2)
UNION ALL (SELECT * FROM public.account_email_features
 WHERE account_id <> $3 AND canonical_email <> $4 AND (normalized_handle = $5 OR normalized_handle OPERATOR(extensions.%) $6
   OR alphabetic_stem = $7 OR alphabetic_stem OPERATOR(extensions.%) $8 OR token_key = $9)
 ORDER BY (COALESCE(normalized_handle = $10, false) OR COALESCE(alphabetic_stem = $11, false) OR COALESCE(token_key = $9, false)) DESC,
   GREATEST(COALESCE(extensions.similarity(normalized_handle, $12), 0), COALESCE(extensions.similarity(alphabetic_stem, $13), 0)) DESC, account_id
 LIMIT $14);
\echo '== default planner (small table: a sequential scan is expected to be cheapest)'
explain (analyze, costs, buffers) execute candidates(:'canonical_email', :'account_id', :'account_id', :'canonical_email',
  :'normalized_handle', :'normalized_handle', :'alphabetic_stem', :'alphabetic_stem', :'token_key',
  :'normalized_handle', :'alphabetic_stem', :'normalized_handle', :'alphabetic_stem', 51);
\echo '== sequential scans disabled (shows the B-tree and GIN trigram indexes can serve the query)'
set local enable_seqscan = off;
explain (analyze, costs, buffers) execute candidates(:'canonical_email', :'account_id', :'account_id', :'canonical_email',
  :'normalized_handle', :'normalized_handle', :'alphabetic_stem', :'alphabetic_stem', :'token_key',
  :'normalized_handle', :'alphabetic_stem', :'normalized_handle', :'alphabetic_stem', 51);
rollback;
