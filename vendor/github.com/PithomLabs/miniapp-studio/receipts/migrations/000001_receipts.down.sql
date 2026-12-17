-- Down migration for 000001_receipts: revokes the audit-ledger
-- privileges. Framework-owned objects (schema, table, sequence) are
-- left in place (owned by the baseline, not this chain).
REVOKE USAGE, SELECT ON SEQUENCE app.audit_events_id_seq FROM studio_app;
REVOKE SELECT, INSERT ON app.audit_events FROM studio_app;
REVOKE USAGE ON SCHEMA app FROM studio_app;
