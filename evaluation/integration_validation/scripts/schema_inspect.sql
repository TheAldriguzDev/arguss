-- Read-only inspection of the live schema used by Argus (no writes).
-- Usage: node safe_psql.mjs -q -f schema_inspect.sql
\pset pager off
\echo '== Extensions'
select e.extname, e.extversion, n.nspname as schema
from pg_extension e join pg_namespace n on n.oid = e.extnamespace order by 1;

\echo '== Columns'
select table_name, ordinal_position as pos, column_name, data_type, is_nullable, column_default
from information_schema.columns
where table_schema = 'public'
  and table_name in ('accounts','observations','promotions','redemptions','account_email_features')
order by table_name, ordinal_position;

\echo '== Indexes'
select tablename, indexname, indexdef from pg_indexes
where schemaname = 'public'
  and tablename in ('accounts','observations','promotions','redemptions','account_email_features')
order by tablename, indexname;

\echo '== Constraints'
select conrelid::regclass as table_name, conname, contype, pg_get_constraintdef(oid) as definition
from pg_constraint
where connamespace = 'public'::regnamespace
  and conrelid::regclass::text in ('accounts','observations','promotions','redemptions','account_email_features')
order by 1, 2;

\echo '== Triggers'
select event_object_table, trigger_name, action_timing, event_manipulation, action_statement
from information_schema.triggers where trigger_schema = 'public' order by 1, 2;

\echo '== Row-level security'
select relname, relrowsecurity, relforcerowsecurity from pg_class
where relnamespace = 'public'::regnamespace and relkind = 'r' order by 1;

\echo '== Functions used by the email DAO'
select n.nspname, p.proname from pg_proc p join pg_namespace n on n.oid = p.pronamespace
where p.proname in ('similarity', 'gen_random_uuid') order by 1, 2;
