-- G2-06 step 1 (forced RLS, kernel pilot): ENABLE+FORCE row-level
-- security with tenant_isolation policies on all tenant-bearing
-- kernel tables. Kernel columns are named `tenant` (not
-- tenant_id); policies read the transaction-local app.tenant_id
-- GUC armed by pgstore before any protected statement.
-- kernel_schema_migrations carries no tenant column (exempt:
-- migrator-owned version table, access bounded by role grants).
ALTER TABLE kernel_audit_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE kernel_audit_events FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON kernel_audit_events
  USING (tenant = current_setting('app.tenant_id', true))
  WITH CHECK (tenant = current_setting('app.tenant_id', true));

ALTER TABLE kernel_idempotency ENABLE ROW LEVEL SECURITY;
ALTER TABLE kernel_idempotency FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON kernel_idempotency
  USING (tenant = current_setting('app.tenant_id', true))
  WITH CHECK (tenant = current_setting('app.tenant_id', true));

ALTER TABLE kernel_effects ENABLE ROW LEVEL SECURITY;
ALTER TABLE kernel_effects FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON kernel_effects
  USING (tenant = current_setting('app.tenant_id', true))
  WITH CHECK (tenant = current_setting('app.tenant_id', true));

ALTER TABLE kernel_attempts ENABLE ROW LEVEL SECURITY;
ALTER TABLE kernel_attempts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON kernel_attempts
  USING (tenant = current_setting('app.tenant_id', true))
  WITH CHECK (tenant = current_setting('app.tenant_id', true));

ALTER TABLE kernel_receipts ENABLE ROW LEVEL SECURITY;
ALTER TABLE kernel_receipts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON kernel_receipts
  USING (tenant = current_setting('app.tenant_id', true))
  WITH CHECK (tenant = current_setting('app.tenant_id', true));

ALTER TABLE kernel_cursors ENABLE ROW LEVEL SECURITY;
ALTER TABLE kernel_cursors FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON kernel_cursors
  USING (tenant = current_setting('app.tenant_id', true))
  WITH CHECK (tenant = current_setting('app.tenant_id', true));

ALTER TABLE kernel_tick_controls ENABLE ROW LEVEL SECURITY;
ALTER TABLE kernel_tick_controls FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON kernel_tick_controls
  USING (tenant = current_setting('app.tenant_id', true))
  WITH CHECK (tenant = current_setting('app.tenant_id', true));
