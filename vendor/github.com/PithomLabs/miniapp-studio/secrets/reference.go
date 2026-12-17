package secrets

import (
	"fmt"
	"strings"
)

// Reference placeholders. Angle-bracket syntax is reserved: ParseDotEnv
// refuses these values, so a reference file fed to any runtime loader
// fails closed instead of silently configuring placeholders.
const (
	// PlaceholderSecret marks values provisioned once into service-owned
	// storage (bootstrap) or Fly Secrets (hosted).
	PlaceholderSecret = "<set-via-bootstrap>"
	// PlaceholderConfig marks non-secret values the owner sets per
	// environment (no safe default exists).
	PlaceholderConfig = "<see-runbook>"
)

// RenderReference renders the registry as a reference dotenv file:
// names, placeholders or real defaults, and comments. It reads
// registry metadata only — never resolved values — so its output is
// safe to store owner-readably and to generate agent-side. Output is
// deterministic (sorted keys, no timestamps).
func (r *Registry) RenderReference() string {
	var b strings.Builder
	b.WriteString("# Miniapp Studio reference configuration (generated — do not edit by hand).\n")
	b.WriteString("# REFERENCE ONLY: secret values never go here. Provision with:\n")
	b.WriteString("#   sudo studio config bootstrap\n")
	b.WriteString("# Regenerate with: studio config template --out <this-file> --force\n")
	b.WriteString("# Values resolve per environment: Fly boot env when hosted,\n")
	b.WriteString("# service-owned storage locally. This file is never auto-loaded.\n")
	for _, name := range r.Names() {
		v, _ := r.Lookup(name)
		note := v.Note
		if note == "" {
			note = string(v.Sensitivity) + " configuration"
		}
		fmt.Fprintf(&b, "# %s — %s, %s. %s.\n", name, v.Sensitivity, v.Rotation, note)
		value := PlaceholderConfig
		if v.Sensitivity == SensitivitySecret {
			value = PlaceholderSecret
		} else if v.Default != "" {
			value = v.Default
		}
		fmt.Fprintf(&b, "%s=%s\n", name, value)
	}
	return b.String()
}
