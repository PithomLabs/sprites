-- Revert G2-06 durable RLS + sweep functions (step 4).
DROP FUNCTION IF EXISTS miniapp_sweep.due_expiries(timestamptz, int);
DROP FUNCTION IF EXISTS miniapp_sweep.stuck_workflows(timestamptz, int);
DROP FUNCTION IF EXISTS miniapp_sweep.due_wakeups(timestamptz, interval, int);
DROP POLICY IF EXISTS sweep_select ON durable_signals;
DROP POLICY IF EXISTS sweep_select ON durable_workflows;
DROP POLICY IF EXISTS tenant_isolation ON durable_signals;
DROP POLICY IF EXISTS tenant_isolation ON durable_steps;
DROP POLICY IF EXISTS tenant_isolation ON durable_workflows;
ALTER TABLE durable_signals NO FORCE ROW LEVEL SECURITY;
ALTER TABLE durable_signals DISABLE ROW LEVEL SECURITY;
ALTER TABLE durable_steps NO FORCE ROW LEVEL SECURITY;
ALTER TABLE durable_steps DISABLE ROW LEVEL SECURITY;
ALTER TABLE durable_workflows NO FORCE ROW LEVEL SECURITY;
ALTER TABLE durable_workflows DISABLE ROW LEVEL SECURITY;
-- Role miniapp_sweep_owner intentionally retained (roles are
-- cluster-level; dropping could break other databases).
