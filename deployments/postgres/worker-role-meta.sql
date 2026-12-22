-- Processing worker role in the meta database (P001 S5, I1). Run as the
-- owner of the meta tables after every meta migration. The worker reads the
-- tenant registry, the migration versions it checks at startup and checkout
-- domains, and writes checkout references; it never sees the merchant API key
-- index or the tenant audit, and changes no tenant. The checkout tables exist
-- once the crypto configuration's meta migrations are applied.
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM metapus_worker;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM metapus_worker;
GRANT USAGE ON SCHEMA public TO metapus_worker;
GRANT SELECT ON tenants TO metapus_worker;
DO $$
DECLARE
    history record;
BEGIN
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO metapus_worker', current_database());
    FOR history IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename LIKE 'goose\_db\_version%' LOOP
        EXECUTE format('GRANT SELECT ON %I TO metapus_worker', history.tablename);
    END LOOP;
    IF to_regclass('public.checkout_domains') IS NOT NULL THEN
        GRANT SELECT ON checkout_domains TO metapus_worker;
        GRANT SELECT, INSERT, UPDATE, DELETE ON public_checkout_refs TO metapus_worker;
    END IF;
END $$;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO metapus_worker;
