-- 000001_receipts: audit-ledger privileges for the application role.
--
-- Transcribed for v0.2.0 G0/A2 from store/migrations 000002 (audit_events
-- DML grant), 000005 (USAGE on schema app), 000006 (audit_events_id_seq),
-- and 000054 (append-only narrowing). Net effect preserved EXACTLY:
-- studio_app holds SELECT + INSERT on app.audit_events (never UPDATE or
-- DELETE — history is append-only) plus USAGE/SELECT on its id sequence.
--
-- This chain creates NO tables: app.* objects are framework-owned (the
-- miniapp baseline, applied before any Studio chain). It carries only the
-- Studio-side privilege grants the baseline does not include.
--
-- Deliberately NOT transcribed: the audit hash-chain machinery
-- (000062/000064/000065: audit_chain_head, verify links) — zero surviving
-- readers or writers reference it (verified: no Go or test reference in
-- receipts, grants, broker, cmd, or runtime).
--
-- Prerequisites (fail loudly, naming the missing invariant):
--   1. Framework baseline applied (app.audit_events exists).
--   2. Application role pre-provisioned (studio_app exists).

DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'studio_app') THEN
    RAISE EXCEPTION 'precondition failed: studio_app missing (provision the application role before this chain runs)';
  END IF;
  IF to_regclass('app.audit_events') IS NULL THEN
    RAISE EXCEPTION 'precondition failed: app.audit_events missing (apply the framework baseline before this chain runs)';
  END IF;
END $$;

-- Name resolution only (from 000005); table access stays the grant set below.
GRANT USAGE ON SCHEMA app TO studio_app;

-- Append-only ledger access (net of 000002 + 000054): the audit service
-- performs INSERT and SELECT only; no UPDATE/DELETE exists anywhere.
GRANT SELECT, INSERT ON app.audit_events TO studio_app;

-- Sequence advance for audit_events.id (BIGSERIAL; from 000006): table
-- privileges alone cannot advance it. Least privilege: exactly this
-- sequence, nothing else.
GRANT USAGE, SELECT ON SEQUENCE app.audit_events_id_seq TO studio_app;

-- Postconditions (from 000054): the append-only shape must hold exactly.
DO $$ BEGIN
  IF NOT has_table_privilege('studio_app', 'app.audit_events', 'SELECT') THEN
    RAISE EXCEPTION 'postcondition failed: studio_app lost audit_events SELECT';
  END IF;
  IF NOT has_table_privilege('studio_app', 'app.audit_events', 'INSERT') THEN
    RAISE EXCEPTION 'postcondition failed: studio_app lost audit_events INSERT';
  END IF;
  IF has_table_privilege('studio_app', 'app.audit_events', 'UPDATE') THEN
    RAISE EXCEPTION 'postcondition failed: studio_app retains audit_events UPDATE';
  END IF;
  IF has_table_privilege('studio_app', 'app.audit_events', 'DELETE') THEN
    RAISE EXCEPTION 'postcondition failed: studio_app retains audit_events DELETE';
  END IF;
END $$;
