-- G2-06 step 3 (forced RLS, runtime/execb): ENABLE+FORCE
-- row-level security with tenant_isolation policies on all
-- tenant-bearing execb tables. Policies read the
-- transaction-local app.tenant_id GUC armed by setupTaskTx
-- et al. before any protected statement; literal tenant
-- predicates retained as defense-in-depth. Step markers use
-- column `tenant`; the rest use `tenant_id`.
ALTER TABLE miniapp_step_markers ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_step_markers FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_step_markers;
CREATE POLICY tenant_isolation ON miniapp_step_markers
  USING (tenant = current_setting('app.tenant_id', true))
  WITH CHECK (tenant = current_setting('app.tenant_id', true));

ALTER TABLE miniapp_delivery_identities ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_delivery_identities FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_delivery_identities;
CREATE POLICY tenant_isolation ON miniapp_delivery_identities
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE miniapp_approval_bindings ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_approval_bindings FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_approval_bindings;
CREATE POLICY tenant_isolation ON miniapp_approval_bindings
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE miniapp_version_adoptions ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_version_adoptions FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_version_adoptions;
CREATE POLICY tenant_isolation ON miniapp_version_adoptions
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE miniapp_wait_expiries ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_wait_expiries FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_wait_expiries;
CREATE POLICY tenant_isolation ON miniapp_wait_expiries
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));

ALTER TABLE miniapp_approval_accepts ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_approval_accepts FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_approval_accepts;
CREATE POLICY tenant_isolation ON miniapp_approval_accepts
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));
