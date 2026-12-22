-- Processing worker role in one tenant database (P001 S5, I1).
-- Run as the owner of the tenant tables after every migration, in every
-- tenant database. Create the login role once per cluster:
--   CREATE ROLE metapus_worker LOGIN PASSWORD '<secret>';
-- The worker then connects as metapus_worker (TENANT_DB_USER).
--
-- Nothing is granted on all tables at once: every table gets an explicit
-- grant from the loop below, and the tables listed here get less or none.
--   * no access at all: auth_*, merchant users, merchant API keys, automation
--     accounts (credentials);
--   * read only: withdrawal and treasury addresses, refund destinations,
--     tokens, networks, merchants, RPC endpoints, approval signing jobs,
--     the migration versions;
--   * the event log: append and read, never change or delete, and without the
--     values of access settings (column changes), which only their history shows;
--   * withdrawal and treasury documents: read, and UPDATE only of status and
--     settlement columns, never of the merchant, token, amount, destination,
--     source or approval.
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM metapus_worker; -- views too
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM metapus_worker;
GRANT USAGE ON SCHEMA public TO metapus_worker;

DO $$
DECLARE
    t record;
    c record;
    no_access text[] := ARRAY['sys_merchant_users', 'cat_merchant_api_keys', 'sys_automation_accounts'];
    read_only text[] := ARRAY['reg_withdrawal_addresses', 'reg_treasury_withdrawal_addresses',
        'reg_crypto_receipt_refund_destinations', 'cat_tokens', 'cat_blockchain_networks', 'cat_merchants',
        'sys_crypto_rpc_endpoints'];
    documents text[] := ARRAY['doc_withdrawal_requests', 'doc_treasury_withdrawals'];
    protected text[] := ARRAY['id', 'number', 'date', 'basis_type', 'basis_id', 'merchant_id', 'token_id', 'amount',
        'dest_address', 'address_id', 'source_wallet_id', 'risk_class', 'purpose', 'receipt_id', 'created_at',
        'created_by', 'approved_by', 'approved_at'];
BEGIN
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO metapus_worker', current_database());
    FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' LOOP
        IF t.tablename LIKE 'auth\_%' OR t.tablename = ANY (no_access) THEN
            CONTINUE;
        ELSIF t.tablename = ANY (read_only) OR t.tablename LIKE 'reg\_money\_movement\_signing\_jobs%'
              OR t.tablename LIKE 'goose\_db\_version%' THEN
            EXECUTE format('GRANT SELECT ON %I TO metapus_worker', t.tablename);
        ELSIF t.tablename LIKE 'sys\_event\_log%' THEN
            EXECUTE format('GRANT INSERT ON %I TO metapus_worker', t.tablename);
            FOR c IN SELECT column_name FROM information_schema.columns
                     WHERE table_schema = 'public' AND table_name = t.tablename AND column_name <> 'changes' LOOP
                EXECUTE format('GRANT SELECT (%I) ON %I TO metapus_worker', c.column_name, t.tablename);
            END LOOP;
        ELSIF t.tablename = ANY (documents) THEN
            EXECUTE format('GRANT SELECT ON %I TO metapus_worker', t.tablename);
            FOR c IN SELECT column_name FROM information_schema.columns
                     WHERE table_schema = 'public' AND table_name = t.tablename AND column_name <> ALL (protected) LOOP
                EXECUTE format('GRANT UPDATE (%I) ON %I TO metapus_worker', c.column_name, t.tablename);
            END LOOP;
        ELSE
            EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO metapus_worker', t.tablename);
        END IF;
    END LOOP;
    -- Views read with their owner's rights, so a view is granted (read only)
    -- only when none of the tables behind it is closed to the worker. The AML
    -- planning reads crypto_aml_pool_runtime, crypto_aml_batch_usage and the
    -- other crypto_aml_* views.
    FOR t IN SELECT viewname AS tablename FROM pg_views WHERE schemaname = 'public' LOOP
        IF NOT EXISTS (SELECT 1 FROM information_schema.view_table_usage u
                       WHERE u.view_schema = 'public' AND u.view_name = t.tablename
                         AND (u.table_name LIKE 'auth\_%' OR u.table_name = ANY (no_access))) THEN
            EXECUTE format('GRANT SELECT ON %I TO metapus_worker', t.tablename);
        END IF;
    END LOOP;
END $$;

-- The token-identity trigger marks a token as used when the worker records a
-- movement; that flag is the only token column the worker may change.
GRANT UPDATE (financial_identity_locked) ON cat_tokens TO metapus_worker;
-- Row locks need UPDATE on one column: posting holds the network's row
-- (FOR SHARE) so its confirmations cannot change under it, and webhook
-- delivery takes one merchant at a time (FOR UPDATE OF m). updated_at is
-- the column that lets the worker lock them and changes nothing it reads.
GRANT UPDATE (updated_at) ON cat_blockchain_networks TO metapus_worker;
GRANT UPDATE (updated_at) ON cat_merchants TO metapus_worker;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO metapus_worker;
