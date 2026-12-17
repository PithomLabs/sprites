package connector

// Capability descriptor contract, v1 (V0-G1-11/V3 §25.3). The
// versioned information model for ONE Layer 2 typed Capability:
// what it is, who may use it, what authorizes and executes it,
// and how it is verified. Descriptors are DATA (discoverability
// + admission input + doc generation source), never a runtime
// registry: there is no dynamic loading, no marketplace, and no
// behavior behind a descriptor beyond its canonical typed API.
//
// Layer ratification (V3 §25.1, fixed for v0.2.0):
//   - Layer 1 (framework-managed lifecycle): dbenv/pgutil pools,
//     t1/config, River worker lifecycle, health/readiness,
//     telemetry, shutdown, explicit migrations. Composed, not
//     invoked; owners: package list in the G1-11 evidence log.
//   - Layer 2 (typed Capabilities): narrow versioned operations
//     described by Descriptor, implemented once in a canonical
//     package, authorized by grants, executed via adapters and —
//     when consequential — Layer 3. This package owns the
//     descriptor + availability-reporting contracts ONLY.
//   - Layer 3 (durable Effects): the existing Effect protocol
//     (fx/minirun/K5–K8/River) — sole authority for durable,
//     uncertain, or consequential execution.
//
// Non-conflation (structurally enforced — see purity test):
// connector/ stays stdlib-only. It reports availability and
// describes contracts; grants authorize (grants/), Effects
// execute durably (fx), adapters integrate providers, primitive
// kinds live in spec/primitives.go, and declaration refs are
// sdk.CapabilityRef. No descriptor field duplicates those
// authorities — it NAMES them (grant refs, effect class, policy
// IDs), never re-implements them.

import (
	"fmt"
	"strings"
)

// CapabilityContractVersion pins this descriptor contract. It
// advances only by versioned amendment with compatibility analysis
// (frozen by G1-05 alongside the export surface).
const CapabilityContractVersion = 1

// EffectClass names the durability consequence of invoking the
// Capability (V3 §25.3 effect classification).
type EffectClass string

const (
	// EffectPureLocal: pure calculation, no I/O beyond args.
	EffectPureLocal EffectClass = "pure-local"
	// EffectBoundedSync: synchronous with bounded cost, no
	// durability need (deadlines + cancellation apply).
	EffectBoundedSync EffectClass = "bounded-sync"
	// EffectReadOnlyExternal: external reads without mutation.
	EffectReadOnlyExternal EffectClass = "read-only-external"
	// EffectDurableUncertain: durable, consequential, async, or
	// uncertain — MUST route through the Layer 3 Effect
	// protocol; never executed inline.
	EffectDurableUncertain EffectClass = "durable-uncertain"
)

// CapRole names one allowed caller role (deny by default — an
// empty set admits nothing).
type CapRole string

const (
	CapRole2a       CapRole = "role-2a"
	CapRole2b       CapRole = "role-2b"
	CapRoleUIEdge   CapRole = "ui-edge"
	CapRoleOperator CapRole = "operator"
)

// Descriptor is one Layer 2 Capability's versioned contract
// record. Every field maps to V3 §25.3; Validate enforces the
// required-meaning rules. A field is omittable ONLY where the
// operation demonstrably does not need it (empty = inapplicable,
// documented per entry — never silently defaulted authority).
type Descriptor struct {
	// ID is the stable namespaced identity
	// ("domain.area.operation" — at least one dot).
	ID string `json:"id"`
	// APIVersion is the contract compatibility version (>= 1).
	APIVersion int `json:"api_version"`
	// Purpose states the supported operation and use case.
	Purpose string `json:"purpose"`
	// Input/Output name the typed Go boundary types (empty when
	// the operation takes/returns nothing across a boundary).
	Input  string `json:"input,omitempty"`
	Output string `json:"output,omitempty"`
	// Roles lists allowed caller roles (empty denies all).
	Roles []CapRole `json:"roles"`
	// Grants names the required permission scope + resource shape
	// and states expiry/revocation expectations. The declaration
	// never issues the grant — it names what invocation checks.
	Grants string `json:"grants"`
	// EffectClass classifies durability consequences (required —
	// every Capability states why Effect is or is not required).
	Effect EffectClass `json:"effect_class"`
	// Targets lists approved Fly targets/profiles (empty = no
	// target constraint beyond role policy).
	Targets []string `json:"targets,omitempty"`
	// Lifecycle states deadline/cancel/cleanup/restart behavior
	// (empty only for pure-local operations).
	Lifecycle string `json:"lifecycle,omitempty"`
	// Outcomes names typed result/failure classes + Unknown
	// possibility + reconciliation behavior.
	Outcomes string `json:"outcomes"`
	// Policy lists applicable EX rule IDs (each must exist with a
	// real enforcement binding — checked at catalog build, G3-08).
	Policy []string `json:"policy"`
	// Observability names correlation/audit/metric fields.
	Observability string `json:"observability,omitempty"`
	// Verification names the positive/negative/race/conformance
	// tests proving the entry (empty fails validation — an
	// untested Capability is not supported).
	Verification string `json:"verification"`
	// Owner names the maintainer + deprecation/migration rules.
	Owner string `json:"owner"`
}

// validEffectClasses is the closed Effect classification set.
var validEffectClasses = map[EffectClass]bool{
	EffectPureLocal:        true,
	EffectBoundedSync:      true,
	EffectReadOnlyExternal: true,
	EffectDurableUncertain: true,
}

// validCapRoles is the closed role set.
var validCapRoles = map[CapRole]bool{
	CapRole2a:       true,
	CapRole2b:       true,
	CapRoleUIEdge:   true,
	CapRoleOperator: true,
}

// Validate enforces the descriptor required-meaning rules. It
// fails closed on every malformed, unscoped, or unverified entry.
func (d Descriptor) Validate() error {
	if !strings.Contains(d.ID, ".") || strings.HasPrefix(d.ID, ".") || strings.HasSuffix(d.ID, ".") {
		return fmt.Errorf("connector: descriptor ID %q must be namespaced (domain.area.operation)", d.ID)
	}
	if d.APIVersion < 1 {
		return fmt.Errorf("connector: descriptor %q needs APIVersion >= 1", d.ID)
	}
	if strings.TrimSpace(d.Purpose) == "" {
		return fmt.Errorf("connector: descriptor %q needs a purpose", d.ID)
	}
	if len(d.Roles) == 0 {
		return fmt.Errorf("connector: descriptor %q allows no roles (deny by default is explicit)", d.ID)
	}
	for _, r := range d.Roles {
		if !validCapRoles[r] {
			return fmt.Errorf("connector: descriptor %q has unknown role %q", d.ID, r)
		}
	}
	if strings.TrimSpace(d.Grants) == "" {
		return fmt.Errorf("connector: descriptor %q must name its required grants", d.ID)
	}
	if !validEffectClasses[d.Effect] {
		return fmt.Errorf("connector: descriptor %q has unknown effect class %q", d.ID, d.Effect)
	}
	if strings.TrimSpace(d.Outcomes) == "" {
		return fmt.Errorf("connector: descriptor %q must state outcome semantics", d.ID)
	}
	if len(d.Policy) == 0 {
		return fmt.Errorf("connector: descriptor %q needs at least one EX policy binding", d.ID)
	}
	if strings.TrimSpace(d.Verification) == "" {
		return fmt.Errorf("connector: descriptor %q names no verification (untested is unsupported)", d.ID)
	}
	if strings.TrimSpace(d.Owner) == "" {
		return fmt.Errorf("connector: descriptor %q needs an owner", d.ID)
	}
	return nil
}
