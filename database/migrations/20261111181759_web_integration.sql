begin;

alter table public.accounts
    add column first_name text not null default '',
    add column last_name text not null default '',
    add column middle_names text not null default '',
    add column password_hash text,
    add column role text not null default 'customer' check (role in ('customer', 'admin')),
    add column status text not null default 'active' check (status in ('active', 'suspended'));

create table public.api_sessions (
    token_hash text primary key check (token_hash ~ '^[0-9a-f]{64}$'),
    account_id uuid not null references public.accounts(id) on delete cascade,
    created_at timestamptz not null default now(),
    expires_at timestamptz not null,
    check (expires_at > created_at)
);
create index api_sessions_account_idx on public.api_sessions(account_id);
create index api_sessions_expiry_idx on public.api_sessions(expires_at);

create table public.promotions (
    key text primary key,
    code text not null unique check (code ~ '^[A-Z0-9-]{3,32}$'),
    discount numeric(10,2) not null check (discount >= 0),
    active boolean not null default true,
    expires_at timestamptz
);
insert into public.promotions(key, code, discount) values ('welcome', 'WELCOME20', 20);

alter table public.claims
    add column requested_code text not null default 'WELCOME20',
    add column shipping_address jsonb not null default '{}'::jsonb
        check (jsonb_typeof(shipping_address) = 'object'),
    add column discount numeric(10,2) not null default 0 check (discount >= 0);

create table public.account_links (
    id uuid primary key default gen_random_uuid(),
    account_a uuid not null references public.accounts(id),
    account_b uuid not null references public.accounts(id),
    risk_level text not null check (risk_level in ('low', 'medium', 'high')),
    confidence numeric(5,2) not null check (confidence between 0 and 100),
    evidence jsonb not null default '[]'::jsonb check (jsonb_typeof(evidence) = 'array'),
    status text not null default 'open' check (status in ('open', 'dismissed')),
    created_at timestamptz not null default now(),
    check (account_a < account_b),
    unique(account_a, account_b)
);
create index account_links_b_idx on public.account_links(account_b);
create index account_links_time_idx on public.account_links(created_at desc);

create function public.arguss_risk_level(score numeric)
returns text language sql immutable security invoker set search_path = ''
as $$ select case when score is null then 'unassessed' when score >= 70 then 'high'
    when score >= 30 then 'medium' else 'low' end $$;

create view public.account_summary with (security_invoker = true) as
select a.id, a.first_name, a.last_name, a.middle_names, a.email, a.role, a.status, a.created_at,
    coalesce(nullif(btrim(concat_ws(' ', nullif(a.first_name,''), nullif(a.middle_names,''),
        nullif(a.last_name,''))), ''), a.email) as name,
    a.first_name || ' ' || a.middle_names || ' ' || a.last_name || ' ' || a.email as search_text,
    (select count(*) from public.claims c where c.account_id = a.id) as redemptions,
    public.arguss_risk_level((select max(c.risk_score) from public.claims c where c.account_id=a.id)) as risk_level
from public.accounts a;

create view public.redemption_summary with (security_invoker = true) as
select c.*, a.name as user_name, a.email,
    public.arguss_risk_level(c.risk_score) as risk_level,
    case when c.status in ('approved','redeemed') then 'approved'
        when c.status in ('rejected','expired') then 'rejected' else 'review' end as decision,
    c.requested_code || ' ' || c.id::text || ' ' || a.name || ' ' || a.email as search_text
from public.claims c join public.account_summary a on a.id=c.account_id;

create view public.account_link_summary with (security_invoker = true) as
select l.*, jsonb_build_array(
    jsonb_build_object('id',a.id,'name',a.name,'email',a.email),
    jsonb_build_object('id',b.id,'name',b.name,'email',b.email)) as accounts,
    a.name || ' ' || a.email || ' ' || b.name || ' ' || b.email as search_text
from public.account_links l
join public.account_summary a on a.id=l.account_a
join public.account_summary b on b.id=l.account_b;

create function public.arguss_register_account(
    p_email text, p_password_hash text, p_first_name text, p_last_name text,
    p_middle_names text, p_role text, p_token_hash text, p_expires_at timestamptz,
    p_browser_id text, p_ip inet, p_user_agent text
) returns public.accounts language plpgsql security invoker set search_path = '' as $$
declare a public.accounts;
begin
    insert into public.accounts(email,password_hash,first_name,last_name,middle_names,role)
        values(p_email,p_password_hash,p_first_name,p_last_name,p_middle_names,p_role)
        returning * into a;
    insert into public.api_sessions(token_hash,account_id,expires_at)
        values(p_token_hash,a.id,p_expires_at);
    insert into public.observations(account_id,browser_id,ip_address,collector_version,signals)
        values(a.id,p_browser_id,p_ip,'server/1',jsonb_build_object('user_agent',p_user_agent));
    return a;
end;
$$;

create function public.arguss_request_redemption(
    p_account_id uuid, p_code text, p_address jsonb, p_browser_id text,
    p_ip inet, p_user_agent text
) returns public.claims language plpgsql security invoker set search_path = '' as $$
declare
    a public.accounts;
    offer public.promotions;
    c public.claims;
    observation uuid;
    promotion text;
begin
    select * into a from public.accounts where id=p_account_id for update;
    if a.id is null or a.status <> 'active' then
        raise exception 'Account is unavailable' using errcode='42501';
    end if;
    select * into offer from public.promotions where code=p_code;
    promotion := coalesce(offer.key, 'invalid:' || p_code);
    select * into c from public.claims where account_id=a.id and promotion_key=promotion;
    if c.id is not null then return c; end if;

    insert into public.observations(account_id,browser_id,ip_address,collector_version,signals)
        values(a.id,p_browser_id,p_ip,'server/1',jsonb_build_object('user_agent',p_user_agent))
        returning id into observation;
    insert into public.claims(account_id,observation_id,promotion_key,requested_code,shipping_address,discount)
        values(a.id,observation,promotion,p_code,p_address,coalesce(offer.discount,0)) returning * into c;
    if offer.key is null or not offer.active or offer.expires_at <= now() then
        update public.claims set status='rejected',decided_at=now(),decision_stage='immediate',
            decision_reason='Coupon is unknown, inactive or expired.' where id=c.id returning * into c;
    end if;
    -- No fake fraud scoring: configured coupons wait for checks or owner review.
    return c;
end;
$$;

create function public.arguss_refresh_claims()
returns void language plpgsql security invoker set search_path = '' as $$
begin
    update public.claims set status='review' where status='pending' and check_deadline_at <= now();
    update public.claims set status='expired' where status='approved' and coupon_expires_at <= now();
end;
$$;

create function public.arguss_review_claim(p_claim_id uuid,p_admin_id uuid,p_decision text)
returns public.claims language plpgsql security invoker set search_path = '' as $$
declare c public.claims;
begin
    if not exists(select 1 from public.accounts where id=p_admin_id and role='admin' and status='active') then
        raise exception 'Administrator access required' using errcode='42501';
    end if;
    if p_decision not in ('approved','rejected') then
        raise exception 'Invalid decision' using errcode='22023';
    end if;
    select * into c from public.claims where id=p_claim_id for update;
    if c.id is null then raise exception 'Claim not found' using errcode='P0002'; end if;
    if c.status not in ('pending','review') then
        raise exception 'Claim already resolved' using errcode='22023';
    end if;
    update public.claims set status=p_decision,decision_stage='owner',decided_at=now(),
        decision_reason='Owner review: ' || p_decision,
        coupon_code=case when p_decision='approved' then 'ARGUSS-' || gen_random_uuid()::text else null end,
        coupon_expires_at=case when p_decision='approved' then now()+interval '7 days' else null end
        where id=c.id returning * into c;
    return c;
end;
$$;

create function public.arguss_analytics()
returns jsonb language sql stable security invoker set search_path = '' as $$
with decisions as (
    select decision,count(*) n from public.redemption_summary group by decision
), days as (
    select ((now() at time zone 'UTC')::date-i)::date as day from generate_series(0,13) as s(i)
), daily as (
    select (created_at at time zone 'UTC')::date as day,decision,count(*) n
    from public.redemption_summary where created_at >= ((now() at time zone 'UTC')::date-13) at time zone 'UTC'
    group by 1,2
)
select jsonb_build_object(
    'totalUsers',(select count(*) from public.accounts),
    'activeUsers',(select count(*) from public.accounts where status='active'),
    'couponRedemptions',(select count(*) from public.claims),
    'suspectedAbuse',(select count(*) from public.account_summary where risk_level='high'),
    'rejectionRate',coalesce(round(100.0*(select n from decisions where decision='rejected')/
        nullif((select count(*) from public.claims),0),2),0),
    'series',(select jsonb_agg(jsonb_build_object('date',day::text,
        'approved',coalesce((select n from daily x where x.day=d.day and decision='approved'),0),
        'rejected',coalesce((select n from daily x where x.day=d.day and decision='rejected'),0),
        'review',coalesce((select n from daily x where x.day=d.day and decision='review'),0)) order by day) from days d),
    'decisions',(select jsonb_agg(jsonb_build_object('name',v.decision,'value',coalesce(d.n,0)))
        from (values('approved'),('rejected'),('review')) v(decision) left join decisions d using(decision))
);
$$;

alter table public.api_sessions enable row level security;
alter table public.promotions enable row level security;
alter table public.account_links enable row level security;
revoke all on public.api_sessions,public.promotions,public.account_links,
    public.account_summary,public.redemption_summary,public.account_link_summary
    from public,anon,authenticated,service_role;
grant select,insert,update,delete on public.api_sessions,public.promotions,public.account_links to service_role;
grant select on public.account_summary,public.redemption_summary,public.account_link_summary to service_role;

revoke all on function public.arguss_risk_level(numeric),
    public.arguss_register_account(text,text,text,text,text,text,text,timestamptz,text,inet,text),
    public.arguss_request_redemption(uuid,text,jsonb,text,inet,text),public.arguss_refresh_claims(),
    public.arguss_review_claim(uuid,uuid,text),public.arguss_analytics() from public,anon,authenticated;
grant execute on function public.arguss_risk_level(numeric),
    public.arguss_register_account(text,text,text,text,text,text,text,timestamptz,text,inet,text),
    public.arguss_request_redemption(uuid,text,jsonb,text,inet,text),public.arguss_refresh_claims(),
    public.arguss_review_claim(uuid,uuid,text),public.arguss_analytics() to service_role;

commit;
