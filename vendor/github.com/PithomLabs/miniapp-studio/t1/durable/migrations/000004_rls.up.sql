-- G2-06 step 4 (forced RLS, t1 durable): ENABLE+FORCE
-- row-level security with tenant_isolation policies on the
-- durable tables (tenant_id column), plus system-wide sweep
-- candidate functions owned by a dedicated least-privilege
-- role (miniapp_sweep_owner: NOLOGIN NOSUPERUSER NOBYPASSRLS,
-- narrow SELECT grants, fixed search_path; app roles receive
-- EXECUTE only — sweeps never gain table-wide bypass).
-- Migrator prerequisite: the applying role must be able to
-- SET ROLE to miniapp_sweep_owner (superuser or member) —
-- true for the disposable test superuser. NON-superuser
-- migrators (e.g. a Neon branch owner) are NOT automatic
-- members with SET: PG18 grants a CREATEROLE creator ADMIN
-- only (SET FALSE, INHERIT FALSE), so the migration grants
-- itself SET TRUE / INHERIT FALSE membership explicitly
-- below (G6 hosted finding, PG18 probe-verified).
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'miniapp_sweep_owner') THEN
    CREATE ROLE miniapp_sweep_owner NOLOGIN NOSUPERUSER NOBYPASSRLS;
  END IF;
END $$;

-- PG18 creator auto-membership is ADMIN-only (SET FALSE): grant
-- the applying role explicit SET TRUE / INHERIT FALSE membership
-- so the SET LOCAL ROLE below works for non-superuser migrators
-- (Neon branch owners) without inheriting sweep privileges
-- outside this migration. Superuser migrators: no-op grant.
GRANT miniapp_sweep_owner TO CURRENT_USER WITH SET TRUE, INHERIT FALSE;

ALTER TABLE durable_workflows ENABLE ROW LEVEL SECURITY;
ALTER TABLE durable_workflows FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON durable_workflows;
CREATE POLICY tenant_isolation ON durable_workflows
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE durable_steps ENABLE ROW LEVEL SECURITY;
ALTER TABLE durable_steps FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON durable_steps;
CREATE POLICY tenant_isolation ON durable_steps
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE durable_signals ENABLE ROW LEVEL SECURITY;
ALTER TABLE durable_signals FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON durable_signals;
CREATE POLICY tenant_isolation ON durable_signals
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

-- Sweep-select policies: ONLY the dedicated sweep owner role
-- may read across tenants, and only through the definer
-- functions below (app roles hold no direct grant path here).
DROP POLICY IF EXISTS sweep_select ON durable_workflows;
CREATE POLICY sweep_select ON durable_workflows
  FOR SELECT TO miniapp_sweep_owner USING (true);
DROP POLICY IF EXISTS sweep_select ON durable_signals;
CREATE POLICY sweep_select ON durable_signals
  FOR SELECT TO miniapp_sweep_owner USING (true);

GRANT SELECT ON durable_workflows, durable_steps, durable_signals TO miniapp_sweep_owner;
DO $$
BEGIN
  IF to_regclass('public.miniapp_wait_expiries') IS NOT NULL THEN
    EXECUTE 'GRANT SELECT ON miniapp_wait_expiries TO miniapp_sweep_owner';
    EXECUTE 'DROP POLICY IF EXISTS sweep_select ON miniapp_wait_expiries';
    EXECUTE 'CREATE POLICY sweep_select ON miniapp_wait_expiries FOR SELECT TO miniapp_sweep_owner USING (true)';
  END IF;
END $$;

-- System-wide sweep candidates (owner = sweep role; bodies
-- carry explicit predicates, no dynamic SQL). Functions live
-- in the sweep owner's own schema (no CREATE on public);
-- callers qualify names (miniapp_sweep.due_wakeups et al).
CREATE SCHEMA IF NOT EXISTS miniapp_sweep AUTHORIZATION miniapp_sweep_owner;
SET LOCAL ROLE miniapp_sweep_owner;
CREATE OR REPLACE FUNCTION miniapp_sweep.due_wakeups(p_now timestamptz, p_grace interval, p_limit int)
RETURNS TABLE(tenant_id text, id text, kind text, version text, status text,
  next_step int, attempts int, fence_generation bigint, input bytea,
  wait_chan text, wait_timer timestamptz, created_at timestamptz, updated_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = miniapp_sweep, public
AS $$
  SELECT w.tenant_id, w.id, w.kind, w.version, w.status, w.next_step,
    w.attempts, w.fence_generation, w.input, w.wait_chan, w.wait_timer,
    w.created_at, w.updated_at FROM durable_workflows w
  WHERE w.status = 'waiting'
    AND (w.wait_timer <= p_now OR EXISTS (
      SELECT 1 FROM durable_signals s
      WHERE s.tenant_id = w.tenant_id AND s.workflow_id = w.id
        AND NOT s.consumed AND s.created_at <= p_now - p_grace))
  ORDER BY w.wait_timer NULLS LAST, w.id ASC
  LIMIT p_limit
$$;
CREATE OR REPLACE FUNCTION miniapp_sweep.stuck_workflows(p_before timestamptz, p_limit int)
RETURNS TABLE(tenant_id text, id text, kind text, version text, status text,
  next_step int, attempts int, fence_generation bigint, input bytea,
  wait_chan text, wait_timer timestamptz, created_at timestamptz, updated_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = miniapp_sweep, public
AS $$
  SELECT w.tenant_id, w.id, w.kind, w.version, w.status, w.next_step,
    w.attempts, w.fence_generation, w.input, w.wait_chan, w.wait_timer,
    w.created_at, w.updated_at FROM durable_workflows w
  WHERE w.status = 'running' AND w.updated_at < p_before
  ORDER BY w.updated_at ASC, w.id ASC
  LIMIT p_limit
$$;
CREATE OR REPLACE FUNCTION miniapp_sweep.due_expiries(p_now timestamptz, p_limit int)
RETURNS TABLE(tenant_id text, operation text, flow_key text)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = miniapp_sweep, public
AS $$
BEGIN
  RETURN QUERY
  SELECT e.tenant_id, e.operation, e.flow_key
  FROM miniapp_wait_expiries e
  JOIN durable_workflows w ON w.tenant_id = e.tenant_id AND w.id = e.flow_key
  WHERE e.due <= p_now AND w.status = 'waiting'
  LIMIT p_limit;
END
$$;
RESET ROLE;

-- Canonical provisioning order (G2-06 F-01): application
-- roles are provisioned BEFORE migrations run (dbenv
-- EnsureLiveRole/EnsureClusterRoles in test lanes; Neon-side
-- provisioning in production). Grants below are
-- role-existence-guarded so applying this migration on a
-- fresh database without studio_app still SUCCEEDS; the
-- provisioning grant step (direct grants on existing
-- tables + default privileges for future tables) then
-- completes coverage — proven end-to-end by
-- TestFreshDBDurableLifecycle (runtime lane).
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'studio_app') THEN
    EXECUTE 'GRANT USAGE ON SCHEMA miniapp_sweep TO studio_app';
    EXECUTE 'GRANT EXECUTE ON FUNCTION miniapp_sweep.due_wakeups(timestamptz, interval, int) TO studio_app';
    EXECUTE 'GRANT EXECUTE ON FUNCTION miniapp_sweep.stuck_workflows(timestamptz, int) TO studio_app';
    EXECUTE 'GRANT EXECUTE ON FUNCTION miniapp_sweep.due_expiries(timestamptz, int) TO studio_app';
    EXECUTE 'ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT,INSERT,UPDATE,DELETE ON TABLES TO studio_app';
  END IF;
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'studio_app_test') THEN
    EXECUTE 'GRANT USAGE ON SCHEMA miniapp_sweep TO studio_app_test';
    EXECUTE 'GRANT EXECUTE ON FUNCTION miniapp_sweep.due_wakeups(timestamptz, interval, int) TO studio_app_test';
    EXECUTE 'GRANT EXECUTE ON FUNCTION miniapp_sweep.stuck_workflows(timestamptz, int) TO studio_app_test';
    EXECUTE 'GRANT EXECUTE ON FUNCTION miniapp_sweep.due_expiries(timestamptz, int) TO studio_app_test';
    EXECUTE 'ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT,INSERT,UPDATE,DELETE ON TABLES TO studio_app_test';
  END IF;
END $$;
