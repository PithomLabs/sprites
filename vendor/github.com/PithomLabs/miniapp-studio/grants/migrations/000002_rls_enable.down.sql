-- Revert G2-06 RLS enablement (restores 000001's FORCE-only state).
ALTER TABLE studio.workload_bindings DISABLE ROW LEVEL SECURITY;
ALTER TABLE studio.grant_ceremonies DISABLE ROW LEVEL SECURITY;
