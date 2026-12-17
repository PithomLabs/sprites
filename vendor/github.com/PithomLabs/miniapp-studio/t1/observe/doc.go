// Package observe is OpenTelemetry logs, metrics, traces, and
// correlation across all transports. No high-cardinality or
// sensitive labels; telemetry failure never changes business
// outcomes.
//
// Factor XI doctrine (G2-07):
//
//   - Logs are event streams to the configured stdout/exporter
//     pipeline (Factor XI: never a ledger, never business
//     state). Retention is the collector's responsibility —
//     this package stores nothing.
//   - Cardinality is bounded at emission: exact sensitive-key
//     denylist (values under token/secret/password-class keys
//     never emit), 256-char value truncation, and the ambient
//     correlation_id as the only implicit label. High-cardinality
//     identifiers (per-request IDs, emails, free text) do not
//     belong in attribute keys; carry them in values only when
//     cardinality-insensitive, or not at all.
//   - Redaction is two-layer: the key denylist drops whole
//     attributes; credential-shaped VALUES under benign keys
//     are scrubbed (Bearer tokens, DSN passwords,
//     key=value credential assignments) before emission.
//     Scrubbing is pattern-narrow by design — it is a
//     backstop, not a general secret scanner; callers must
//     still never attach raw credentials to telemetry.
package observe
