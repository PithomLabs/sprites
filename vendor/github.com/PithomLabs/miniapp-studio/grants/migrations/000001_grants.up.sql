-- 000001_grants: capability-grant + ceremony + subject-registry schema.
--
-- Transcribed for v0.2.0 G0 from store/migrations 000001 (lookup role),
-- 000002 (operators), 000050 (workload_bindings), 000052 (capability_grants
-- + grant_subject_check), 000053 (grant_ceremonies + ceremony functions).
-- Verified byte-equivalent to the applied v65 schema by pgutil's golden
-- equivalence test, EXCEPT the deliberately dropped control-plane objects:
--   * operators_reactivation_revoke trigger + invitation_reactivation_revoke
--     (invitation lifecycle died with invite/; zero grants/broker references;
--     operator reactivation has no v0.2.0 consumer).
--   * workload identity issuance functions + workload_identities table
--     (session/token machinery died with store/sessions; grants issuance
--     needs only the bindings registry rows, seeded directly in tests and
--     provisioned out-of-band in production per the G2 runbook).
-- RLS/FORCE/policy/grant shape preserved EXACTLY as applied (including
-- FORCE-without-ENABLE where the live schema has it); the equivalence test
-- pins every flag. No FKs exist among these tables (verified live).

CREATE SCHEMA IF NOT EXISTS studio;

-- Lookup role (from 000001): owns SECURITY DEFINER functions, cannot log
-- in, cannot bypass RLS. studio_app is provisioned out of band by the
-- harness/operator BEFORE this chain runs (same order as provisionRunDB +
-- template setup); the GRANTs below fail loudly if it is missing.
-- (v0.2.0 G0/A2: creation moved ahead of the first GRANT naming the
-- role — the merged file is self-contained now that no earlier chain
-- pre-creates the cluster-global role.)
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'studio_lookup') THEN
    CREATE ROLE studio_lookup WITH NOLOGIN NOBYPASSRLS;
  END IF;
END $$;

-- Canonical SET-capability repair (from 000001): the migrating owner needs
-- SET on studio_lookup for the function-ACL dances below. Membership
-- existence is NOT the invariant; effective SET capability is (proven live).
GRANT studio_lookup TO SESSION_USER
    WITH ADMIN FALSE, INHERIT FALSE, SET TRUE;

DO $$ BEGIN
  IF NOT pg_has_role(session_user, 'studio_lookup', 'SET') THEN
    RAISE EXCEPTION 'postcondition failed: migration principal cannot SET ROLE studio_lookup';
  END IF;
END $$;

-- Schema privileges (from 000002/000003): table/function privileges are
-- useless without USAGE on the containing schema (000003 fixed exactly
-- this 42501). lookup needs UC (function owner + SECURITY DEFINER name
-- resolution); app needs U (runtime access). No PUBLIC grants, ever.
GRANT USAGE ON SCHEMA studio TO studio_app, studio_lookup;
GRANT CREATE ON SCHEMA studio TO studio_lookup;
DO $$ BEGIN
  IF NOT has_schema_privilege('studio_lookup', 'studio', 'CREATE') THEN
    RAISE EXCEPTION 'precondition failed: studio_lookup lacks CREATE on schema studio';
  END IF;
END $$;

-- Subject registries (operators from 000002; workload_bindings from 000050).
-- Pre-provisioned identities: rows are written out-of-band (tests seed
-- directly; production provisions via the G2 runbook), never by studio_app.
CREATE TABLE IF NOT EXISTS studio.operators (
  tenant_id  TEXT NOT NULL,
  binding_id TEXT NOT NULL,
  active     BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, binding_id)
);

CREATE TABLE IF NOT EXISTS studio.workload_bindings (
  tenant_id  TEXT NOT NULL,
  binding_id TEXT NOT NULL,
  active     BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, binding_id)
);

CREATE POLICY operator_lookup_only ON studio.operators
  FOR SELECT TO studio_lookup USING (true);
CREATE POLICY operator_manage ON studio.operators
  TO studio_lookup USING (true) WITH CHECK (true);
ALTER TABLE studio.operators ENABLE ROW LEVEL SECURITY;
ALTER TABLE studio.operators FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT, DELETE, UPDATE ON studio.operators TO studio_lookup;

CREATE POLICY workload_binding_lookup_only ON studio.workload_bindings
  FOR SELECT TO studio_lookup USING (true);
CREATE POLICY workload_binding_manage ON studio.workload_bindings
  FOR ALL TO studio_lookup USING (true) WITH CHECK (true);
ALTER TABLE studio.workload_bindings FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT, UPDATE ON studio.workload_bindings TO studio_lookup;

-- K2 capability grants (from 000052). The grant is the kernel's
-- authorization atom: subject × object × operations × lifecycle × expiry.
-- Lifecycle: pending → active → revoking → revoked, plus pending → revoked
-- (deny path). Only active authorizes. Expiry is evaluated against database
-- time (now()), never caller clocks. Transitions are optimistic
-- (version-guarded); concurrent double-transitions fail closed.
--
-- No NUL-byte CHECK clauses: chr(0) cannot even be evaluated by
-- PostgreSQL (it raises "null character not permitted" itself), so
-- such a clause breaks every INSERT. NUL defense is Go-side
-- fail-fast (grants.checkRef) plus the text type's native input
-- rejection (fail closed) — no constraint needed.
CREATE TABLE studio.capability_grants (
  tenant_id    TEXT NOT NULL,
  id           TEXT NOT NULL,
  subject_type TEXT NOT NULL,
  subject_id   TEXT NOT NULL,
  object       TEXT NOT NULL CHECK (object <> '' AND length(object) <= 256),
  operations   TEXT[] NOT NULL,
  state        TEXT NOT NULL DEFAULT 'pending',
  expires_at   TIMESTAMPTZ,
  ceremony_ref TEXT NOT NULL DEFAULT '',
  created_by   TEXT NOT NULL DEFAULT '',
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  revoked_at   TIMESTAMPTZ,
  version      BIGINT NOT NULL DEFAULT 1,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT capability_grants_subject CHECK (subject_type IN ('operator', 'service', 'workload')),
  CONSTRAINT capability_grants_subject_id CHECK (subject_id <> '' AND length(subject_id) <= 256),
  CONSTRAINT capability_grants_ops CHECK (array_length(operations, 1) >= 1),
  CONSTRAINT capability_grants_state CHECK (state IN ('pending', 'active', 'revoking', 'revoked')),
  CONSTRAINT capability_grants_version CHECK (version >= 1)
);
CREATE INDEX capability_grants_subject_idx ON studio.capability_grants (tenant_id, subject_type, subject_id, state);
CREATE POLICY tenant_isolation ON studio.capability_grants
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));
ALTER TABLE studio.capability_grants ENABLE ROW LEVEL SECURITY;
ALTER TABLE studio.capability_grants FORCE ROW LEVEL SECURITY;
-- App role: full lifecycle minus DELETE (terminal rows are retained
-- audit history; nothing ever deletes a grant).
GRANT SELECT, INSERT, UPDATE ON studio.capability_grants TO studio_app;

-- Subject existence oracle (from 000052, SECURITY DEFINER): grants may only
-- name subjects that exist, are active, and belong to the same tenant.
-- Operators and workloads resolve against their binding tables;
-- service identities have no queryable registry yet, so the oracle
-- answers FALSE for services and issuance refuses them loudly
-- (fail-closed; a service registry is future work, not silent trust).
CREATE OR REPLACE FUNCTION studio.grant_subject_check(p_subject_type TEXT, p_tenant_id TEXT, p_subject_id TEXT)
RETURNS BOOLEAN
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = studio
AS $$
  SELECT CASE p_subject_type
    WHEN 'operator' THEN EXISTS (
      SELECT 1 FROM studio.operators AS o
      WHERE o.tenant_id = p_tenant_id AND o.binding_id = p_subject_id AND o.active
    )
    WHEN 'workload' THEN EXISTS (
      SELECT 1 FROM studio.workload_bindings AS b
      WHERE b.tenant_id = p_tenant_id AND b.binding_id = p_subject_id AND b.active
    )
    ELSE false
  END
$$;
ALTER FUNCTION studio.grant_subject_check(TEXT, TEXT, TEXT) OWNER TO studio_lookup;
SET ROLE studio_lookup;
REVOKE ALL ON FUNCTION studio.grant_subject_check(TEXT, TEXT, TEXT) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION studio.grant_subject_check(TEXT, TEXT, TEXT) TO studio_app;
RESET ROLE;
DO $$ BEGIN
  IF has_function_privilege('public', 'studio.grant_subject_check(text,text,text)', 'EXECUTE') THEN
    RAISE EXCEPTION 'postcondition failed: PUBLIC EXECUTE on grant_subject_check';
  END IF;
  IF NOT has_function_privilege('studio_app', 'studio.grant_subject_check(text,text,text)', 'EXECUTE') THEN
    RAISE EXCEPTION 'postcondition failed: studio_app lacks grant_subject_check EXECUTE';
  END IF;
END $$;

-- K2-H2 ceremony ledger (from 000053; grant-bound single-use activation
-- evidence). Activation ceremonies are registered through a privileged path
-- and consumed atomically inside Activate's transaction. The application
-- role has ZERO table privileges here: it may only EXECUTE ceremony_consume,
-- which verifies tenant, grant binding, purpose, and single-use state and
-- consumes in one locked step. Registration is owner-only.
--
-- Threat model: a forged or substituted ceremony_ref must fail by
-- privilege or by verification, never by convention. Fingerprint
-- binds (purpose, tenant, grant); Activate recomputes and compares
-- it (constant-time in Go) after consume; any mismatch rolls the
-- whole activation back, leaving the ceremony unconsumed.
CREATE TABLE studio.grant_ceremonies (
  id           TEXT NOT NULL PRIMARY KEY,
  tenant_id    TEXT NOT NULL,
  grant_id     TEXT NOT NULL,
  actor        TEXT NOT NULL,
  purpose      TEXT NOT NULL,
  fingerprint  TEXT NOT NULL,
  approval_ref TEXT NOT NULL DEFAULT '',
  consumed_at  TIMESTAMPTZ,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT grant_ceremonies_id CHECK (id <> '' AND length(id) <= 256),
  CONSTRAINT grant_ceremonies_tenant CHECK (tenant_id <> '' AND length(tenant_id) <= 256),
  CONSTRAINT grant_ceremonies_grant CHECK (grant_id <> '' AND length(grant_id) <= 256),
  CONSTRAINT grant_ceremonies_actor CHECK (actor <> '' AND length(actor) <= 256),
  CONSTRAINT grant_ceremonies_purpose CHECK (purpose <> '' AND length(purpose) <= 64),
  CONSTRAINT grant_ceremonies_fingerprint CHECK (fingerprint <> '' AND length(fingerprint) <= 256)
);
CREATE INDEX grant_ceremonies_grant_idx ON studio.grant_ceremonies (tenant_id, grant_id);

-- Narrow lookup-role policies: registration (INSERT), verification
-- reads (SELECT), single-use marking (consumed_at only). No policy
-- grants the application role any ledger access.
CREATE POLICY ceremony_lookup_only ON studio.grant_ceremonies
  FOR SELECT TO studio_lookup USING (true);
CREATE POLICY ceremony_register_only ON studio.grant_ceremonies
  FOR INSERT TO studio_lookup WITH CHECK (true);
CREATE POLICY ceremony_consume_only ON studio.grant_ceremonies
  FOR UPDATE TO studio_lookup USING (true) WITH CHECK (true);
ALTER TABLE studio.grant_ceremonies FORCE ROW LEVEL SECURITY;

GRANT SELECT, INSERT ON studio.grant_ceremonies TO studio_lookup;
GRANT UPDATE (consumed_at) ON studio.grant_ceremonies TO studio_lookup;

-- Privileged registration (owner-only): validates shape, pins the
-- binding, records provenance.
CREATE OR REPLACE FUNCTION studio.ceremony_register(
  p_id TEXT, p_tenant_id TEXT, p_grant_id TEXT, p_actor TEXT,
  p_purpose TEXT, p_fingerprint TEXT, p_approval_ref TEXT)
RETURNS TEXT
LANGUAGE sql VOLATILE SECURITY DEFINER
SET search_path = studio
AS $$
  INSERT INTO studio.grant_ceremonies AS c
    (id, tenant_id, grant_id, actor, purpose, fingerprint, approval_ref)
  SELECT p_id, p_tenant_id, p_grant_id, p_actor, p_purpose, p_fingerprint, p_approval_ref
  WHERE p_id <> '' AND length(p_id) <= 256
    AND p_tenant_id <> '' AND length(p_tenant_id) <= 256
    AND p_grant_id <> '' AND length(p_grant_id) <= 256
    AND p_actor <> '' AND length(p_actor) <= 256
    AND p_purpose <> '' AND length(p_purpose) <= 64
    AND p_fingerprint <> '' AND length(p_fingerprint) <= 256
    AND length(p_approval_ref) <= 256
  RETURNING c.id
$$;
ALTER FUNCTION studio.ceremony_register(TEXT, TEXT, TEXT, TEXT, TEXT, TEXT, TEXT) OWNER TO studio_lookup;
-- k2-neon/k2-neon2 fix: EVERY function-ACL statement on a transferred
-- function must execute AS the function owner. A bare-migrator REVOKE is
-- silently ineffective; a bare GRANT fails loudly with 42501 once PUBLIC
-- is gone. Both statements below run inside SET ROLE studio_lookup.
-- SET ROLE does not change session_user, so the dynamic grant still
-- targets the migrating owner, not studio_lookup.
SET ROLE studio_lookup;
REVOKE ALL ON FUNCTION studio.ceremony_register(TEXT, TEXT, TEXT, TEXT, TEXT, TEXT, TEXT) FROM PUBLIC;
DO $$ BEGIN
  EXECUTE format('GRANT EXECUTE ON FUNCTION studio.ceremony_register(TEXT, TEXT, TEXT, TEXT, TEXT, TEXT, TEXT) TO %I', session_user);
END $$;
RESET ROLE;

-- Atomic verify-and-consume (application-executable): locks the
-- ceremony row, checks tenant/grant/purpose/single-use, marks
-- consumed. Returns 'ok:<fingerprint>' or a machine reason:
-- unknown | consumed | tenant | grant | purpose. The FOR UPDATE lock
-- makes concurrent consumption serialize: the loser re-reads the
-- winner's consumed_at and reports 'consumed', never double-spend.
CREATE OR REPLACE FUNCTION studio.ceremony_consume(
  p_tenant_id TEXT, p_grant_id TEXT, p_ceremony_id TEXT)
RETURNS TEXT
LANGUAGE sql VOLATILE SECURITY DEFINER
SET search_path = studio
AS $$
  WITH target AS (
    SELECT c.tenant_id, c.grant_id, c.purpose, c.fingerprint, c.consumed_at
    FROM studio.grant_ceremonies AS c
    WHERE c.id = p_ceremony_id
    FOR UPDATE
  ),
  upd AS (
    UPDATE studio.grant_ceremonies AS c SET consumed_at = now()
    FROM target AS t
    WHERE c.id = p_ceremony_id
      AND t.tenant_id = p_tenant_id
      AND t.grant_id = p_grant_id
      AND t.purpose = 'grant-activate'
      AND t.consumed_at IS NULL
    RETURNING c.fingerprint
  )
  SELECT CASE
    WHEN (SELECT count(*) FROM upd) = 1 THEN 'ok:' || (SELECT fingerprint FROM upd)
    WHEN NOT EXISTS (SELECT 1 FROM target) THEN 'unknown'
    WHEN (SELECT consumed_at FROM target) IS NOT NULL THEN 'consumed'
    WHEN (SELECT tenant_id FROM target) <> p_tenant_id THEN 'tenant'
    WHEN (SELECT grant_id FROM target) <> p_grant_id THEN 'grant'
    ELSE 'purpose'
  END
$$;
ALTER FUNCTION studio.ceremony_consume(TEXT, TEXT, TEXT) OWNER TO studio_lookup;
SET ROLE studio_lookup;
REVOKE ALL ON FUNCTION studio.ceremony_consume(TEXT, TEXT, TEXT) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION studio.ceremony_consume(TEXT, TEXT, TEXT) TO studio_app;
RESET ROLE;

DO $$ BEGIN
  IF has_function_privilege('public', 'studio.ceremony_register(text,text,text,text,text,text,text)', 'EXECUTE') THEN
    RAISE EXCEPTION 'postcondition failed: PUBLIC EXECUTE on ceremony_register';
  END IF;
  IF has_function_privilege('public', 'studio.ceremony_consume(text,text,text)', 'EXECUTE') THEN
    RAISE EXCEPTION 'postcondition failed: PUBLIC EXECUTE on ceremony_consume';
  END IF;
  IF NOT has_function_privilege('studio_app', 'studio.ceremony_consume(text,text,text)', 'EXECUTE') THEN
    RAISE EXCEPTION 'postcondition failed: studio_app lacks ceremony_consume EXECUTE';
  END IF;
  IF has_function_privilege('studio_app', 'studio.ceremony_register(text,text,text,text,text,text,text)', 'EXECUTE') THEN
    RAISE EXCEPTION 'postcondition failed: studio_app holds ceremony_register EXECUTE';
  END IF;
  -- k2-neon2: the dynamic owner grant above must have taken effect
  -- (this DO block runs as the migrator post-RESET, so session_user
  -- is the migrating owner — the RegisterCeremony caller).
  IF NOT has_function_privilege(session_user, 'studio.ceremony_register(text,text,text,text,text,text,text)', 'EXECUTE') THEN
    RAISE EXCEPTION 'postcondition failed: migrating owner lacks ceremony_register EXECUTE';
  END IF;
END $$;
