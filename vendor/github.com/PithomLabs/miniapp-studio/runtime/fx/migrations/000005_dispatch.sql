-- 000005: dispatch-certainty records (G1-01). The DISPATCH dimension
-- (was this effect handed to execution?) is distinct from the EXECUTION
-- dimension (journal states). Keyed by stable identity (tenant,
-- namespace, key) — never attempt/time/random. States: not_dispatched
-- (zero value; absent row reads the same), dispatching, dispatched,
-- unknown. Transitions are compare-and-swap on state (see dispatch.go);
-- concurrent dispatchers converge on the winner, never double-dispatch.
CREATE TABLE IF NOT EXISTS miniapp_fx_dispatch (
  tenant_id TEXT NOT NULL,
  namespace TEXT NOT NULL,
  key       TEXT NOT NULL,
  state     TEXT NOT NULL DEFAULT 'not_dispatched',
  owner     TEXT NOT NULL DEFAULT '',
  evidence  TEXT NOT NULL DEFAULT '',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, namespace, key)
);
