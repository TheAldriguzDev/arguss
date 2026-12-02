-- Deletes every record created by the demo scripts, e.g. after a rehearsal:
-- accounts "Demo / Synthetic-<run>" (their observations and email features
-- cascade; their redemptions are deleted first) and the DEMO* promotions.
-- Nothing else is touched. One transaction: all or nothing.
--
-- Usage (repository root): node demo/safe_psql.mjs -f demo/reset_demo.sql
\set ON_ERROR_STOP 1
\pset pager off
begin;

create temp table demo_accounts on commit drop as
  select id from accounts where first_name = 'Demo' and last_name like 'Synthetic-%';

delete from redemptions where account_id in (select id from demo_accounts);
delete from accounts where id in (select id from demo_accounts);
-- A redemption of a DEMO promotion by any other account would abort here.
delete from promotions where code like 'DEMO%' and description ilike '%(synthetic)%';

\echo '== Remaining'
select (select count(*) from accounts) accounts, (select count(*) from observations) observations,
  (select count(*) from promotions) promotions, (select count(*) from redemptions) redemptions;
commit;
