-- Down migration for 000001_grants: drops functions first (they depend
-- on the tables), then tables. Shared schema + roles are left in place
-- (owned by the harness/cluster, not this chain).
DROP FUNCTION IF EXISTS studio.ceremony_consume(TEXT, TEXT, TEXT);
DROP FUNCTION IF EXISTS studio.ceremony_register(TEXT, TEXT, TEXT, TEXT, TEXT, TEXT, TEXT);
DROP FUNCTION IF EXISTS studio.grant_subject_check(TEXT, TEXT, TEXT);
DROP TABLE IF EXISTS studio.grant_ceremonies;
DROP TABLE IF EXISTS studio.capability_grants;
DROP TABLE IF EXISTS studio.workload_bindings;
DROP TABLE IF EXISTS studio.operators;
