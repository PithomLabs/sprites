-- G2-06 step 2 (forced RLS, runtime/fx): ENABLE+FORCE row-level
-- security with tenant_isolation policies on the tenant-bearing
-- fx tables. Policies read the transaction-local app.tenant_id
-- GUC armed by grantstore/authorize/dispatch before any
-- protected statement (literal tenant predicates retained as
-- defense-in-depth).
-- Exempt (documented): miniapp_fx_rate / miniapp_fx_conc /
-- miniapp_fx_slots carry scope strings (tenant-prefixed in Go),
-- no tenant column; miniapp_effect_grants_quarantine is a
-- pre-tenancy snapshot with no tenant column. Access to exempt
-- tables is bounded by app-role grants, not tenant policies.
ALTER TABLE miniapp_effect_grants ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_effect_grants FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_effect_grants;
CREATE POLICY tenant_isolation ON miniapp_effect_grants
  USING (tenant = current_setting('app.tenant_id', true))
  WITH CHECK (tenant = current_setting('app.tenant_id', true));

ALTER TABLE miniapp_effect_attempt_authz ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_effect_attempt_authz FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_effect_attempt_authz;
CREATE POLICY tenant_isolation ON miniapp_effect_attempt_authz
  USING (tenant = current_setting('app.tenant_id', true))
  WITH CHECK (tenant = current_setting('app.tenant_id', true));

ALTER TABLE miniapp_fx_dispatch ENABLE ROW LEVEL SECURITY;
ALTER TABLE miniapp_fx_dispatch FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON miniapp_fx_dispatch;
CREATE POLICY tenant_isolation ON miniapp_fx_dispatch
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));
