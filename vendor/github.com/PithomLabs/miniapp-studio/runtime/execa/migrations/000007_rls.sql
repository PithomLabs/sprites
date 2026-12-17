-- G2-06 step 3 (forced RLS, runtime/execa): ENABLE+FORCE
-- row-level security with tenant_isolation policies on all
-- tenant-bearing execa tables. Policies read the
-- transaction-local app.tenant_id GUC armed by setupTx
-- (execa.go) before any protected statement; literal
-- tenant predicates retained as defense-in-depth.
ALTER TABLE miniapp_command_results ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_command_results FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_command_results;
CREATE POLICY tenant_isolation ON miniapp_command_results
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE miniapp_job_intake ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_job_intake FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_job_intake;
CREATE POLICY tenant_isolation ON miniapp_job_intake
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE miniapp_start_attribution ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_start_attribution FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_start_attribution;
CREATE POLICY tenant_isolation ON miniapp_start_attribution
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE miniapp_exec_refs ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_exec_refs FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_exec_refs;
CREATE POLICY tenant_isolation ON miniapp_exec_refs
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));
