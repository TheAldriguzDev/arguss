begin;

create table public.arguss_connection_checks (
    id uuid primary key,
    payload text not null,
    created_at timestamptz not null default now()
);

alter table public.arguss_connection_checks enable row level security;
revoke all on public.arguss_connection_checks from public, anon, authenticated;
grant select, insert, delete on public.arguss_connection_checks to service_role;

commit;
