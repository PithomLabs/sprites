package connector

// Availability inventory contract (v0.2.0 G0/P6-B): versioned shapes and
// derivation rules for reporting which capabilities exist and are usable.
//
// Extracted verbatim from capability/ (removed in A2 with its Studio tool
// registry, snapshot persistence, and refresh verb). What survives here is
// the reusable contract ONLY: shapes, states, and pure derivation rules.
// No database, no tool manifest, no attestation service, no collector.
//
// States (honest subset — "planned" has no declaration source and is
// never emitted):
//   - implemented: live and usable (bound handler, or attested connection).
//   - unavailable: source unconfigured (snapshot-level marker; no data).
//   - failed: declared-but-unbound, or attested-but-absent (drift data).
//   - stale: computed at read time from refreshed_at (no writer).

import "time"

// Availability states.
const (
	StateImplemented = "implemented"
	StateUnavailable = "unavailable"
	StateFailed      = "failed"
	StateStale       = "stale"
)

// Entry is one reported capability in CapabilityRef shape
// (provider/operation/version). Connection entries carry no version
// — the connector contract has none — and say so with "". Ref pins
// the attested subject for connections (connection ID; empty for
// tools). Attested marks entries backed by a live attestation.
type Entry struct {
	Kind      string `json:"kind"` // "tool" | "connection"
	Provider  string `json:"provider"`
	Operation string `json:"operation"`
	Version   string `json:"version"`
	Ref       string `json:"ref,omitempty"`
	State     string `json:"state"`
	Attested  bool   `json:"attested,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// Snapshot is a published availability report plus read-time state.
type Snapshot struct {
	ToolsVersion         string  `json:"tools_version"`
	Build                string  `json:"build"`
	Entries              []Entry `json:"entries"`
	ConnectorsConfigured bool    `json:"connectors_configured"`
	RefreshedAt          time.Time
	Stale                bool
}

// SourceProvenance records one collection source for a report.
type SourceProvenance struct {
	Source    string    `json:"source"`
	CheckedAt time.Time `json:"checked_at"`
	Count     int       `json:"count"`
	Note      string    `json:"note,omitempty"`
}

// IsStale reports read-time staleness of a snapshot against staleAfter.
// A non-positive bound never reports stale.
func (s Snapshot) IsStale(staleAfter time.Duration, now time.Time) bool {
	return staleAfter > 0 && now.Sub(s.RefreshedAt) > staleAfter
}

// Attestation is the minimal verified-connection claim the join rule
// needs. It deliberately mirrors only the fields JoinAttested reads;
// richer attestation records live with their own service.
type Attestation struct {
	// Subject selects the claim kind; only SubjectConnection ("connection")
	// participates in the join. Anything else is skipped, never failed.
	Subject    string
	Provider   string
	Ref        string
	By         string
	AttestedAt time.Time
}

// SubjectConnection is the attestation subject kind that joins to
// connection entries.
const SubjectConnection = "connection"

// JoinAttested applies live attestations to connection entries in place:
//   - a live claim matching (provider, ref) marks the entry Attested with
//     a "attested by X at T" detail (RFC3339);
//   - a live claim with no matching entry appends a failed drift entry
//     ("attested but absent from the live connection list");
//   - non-connection subjects are skipped.
//
// Tool entries pass through untouched. Pure function: no I/O, no clock.
func JoinAttested(entries []Entry, live []Attestation) []Entry {
	seen := map[string]int{}
	for i := range entries {
		if entries[i].Kind == "connection" {
			seen[entries[i].Provider+"\x00"+entries[i].Ref] = i
		}
	}
	for _, a := range live {
		if a.Subject != SubjectConnection {
			continue
		}
		if i, ok := seen[a.Provider+"\x00"+a.Ref]; ok {
			entries[i].Attested = true
			entries[i].Detail = "attested by " + a.By + " at " + a.AttestedAt.Format(time.RFC3339)
		} else {
			entries = append(entries, Entry{Kind: "connection", Provider: a.Provider,
				Ref: a.Ref, State: StateFailed,
				Detail: "attested but absent from the live connection list"})
		}
	}
	return entries
}
