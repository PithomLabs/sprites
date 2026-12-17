// Package pgutil holds shared PostgreSQL helpers for framework stores.
//
// InTenantTx arms tenant RLS context for one transaction; RandomHex mints
// random IDs; NewPool/NewPoolChecked build tenant-hygiene pools;
// MigrateFS/MigrateOnceFS + version readers run versioned migration
// chains over caller-provided embed FSs. No business logic, no schema
// ownership: each store owns its chain (grants/migrations,
// broker/migrations); this package owns only the shared mechanics.
//
// Moved verbatim from store/ during v0.2.0 G0 (control-plane removal);
// behavior identical, error prefix updated store: → pgutil:.
package pgutil
