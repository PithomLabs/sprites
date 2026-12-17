-- Down migration for 000001_broker. Shared schema is left in place.
DROP TABLE IF EXISTS studio.broker_leases;
DROP TABLE IF EXISTS studio.broker_credentials;
