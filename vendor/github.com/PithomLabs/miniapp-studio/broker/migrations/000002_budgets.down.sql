-- Down migration for 000002_budgets: drops the budgets table.
-- Shared schema + roles are left in place (owned by the
-- harness/cluster, not this chain).
DROP TABLE IF EXISTS studio.broker_budgets;
