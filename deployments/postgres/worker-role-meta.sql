-- Processing worker role in the meta database (P001 S5, I1). Run as the
-- owner of the meta tables after every meta migration. The worker reads the
-- tenant registry and checkout domains and writes checkout references; it
-- never sees the merchant API key index or the tenant audit, and changes no
-- tenant.
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM metapus_worker;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM metapus_worker;
GRANT USAGE ON SCHEMA public TO metapus_worker;
DO $$
BEGIN
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO metapus_worker', current_database());
END $$;
GRANT SELECT ON tenants, checkout_domains TO metapus_worker;
GRANT SELECT, INSERT, UPDATE, DELETE ON public_checkout_refs TO metapus_worker;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO metapus_worker;
