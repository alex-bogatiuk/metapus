-- Approval signer role in the meta database (P001 S5, I1): it reads the
-- tenant registry and nothing else.
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM metapus_approval_signer;
GRANT USAGE ON SCHEMA public TO metapus_approval_signer;
DO $$
BEGIN
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO metapus_approval_signer', current_database());
END $$;
GRANT SELECT ON tenants TO metapus_approval_signer;
