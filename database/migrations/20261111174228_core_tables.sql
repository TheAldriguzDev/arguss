begin;

create table public.accounts (
    id uuid primary key default gen_random_uuid(),
    email text not null unique,
    email_verified_at timestamptz,
    created_at timestamptz not null default now(),
    constraint accounts_normalized_email check (
        email = lower(btrim(email)) and email <> ''
    )
);

create table public.observations (
    id uuid primary key default gen_random_uuid(),
    account_id uuid not null references public.accounts(id),
    browser_id text,
    fingerprint_id text,
    ip_address inet,
    collector_version text not null check (btrim(collector_version) <> ''),
    signals jsonb not null default '{}'::jsonb check (jsonb_typeof(signals) = 'object'),
    collected_at timestamptz,
    received_at timestamptz not null default now(),
    unique (id, account_id)
);

create table public.claims (
    id uuid primary key default gen_random_uuid(),
    account_id uuid not null references public.accounts(id),
    observation_id uuid,
    promotion_key text not null default 'welcome' check (btrim(promotion_key) <> ''),
    status text not null default 'pending'
        check (status in ('pending', 'review', 'approved', 'rejected', 'redeemed', 'expired')),
    version integer not null default 1 check (version > 0),
    risk_score numeric(5, 2) check (risk_score between 0 and 100),
    decision_stage text check (decision_stage in ('immediate', 'background', 'owner')),
    decision_reason text,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    check_deadline_at timestamptz not null default (now() + interval '2 minutes'),
    decided_at timestamptz,
    coupon_code text unique,
    coupon_expires_at timestamptz,
    redeemed_at timestamptz,
    unique (account_id, promotion_key),
    foreign key (observation_id, account_id) references public.observations(id, account_id),
    constraint claims_deadline check (check_deadline_at >= created_at),
    constraint claims_decision check (
        (status in ('pending', 'review') and decided_at is null and decision_stage is null)
        or
        (status in ('approved', 'rejected', 'redeemed', 'expired')
            and decided_at is not null and decided_at >= created_at
            and decision_stage is not null)
    ),
    constraint claims_coupon check (
        (status in ('pending', 'review', 'rejected')
            and coupon_code is null and coupon_expires_at is null and redeemed_at is null)
        or
        (status in ('approved', 'redeemed', 'expired')
            and coupon_code is not null and btrim(coupon_code) <> ''
            and coupon_expires_at is not null and coupon_expires_at > decided_at
            and (
                (status = 'redeemed' and redeemed_at is not null
                    and redeemed_at >= decided_at and redeemed_at < coupon_expires_at)
                or (status in ('approved', 'expired') and redeemed_at is null)
            ))
    )
);

create table public.check_results (
    id uuid primary key default gen_random_uuid(),
    claim_id uuid not null references public.claims(id),
    check_key text not null check (btrim(check_key) <> ''),
    check_version text not null check (btrim(check_version) <> ''),
    stage text not null check (stage in ('immediate', 'background')),
    outcome text not null check (outcome in ('clear', 'suspicious', 'unavailable', 'error')),
    reason text,
    evidence jsonb not null default '{}'::jsonb check (jsonb_typeof(evidence) = 'object'),
    duration_ms double precision not null
        check (duration_ms >= 0 and duration_ms < 'Infinity'::double precision),
    created_at timestamptz not null default now()
);

-- History lookups; nullable signals do not create shared "unknown" identities.
create index observations_account_time_idx on public.observations (account_id, received_at desc);
create index observations_browser_time_idx on public.observations (browser_id, received_at desc)
    where browser_id is not null;
create index observations_fingerprint_time_idx on public.observations (fingerprint_id, received_at desc)
    where fingerprint_id is not null;
create index observations_ip_time_idx on public.observations (ip_address, received_at desc)
    where ip_address is not null;
create index claims_observation_account_idx on public.claims (observation_id, account_id);
create index claims_status_deadline_idx on public.claims (status, check_deadline_at);
create index claims_created_at_idx on public.claims (created_at desc);
create index check_results_claim_time_idx on public.check_results (claim_id, created_at desc);

create function public.arguss_touch_claim()
returns trigger
language plpgsql
security invoker
set search_path = ''
as $$
begin
    new.updated_at := statement_timestamp();
    new.version := old.version + 1;
    return new;
end;
$$;

create trigger claims_touch_before_update
before update on public.claims
for each row execute function public.arguss_touch_claim();

alter table public.accounts enable row level security;
alter table public.observations enable row level security;
alter table public.claims enable row level security;
alter table public.check_results enable row level security;

-- The web pages use Flask. No direct browser access to fraud data.
revoke all on public.accounts, public.observations, public.claims, public.check_results
    from public, anon, authenticated, service_role;
grant select, insert, update, delete
    on public.accounts, public.observations, public.claims, public.check_results
    to service_role;
revoke all on function public.arguss_touch_claim() from public, anon, authenticated;
grant execute on function public.arguss_touch_claim() to service_role;

comment on table public.accounts is 'Application accounts; email aliases remain distinct for abuse checks.';
comment on table public.observations is 'Browser evidence and server observations; shared signals do not prove identity.';
comment on table public.claims is 'Promotion eligibility and coupon state; account access is separate.';
comment on table public.check_results is 'Append check attempts with versioned evidence and execution time.';

commit;
