-- All fixtures and updates are rolled back. Existing data is not modified.
begin;
set local role service_role;

do $$
declare
    account_a uuid := gen_random_uuid();
    account_b uuid := gen_random_uuid();
    observation uuid := gen_random_uuid();
    claim uuid := gen_random_uuid();
    email_a text := 'schema-test-' || account_a::text || '@example.invalid';
    coupon text := 'schema-test-' || claim::text;
    claim_version integer;
begin
    insert into public.accounts (id, email) values
        (account_a, email_a),
        (account_b, 'schema-test-' || account_b::text || '@example.invalid');
    insert into public.observations (id, account_id, collector_version, signals, ip_address)
        values (observation, account_a, 'test/1', '{"test": true}', '192.0.2.1');
    insert into public.claims (id, account_id, observation_id)
        values (claim, account_a, observation);
    insert into public.check_results (claim_id, check_key, check_version, stage, outcome, duration_ms)
        values (claim, 'schema_test', '1', 'immediate', 'clear', 0.5);

    if not exists (
        select 1 from public.accounts a
        join public.observations o on o.account_id = a.id
        join public.claims c on c.observation_id = o.id and c.account_id = a.id
        join public.check_results r on r.claim_id = c.id
        where c.id = claim and o.signals = '{"test": true}'::jsonb
    ) then
        raise exception 'Failed to read the four linked records';
    end if;

    begin
        insert into public.accounts (email) values (email_a);
        raise exception 'Duplicate account email was accepted';
    exception when unique_violation then null;
    end;

    begin
        insert into public.observations (account_id, collector_version, signals)
            values (account_a, 'test/1', '[]');
        raise exception 'Non-object signals were accepted';
    exception when check_violation then null;
    end;

    begin
        insert into public.observations (account_id, collector_version)
            values (gen_random_uuid(), 'test/1');
        raise exception 'An observation with no account was accepted';
    exception when foreign_key_violation then null;
    end;

    begin
        insert into public.claims (account_id, observation_id)
            values (account_b, observation);
        raise exception 'A claim used another account''s observation';
    exception when foreign_key_violation then null;
    end;

    begin
        insert into public.claims (account_id) values (account_a);
        raise exception 'Duplicate account/promotion claim was accepted';
    exception when unique_violation then null;
    end;

    begin
        update public.claims set coupon_code = coupon where id = claim;
        raise exception 'A pending claim received a usable coupon';
    exception when check_violation then null;
    end;

    begin
        update public.claims set status = 'approved' where id = claim;
        raise exception 'Approval without a decision and coupon was accepted';
    exception when check_violation then null;
    end;

    update public.claims set
        status = 'approved', decision_stage = 'immediate', decided_at = clock_timestamp(),
        coupon_code = coupon, coupon_expires_at = clock_timestamp() + interval '1 hour'
        where id = claim;
    select version into claim_version from public.claims where id = claim;
    if claim_version <> 2 then
        raise exception 'Claim version did not increment on approval';
    end if;

    begin
        insert into public.claims (
            account_id, status, decision_stage, decided_at, coupon_code, coupon_expires_at
        ) values (
            account_b, 'approved', 'owner', clock_timestamp(), coupon,
            clock_timestamp() + interval '1 hour'
        );
        raise exception 'Duplicate coupon code was accepted';
    exception when unique_violation then null;
    end;

    update public.claims set status = 'redeemed', redeemed_at = clock_timestamp() where id = claim;
    select version into claim_version from public.claims where id = claim;
    if claim_version <> 3 then
        raise exception 'Claim version did not increment on redemption';
    end if;

    begin
        insert into public.check_results (claim_id, check_key, check_version, stage, outcome, duration_ms)
            values (claim, 'bad', '1', 'immediate', 'clear', -1);
        raise exception 'Negative check duration was accepted';
    exception when check_violation then null;
    end;

    begin
        insert into public.check_results (claim_id, check_key, check_version, stage, outcome, duration_ms)
            values (claim, 'bad', '1', 'immediate', 'clear', 'NaN');
        raise exception 'Non-finite check duration was accepted';
    exception when check_violation then null;
    end;

    begin
        insert into public.check_results (claim_id, check_key, check_version, stage, outcome, duration_ms)
            values (gen_random_uuid(), 'bad', '1', 'immediate', 'clear', 1);
        raise exception 'A result with no claim was accepted';
    exception when foreign_key_violation then null;
    end;
end;
$$;

reset role;

do $$
declare
    table_name text;
    exposed_role text;
begin
    foreach table_name in array array['accounts', 'observations', 'claims', 'check_results'] loop
        if not (select relrowsecurity from pg_class where oid = ('public.' || table_name)::regclass) then
            raise exception 'RLS is disabled on %', table_name;
        end if;
        foreach exposed_role in array array['anon', 'authenticated'] loop
            if has_table_privilege(exposed_role, 'public.' || table_name, 'SELECT,INSERT,UPDATE,DELETE') then
                raise exception '% has direct access to %', exposed_role, table_name;
            end if;
        end loop;
    end loop;
end;
$$;

rollback;
select 'Core table relationships, constraints, versions and permissions passed; fixtures rolled back.' as result;
