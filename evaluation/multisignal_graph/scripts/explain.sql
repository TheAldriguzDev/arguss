-- Read-only query plans (EXPLAIN ANALYZE inside a rolled-back transaction)
-- of the three batch queries added by this change, for one account's linked
-- accounts: the frontier's canonical emails, the accounts with those
-- canonical emails, and the distinct previous redemption statuses.
-- Usage: node safe_psql.mjs -q -v account=<ACCOUNT_ID> -f explain.sql
\pset pager off
begin read only;
\echo '== GetCanonicalEmailsByAccountIDs (account_id IN ...)'
explain (analyze, costs off, timing off, summary off)
  with frontier as (select distinct (e->>'accountId')::uuid as account_id
    from redemptions r, jsonb_array_elements(r.potential_linked_accounts) e where r.account_id = :'account')
  select account_id, canonical_email from account_email_features
  where account_id in (select account_id from frontier) order by account_id;
\echo '== GetAccountsByCanonicalEmails (canonical_email IN ...)'
explain (analyze, costs off, timing off, summary off)
  with frontier as (select distinct (e->>'accountId')::uuid as account_id
    from redemptions r, jsonb_array_elements(r.potential_linked_accounts) e where r.account_id = :'account')
  select account_id, canonical_email from account_email_features
  where canonical_email in (select canonical_email from account_email_features where account_id in (select account_id from frontier))
  order by account_id;
\echo '== GetRedemptionStatusesByAccounts (DISTINCT account_id, promotion_id, status)'
explain (analyze, costs off, timing off, summary off)
  with frontier as (select distinct (e->>'accountId')::uuid as account_id
    from redemptions r, jsonb_array_elements(r.potential_linked_accounts) e where r.account_id = :'account')
  select distinct account_id, promotion_id, status from redemptions
  where account_id in (select account_id from frontier)
    and promotion_id = (select id from promotions where code = 'WELCOME20')
  order by account_id, status;
\echo '== same, sequential scans disabled (shows the indexes can serve the queries)'
set local enable_seqscan = off;
explain (costs off)
  select account_id, canonical_email from account_email_features where canonical_email in ('a@example.com', 'b@example.com');
explain (costs off)
  select distinct account_id, promotion_id, status from redemptions
  where account_id in ('00000000-0000-0000-0000-000000000001'::uuid) and promotion_id = '00000000-0000-0000-0000-000000000002'::uuid;
rollback;
