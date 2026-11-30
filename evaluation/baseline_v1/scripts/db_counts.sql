-- Read-only table counts, taken before and after a run to show that the run
-- only added records and removed none.
-- Usage: psql "$DATABASE_URL" -X -q -f db_counts.sql
\pset pager off
select now() as taken_at,
  (select count(*) from accounts) as accounts,
  (select count(*) from observations) as observations,
  (select count(*) from redemptions) as redemptions,
  (select count(*) from promotions) as promotions,
  (select string_agg(code || case when active then ' (active)' else ' (inactive)' end, ', ') from promotions) as promotion_codes;
