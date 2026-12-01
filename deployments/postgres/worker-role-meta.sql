-- Processing worker role in the meta database (P001 S5, I1). Run as the
-- owner of the meta tables after every meta migration. The worker reads the
-- tenant registry and writes checkout references; it never sees the merchant
-- API key index.
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM metapus_worker;
GRANT USAGE ON SCHEMA public TO metapus_worker;
DO $$
DECLARE t record;
BEGIN
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO metapus_worker', current_database());
    FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'merchant_api_key_index' LOOP
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO metapus_worker', t.tablename);
    END LOOP;
END $$;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO metapus_worker;
