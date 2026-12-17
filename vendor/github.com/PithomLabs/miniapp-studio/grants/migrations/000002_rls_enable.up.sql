-- G2-06 (Neon enforcement): ENABLE row-level security on the two
-- grants registry/ceremony tables that migration 000001 created
-- with FORCE-without-ENABLE (preserved exactly at the time).
-- Tenant isolation was never relied upon for these tables: their
-- policies are role-scoped (TO studio_lookup, USING(true)) by
-- design — registry/ceremony rows are reachable only through the
-- definer oracle and ceremony functions, never directly by the
-- app role (which holds no grants on them). Enabling RLS closes
-- the FORCE-without-ENABLE asymmetry so every studio-schema
-- tenant table is uniformly ENABLE+FORCE (AGENTS.md invariant);
-- policy definitions are unchanged.
ALTER TABLE studio.workload_bindings ENABLE ROW LEVEL SECURITY;
ALTER TABLE studio.grant_ceremonies ENABLE ROW LEVEL SECURITY;
