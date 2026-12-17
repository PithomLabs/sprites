-- 000001_broker: credential + lease tables.
--
-- Transcribed for v0.2.0 G0 from store/migrations 000028 (tables) and
-- 000032 (version columns + DELETE tightening), folded into the CREATE
-- TABLE form (fresh chain: no backfill step exists or is needed).
-- Verified byte-equivalent to the applied v65 schema by pgutil's golden
-- equivalence test. RLS/FORCE/policy/grant shape preserved EXACTLY.
--
-- Refresh tokens rest here encrypted under a deployment-held KEK
-- (AES-256-GCM, AAD binds tenant+provider); plaintext refresh NEVER
-- leaves broker memory. Leases record issue + use WITHOUT token
-- material: minted access tokens exist only in memory between Mint
-- and the provider call.
--
-- version generations the credential (bumped on every enroll and revoke);
-- credential_version binds each lease to its issuing generation, so Mint
-- finalization detects revocation-or-reenrollment that landed mid-exchange
-- and Consume retires leases from dead generations. No code path deletes
-- from these tables (F35-14): no DELETE grant exists.

CREATE SCHEMA IF NOT EXISTS studio;

-- Schema USAGE for the runtime role (from 000003; each chain is
-- self-sufficient so broker tests migrate this chain alone).
GRANT USAGE ON SCHEMA studio TO studio_app;

CREATE TABLE studio.broker_credentials (
  tenant_id  TEXT NOT NULL,
  provider   TEXT NOT NULL CHECK (provider <> ''),
  refresh_ct BYTEA NOT NULL,
  kek_id     TEXT NOT NULL CHECK (kek_id <> ''),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  revoked_at TIMESTAMPTZ,
  version    BIGINT NOT NULL DEFAULT 1,
  PRIMARY KEY (tenant_id, provider)
);
CREATE POLICY tenant_isolation ON studio.broker_credentials
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));
ALTER TABLE studio.broker_credentials ENABLE ROW LEVEL SECURITY;
ALTER TABLE studio.broker_credentials FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT, UPDATE ON studio.broker_credentials TO studio_app;

CREATE TABLE studio.broker_leases (
  id                 TEXT NOT NULL,
  tenant_id          TEXT NOT NULL,
  provider           TEXT NOT NULL CHECK (provider <> ''),
  capability         TEXT NOT NULL CHECK (capability <> ''),
  intent_hash        TEXT NOT NULL CHECK (intent_hash <> ''),
  single_use         BOOLEAN NOT NULL,
  issued_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at         TIMESTAMPTZ NOT NULL,
  used_at            TIMESTAMPTZ,
  credential_version BIGINT NOT NULL DEFAULT 1,
  CHECK (expires_at > issued_at),
  PRIMARY KEY (tenant_id, id)
);
CREATE INDEX broker_leases_expiry ON studio.broker_leases (tenant_id, expires_at);
CREATE POLICY tenant_isolation ON studio.broker_leases
  USING (tenant_id = current_setting('app.tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.tenant_id', true));
ALTER TABLE studio.broker_leases ENABLE ROW LEVEL SECURITY;
ALTER TABLE studio.broker_leases FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT, UPDATE ON studio.broker_leases TO studio_app;
