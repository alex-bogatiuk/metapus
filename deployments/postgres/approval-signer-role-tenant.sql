-- Approval signer role in one tenant database (P001 S5, I1). Run as the
-- owner of the tenant tables after every migration, in every tenant
-- database, like worker-role-tenant.sql. The approval signer
-- (CRYPTO_WORKER_ROLE=approval-signer) then connects as
-- metapus_approval_signer.
--
-- It reads what an intent is built from, except users, merchant keys and
-- automation credentials, and writes only:
--   * intents and approvals (new rows; an intent gets the policy server's
--     artifacts once);
--   * signing jobs: their lease, status and error, never the job itself;
--   * withdrawal and treasury documents: status, approved_at and updated_at,
--     when an approved intent publishes them;
--   * its own job records (sys_worker_jobs).
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM metapus_approval_signer;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM metapus_approval_signer;
GRANT USAGE ON SCHEMA public TO metapus_approval_signer;

DO $$
DECLARE
    t record;
    no_access text[] := ARRAY['sys_merchant_users', 'cat_merchant_api_keys', 'sys_automation_accounts'];
BEGIN
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO metapus_approval_signer', current_database());
    FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' LOOP
        IF t.tablename LIKE 'auth\_%' OR t.tablename = ANY (no_access) THEN
            CONTINUE;
        END IF;
        EXECUTE format('GRANT SELECT ON %I TO metapus_approval_signer', t.tablename);
    END LOOP;
END $$;

GRANT INSERT ON reg_money_movement_intents, reg_money_movement_approvals TO metapus_approval_signer;
GRANT UPDATE (risk_assessment_jws, policy_decision_jws, required_principals, matched_rule_ids, expires_at, updated_at)
    ON reg_money_movement_intents TO metapus_approval_signer;
GRANT UPDATE (status, attempts, next_attempt_at, lease_owner, lease_expires_at, last_error, completed_at)
    ON reg_money_movement_signing_jobs TO metapus_approval_signer;
GRANT UPDATE (status, approved_at, updated_at) ON doc_withdrawal_requests, doc_treasury_withdrawals TO metapus_approval_signer;
GRANT SELECT, INSERT, UPDATE ON sys_worker_jobs TO metapus_approval_signer;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO metapus_approval_signer;
