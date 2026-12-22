-- Approval signer role in the meta database (P001 S5, I1): it reads the
-- tenant registry and the migration versions it checks at startup, and
-- nothing else.
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM metapus_approval_signer;
GRANT USAGE ON SCHEMA public TO metapus_approval_signer;
DO $$
DECLARE
    history record;
BEGIN
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO metapus_approval_signer', current_database());
    FOR history IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename LIKE 'goose\_db\_version%' LOOP
        EXECUTE format('GRANT SELECT ON %I TO metapus_approval_signer', history.tablename);
    END LOOP;
END $$;
GRANT SELECT ON tenants TO metapus_approval_signer;
