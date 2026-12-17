package secrets

import (
	"fmt"
	"os"
	"strings"
)

// LoadOpts selects the concrete sources a call consults. The zero
// value is process env plus _FILE siblings; callers opt into flag
// and dotenv sources explicitly.
type LoadOpts struct {
	FlagValue string
	FlagSet   bool
	DotEnv    map[string]string
}

// Load resolves one registered variable with explicit precedence —
// flag, then process env, then _FILE, then dotenv, then the
// compiled default (config only) — and fails closed when the same
// key arrives from more than one source.
func (r *Registry) Load(name string, opts LoadOpts) (string, error) {
	v, ok := r.Lookup(name)
	if !ok {
		return "", fmt.Errorf("secrets: unknown variable %q", name)
	}
	// Tenant-scoped values must arrive with the credential broker
	// (registry rule); the environment loader never resolves them.
	if v.Scope == ScopeTenant {
		return "", fmt.Errorf("secrets: %s: tenant-scoped: must arrive with the credential broker, not the environment", name)
	}
	if v.Sensitivity == SensitivitySecret && opts.FlagSet {
		return "", fmt.Errorf("secrets: %s must never arrive via a CLI flag (visible in process listings)", name)
	}
	set := r.sources(name, opts)
	direct := strings.TrimSpace(os.Getenv(name))
	filePath := strings.TrimSpace(os.Getenv(name + "_FILE"))
	dotVal, dotSet := "", false
	if opts.DotEnv != nil {
		if raw, present := opts.DotEnv[name]; present {
			dotVal, dotSet = raw, true
		}
	}
	if len(set) > 1 {
		return "", fmt.Errorf("secrets: %s is set from multiple sources (%s); keep exactly one", name, strings.Join(set, ", "))
	}
	switch {
	case opts.FlagSet:
		return opts.FlagValue, nil
	case direct != "":
		return direct, nil
	case filePath != "":
		raw, _, err := ReadSecureFile(filePath, MaxValueBytes)
		if err != nil {
			return "", fmt.Errorf("secrets: %s: %w", name, err)
		}
		return strings.TrimSpace(string(raw)), nil
	case dotSet:
		return dotVal, nil
	default:
		return v.Default, nil
	}
}

// Provenance reports which source would supply a variable without
// revealing the value: flag, environment, _FILE path, dotenv, or
// compiled default. Conflicts and unreadable files error exactly as
// Load would — doctor and diagnostics share Load's semantics.
func (r *Registry) Provenance(name string, opts LoadOpts) (string, error) {
	v, ok := r.Lookup(name)
	if !ok {
		return "", fmt.Errorf("secrets: unknown variable %q", name)
	}
	if v.Sensitivity == SensitivitySecret && opts.FlagSet {
		return "", fmt.Errorf("secrets: %s must never arrive via a CLI flag (visible in process listings)", name)
	}
	set := r.sources(name, opts)
	if len(set) > 1 {
		return "", fmt.Errorf("secrets: %s is set from multiple sources (%s); keep exactly one", name, strings.Join(set, ", "))
	}
	if len(set) == 0 {
		if v.Default != "" {
			return "compiled default", nil
		}
		return "", nil
	}
	return set[0], nil
}

// sources lists the configured sources for name in precedence order.
// Shared by Load and Provenance so diagnostics cannot diverge from
// behavior.
func (r *Registry) sources(name string, opts LoadOpts) []string {
	var set []string
	if opts.FlagSet {
		set = append(set, "flag")
	}
	if strings.TrimSpace(os.Getenv(name)) != "" {
		set = append(set, "environment")
	}
	if fp := strings.TrimSpace(os.Getenv(name + "_FILE")); fp != "" {
		set = append(set, name+"_FILE")
	}
	if opts.DotEnv != nil {
		if _, present := opts.DotEnv[name]; present {
			set = append(set, "dotenv")
		}
	}
	return set
}

// LoadDotEnvFile parses a dotenv file through the registry: unknown
// keys, duplicates, and oversize files fail closed. Secret-bearing
// dotenv content travels through the audited reader.
func LoadDotEnvFile(path string, reg *Registry) (map[string]string, error) {
	raw, _, err := ReadSecureFile(path, 64*1024)
	if err != nil {
		return nil, fmt.Errorf("secrets: dotenv %s: %w", path, err)
	}
	return ParseDotEnv(raw, reg)
}

// MaterializeForChildren resolves names via Load and exports them
// into process env so spawned agent children inherit them. This is
// the narrow, explicit bridge for _FILE-resolved credentials: values
// never print, failures name keys only, and only the listed names
// cross the boundary.
func MaterializeForChildren(reg *Registry, dotenv map[string]string, names ...string) error {
	for _, name := range names {
		value, err := reg.Load(name, LoadOpts{DotEnv: dotenv})
		if err != nil {
			return err
		}
		if value == "" {
			return fmt.Errorf("secrets: %s is not configured", name)
		}
		if err := os.Setenv(name, value); err != nil {
			return fmt.Errorf("secrets: export %s: %w", name, err)
		}
	}
	return nil
}

// CheckFileMode audits a secret-bearing file without reading it:
// symlink, non-regular, or group/other-readable files refuse
// (0400 owner-read-only passes). Implemented on OpenSecure so the
// audit itself cannot be redirected; callers that also need bytes
// must use ReadSecureFile instead of auditing then re-opening.
func CheckFileMode(path string) error {
	f, err := OpenSecure(path)
	if err != nil {
		return err
	}
	return f.Close()
}
