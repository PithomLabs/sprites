package dbenv

// Neon endpoint contract (ADR-006, T1). This file replaces the retired
// loopback allowlist at the contract level: there is no compatibility
// path that accepts 127.0.0.1/localhost/private hosts.
//
// A database URL is usable only when it binds to a known Neon branch:
// the endpoint policy names the expected project, branch, and endpoint
// hostnames, and CheckEndpoint enforces scheme, exact-host binding,
// explicit port, and mandatory TLS before any connection opens.
// Branch identity beyond the hostname (project/branch/parent IDs)
// travels in the policy, is echoed into fingerprints, and is verified
// live (connectivity + PG18 + extensions) after the pure check passes.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PithomLabs/miniapp-studio/secrets"
)

// ErrNoPolicy reports missing Neon branch metadata. Callers map it to
// "skip" (tests) or "fail with setup instructions" (CLI), never to a
// default policy that could bind an unintended branch.
var ErrNoPolicy = errors.New("dbenv: Neon branch metadata unset")

// EndpointPolicy binds database URLs to one known Neon branch. Hosts
// holds the exact endpoint hostnames recorded at branch-provision
// time (normally one; pooled + direct makes two). An empty Hosts set
// fails closed: nothing is dialable without an explicit binding.
//
// A policy may instead be test-local (localTest): loopback-only,
// explicit sslmode=disable, built solely by LocalTestPolicy or a
// kind=local-test binding file (P7-2). The marker is unexported so
// no caller can forge it; production gates call RequireNeon.
type EndpointPolicy struct {
	ProjectID    string
	BranchID     string
	ParentBranch string
	Hosts        []string
	// BranchName + Protected are the production-identity root (see
	// BranchBinding). Loaders guarantee BranchName non-empty;
	// RefuseProductionBranch treats empty as unknown and refuses.
	ProjectName string
	BranchName  string
	Protected   bool
	localTest   bool
}

// IsLocalTest reports whether this policy binds a disposable local
// test endpoint. Diagnostics only — never branch production
// behavior on it; production gates use RequireNeon.
func (p EndpointPolicy) IsLocalTest() bool { return p.localTest }

// RequireNeon refuses test-local policies. Every production gate
// (server boot, migrate, owner-terminal pools) must call this
// before CheckEndpoint so a local policy can never reach prod,
// even if handed one by mistake.
func (p EndpointPolicy) RequireNeon() error {
	if p.localTest {
		return fmt.Errorf("dbenv: test-local policy refused on a production path (this is a harness bug, not a config error)")
	}
	return nil
}

// LocalTestPolicy builds the test-only endpoint policy for one
// disposable Docker endpoint. TEST-ONLY: accepted hosts are
// loopback literals (127.0.0.1, localhost) — never broad private
// ranges, never remote names. Callers are confined by
// TestLocalPolicyReferenceConfinement to dbenv, testdb, the
// `studio dev` test runner, and test files.
func LocalTestPolicy(hosts ...string) (EndpointPolicy, error) {
	if len(hosts) == 0 {
		return EndpointPolicy{}, fmt.Errorf("dbenv: local test policy needs at least one host")
	}
	pinned := make([]string, 0, len(hosts))
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "127.0.0.1" && h != "localhost" {
			return EndpointPolicy{}, fmt.Errorf("dbenv: local test policy refuses non-loopback host %q", h)
		}
		pinned = append(pinned, h)
	}
	return EndpointPolicy{
		ProjectID: "local-test", BranchID: "local-test",
		BranchName: "local-test", Hosts: pinned, localTest: true,
	}, nil
}

// neonEnvVars are the branch-metadata variables PolicyFromEnv reads.
var neonEnvVars = []string{
	"NEON_PROJECT_ID", "NEON_BRANCH_ID", "NEON_PARENT_BRANCH",
	"NEON_PROJECT_NAME", "NEON_BRANCH_NAME", "NEON_BRANCH_PROTECTED",
	"NEON_ENDPOINT_HOSTS",
}

// NeonBindingAttempted reports whether ANY Neon branch variable
// is set (a hosted binding was attempted, however incompletely).
// Skip-message routing uses it to distinguish "no database
// binding of any kind" (Docker would satisfy) from a genuinely
// Neon-directed failure. Values never leave the process.
func NeonBindingAttempted() bool {
	for _, k := range neonEnvVars {
		if strings.TrimSpace(os.Getenv(k)) != "" {
			return true
		}
	}
	return false
}

// PolicyFromEnv builds the endpoint policy from branch metadata. Every
// name is reported in errors; values are never logged by callers.
func PolicyFromEnv() (EndpointPolicy, error) {
	var pol EndpointPolicy
	pol.ProjectID = strings.TrimSpace(os.Getenv("NEON_PROJECT_ID"))
	pol.BranchID = strings.TrimSpace(os.Getenv("NEON_BRANCH_ID"))
	pol.ParentBranch = strings.TrimSpace(os.Getenv("NEON_PARENT_BRANCH"))
	pol.ProjectName = strings.TrimSpace(os.Getenv("NEON_PROJECT_NAME"))
	pol.BranchName = strings.TrimSpace(os.Getenv("NEON_BRANCH_NAME"))
	protectedRaw, protectedSet := os.LookupEnv("NEON_BRANCH_PROTECTED")
	for _, h := range strings.Split(os.Getenv("NEON_ENDPOINT_HOSTS"), ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			pol.Hosts = append(pol.Hosts, h)
		}
	}
	if pol.ProjectID == "" {
		return EndpointPolicy{}, fmt.Errorf("%w: NEON_PROJECT_ID (no project binding)", ErrNoPolicy)
	}
	if pol.BranchID == "" {
		return EndpointPolicy{}, fmt.Errorf("%w: NEON_BRANCH_ID (no branch binding)", ErrNoPolicy)
	}
	if len(pol.Hosts) == 0 {
		return EndpointPolicy{}, fmt.Errorf("%w: NEON_ENDPOINT_HOSTS (no endpoint binding)", ErrNoPolicy)
	}
	if pol.BranchName == "" {
		return EndpointPolicy{}, fmt.Errorf("%w: NEON_BRANCH_NAME (no branch identity)", ErrNoPolicy)
	}
	if !protectedSet {
		return EndpointPolicy{}, fmt.Errorf("%w: NEON_BRANCH_PROTECTED (no protection identity)", ErrNoPolicy)
	}
	switch strings.ToLower(strings.TrimSpace(protectedRaw)) {
	case "true", "1":
		pol.Protected = true
	case "false", "0":
		pol.Protected = false
	default:
		return EndpointPolicy{}, fmt.Errorf("%w: NEON_BRANCH_PROTECTED must be true or false", ErrNoPolicy)
	}
	return pol, nil
}

// Endpoint is a validated database URL plus its policy binding. The
// URL still carries credentials; never print it whole — fingerprint
// code must project the safe fields only.
type Endpoint struct {
	URL     *url.URL
	Host    string
	Port    string
	TLSMode string
	Policy  EndpointPolicy
}

// Only sslmode=verify-full is accepted. Lesser modes do not verify
// server identity: pgx implements require without sslrootcert as
// InsecureSkipVerify (encryption only, MITM-able) and verify-ca
// without hostname verification (verified in pgx v5.13.0 source,
// pgconn/config.go). The contract demands chain AND hostname proof.
const wantTLSMode = "verify-full"

// defaultPGPort applies when the DSN omits the port, matching driver
// behavior (Neon's own connection strings omit it). The port is
// recorded, never load-bearing: binding and TLS carry the security.
const defaultPGPort = "5432"

// CheckEndpoint parses a database URL and enforces the endpoint
// policy. Pure: it opens no connection, so every refusal below proves
// the harness never dials the endpoint.
//
// Two disjoint paths, selected ONLY by the policy marker (never by
// the URL shape): the Neon path below is byte-for-byte unchanged;
// marked test-local policies take checkLocalEndpoint instead, which
// accepts loopback + pinned hosts + explicit sslmode=disable.
func CheckEndpoint(raw string, pol EndpointPolicy) (*Endpoint, error) {
	if pol.localTest {
		return checkLocalEndpoint(raw, pol)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		// The parser error embeds the raw DSN: redact at the
		// source so no caller can echo credentials (F35-03).
		clean := secrets.RedactDSNText(err.Error(), raw)
		return nil, fmt.Errorf("dbenv: unapproved endpoint: parse: %s", clean)
	}
	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		return nil, fmt.Errorf("dbenv: unapproved endpoint: scheme must be postgres")
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return nil, fmt.Errorf("dbenv: unapproved endpoint: missing host")
	}
	if isLocalOrPrivate(host) {
		return nil, fmt.Errorf("dbenv: unapproved endpoint host %q (self-hosted PostgreSQL is prohibited; see ADR-004)", host)
	}
	// G2-06 Managed exclusion (defense in depth over exact
	// binding): Fly Managed Postgres / platform-internal host
	// shapes are refused BY NAME even if an operator pins
	// them in policy hosts — Neon is the only deployed PG
	// (V3 §11; re-evaluation needs a versioned policy
	// amendment + owner approval).
	if IsManagedPostgresHost(host) {
		return nil, fmt.Errorf("dbenv: unapproved endpoint host %q (managed/non-Neon PostgreSQL is prohibited; Neon only, see ADR-004)", host)
	}
	if len(pol.Hosts) == 0 {
		return nil, fmt.Errorf("dbenv: unapproved endpoint: policy names no endpoint hosts")
	}
	bound := false
	for _, h := range pol.Hosts {
		if host == h {
			bound = true
			break
		}
	}
	if !bound {
		return nil, fmt.Errorf("dbenv: unapproved endpoint host %q (not bound to branch %q)", host, pol.BranchID)
	}
	port := parsed.Port()
	if port == "" {
		port = defaultPGPort
	}
	mode := strings.ToLower(parsed.Query().Get("sslmode"))
	if mode != wantTLSMode {
		return nil, fmt.Errorf("dbenv: unapproved endpoint: sslmode must be verify-full (chain + hostname), got %q", parsed.Query().Get("sslmode"))
	}
	return &Endpoint{URL: parsed, Host: host, Port: port, TLSMode: mode, Policy: pol}, nil
}

// checkLocalEndpoint enforces a marked test-local policy: loopback
// literal + pinned-host membership + explicit sslmode=disable.
// Docker test clusters carry no TLS material; the explicit disable
// fails fast here instead of dying in handshake confusion. Any
// non-loopback host is refused even when pinned (defense in depth
// against a corrupted binding file).
func checkLocalEndpoint(raw string, pol EndpointPolicy) (*Endpoint, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		clean := secrets.RedactDSNText(err.Error(), raw)
		return nil, fmt.Errorf("dbenv: local endpoint: parse: %s", clean)
	}
	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		return nil, fmt.Errorf("dbenv: local endpoint: scheme must be postgres")
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "127.0.0.1" && host != "localhost" {
		return nil, fmt.Errorf("dbenv: local endpoint host %q is not loopback", host)
	}
	bound := false
	for _, h := range pol.Hosts {
		if host == h {
			bound = true
			break
		}
	}
	if !bound {
		return nil, fmt.Errorf("dbenv: local endpoint host %q is not pinned by this policy", host)
	}
	port := parsed.Port()
	if port == "" {
		port = defaultPGPort
	}
	if mode := strings.ToLower(parsed.Query().Get("sslmode")); mode != "disable" {
		return nil, fmt.Errorf("dbenv: local endpoint: sslmode must be explicitly disable (test clusters carry no TLS), got %q", parsed.Query().Get("sslmode"))
	}
	return &Endpoint{URL: parsed, Host: host, Port: port, TLSMode: "disable", Policy: pol}, nil
}

// TLSConfigFor builds the pinned verifying TLS configuration for an
// endpoint: system roots, ServerName bound to the endpoint host,
// TLS 1.2 minimum, and default verification (no InsecureSkipVerify,
// no custom verifier). Verification is code-enforced here, never
// inferred from the DSN string.
func TLSConfigFor(ep *Endpoint) (*tls.Config, error) {
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, fmt.Errorf("dbenv: system CA pool: %w", err)
	}
	return &tls.Config{
		ServerName: ep.Host,
		RootCAs:    roots,
		MinVersion: tls.VersionTLS12,
	}, nil
}

// PoolConfig parses raw, enforces the endpoint policy, and returns a
// pool configuration. Neon policies get the pinned verifying
// TLSConfig; marked test-local policies get a plain config (test
// clusters carry no TLS material — pinning would break every
// dial). It opens no connection.
func PoolConfig(raw string, pol EndpointPolicy) (*pgxpool.Config, error) {
	ep, err := CheckEndpoint(raw, pol)
	if err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil {
		// pgx parse errors can carry the connection string:
		// redact at the source (F35-03).
		clean := secrets.RedactDSNText(err.Error(), raw)
		return nil, fmt.Errorf("dbenv: pool config: %s", clean)
	}
	if pol.localTest {
		cfg.ConnConfig.TLSConfig = nil
		return cfg, nil
	}
	tlsCfg, err := TLSConfigFor(ep)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.TLSConfig = tlsCfg
	return cfg, nil
}

// Pool connects with the policy-enforced, TLS-pinned configuration.
// All contract-path pools must be built here, never via pgxpool.New
// on a raw DSN (which would trust the DSN string alone).
func Pool(ctx context.Context, raw string, pol EndpointPolicy) (*pgxpool.Pool, error) {
	cfg, err := PoolConfig(raw, pol)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("dbenv: pool: %w", err)
	}
	return pool, nil
}

// IsManagedPostgresHost reports host shapes belonging to
// non-Neon managed PostgreSQL offerings / platform-internal
// addressing (Fly Managed Postgres and similar): fly.dev /
// fly.io suffixes (incl. proxy subdomains), .internal,
// .local, and Kubernetes service suffixes. Neon branch hosts
// (neon.tech) never match. This supplements — never replaces —
// the exact-binding check: exact binding remains primary.
// Exported for admission (admit config/no-managed-postgres)
// and tests; host must be lowercased by the caller when it
// does not come from CheckEndpoint (which lowercases).
func IsManagedPostgresHost(host string) bool {
	if host == "fly.dev" || host == "fly.io" {
		return true
	}
	for _, suf := range []string{".fly.dev", ".fly.io", ".internal", ".local", ".svc.cluster.local"} {
		if strings.HasSuffix(host, suf) {
			return true
		}
	}
	return false
}

// isLocalOrPrivate reports loopback, private, link-local, and other
// non-routable hosts that can only be self-hosted PostgreSQL. The old
// contract accepted exactly these; the new contract refuses them.
func isLocalOrPrivate(host string) bool {
	if host == "localhost" || host == "localhost." || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}
