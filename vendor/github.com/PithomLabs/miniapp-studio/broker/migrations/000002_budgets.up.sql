-- 000002_budgets: hard cost budgets (G1-04). One row per
-- (tenant, scope): cap_minor + spent_minor in minor currency units
-- (integer, currency-agnostic). Scope is the cost-attribution key
-- (capability IDs today; provider rollups when G2 Mint attributes
-- spend). ABSENT ROW = UNBOUNDED (explicit adoption: existing
-- flows without budget rows keep working); present + spent >= cap
-- = HARD PAUSE (effect-time check holds, never sends).
-- Same shape as the sibling broker tables: tenant RLS (ENABLE +
-- FORCE), SELECT/INSERT/UPDATE to studio_app, never DELETE
-- (spend history is retained; nothing deletes).
CREATE TABLE studio.broker_budgets (
  tenant_id   TEXT NOT NULL,
  scope       TEXT NOT NULL CHECK (scope <> ''),
  cap_minor   BIGINT NOT NULL CHECK (cap_minor >= 0),
  spent_minor BIGINT NOT NULL DEFAULT 0 CHECK (spent_minor >= 0),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, scope)
);
CREATE POLICY tenant_isolation ON studio.broker_budgets
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));
ALTER TABLE studio.broker_budgets ENABLE ROW LEVEL SECURITY;
ALTER TABLE studio.broker_budgets FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT, UPDATE ON studio.broker_budgets TO studio_app;
