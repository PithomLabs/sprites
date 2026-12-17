package connector

import (
	"context"
	"fmt"
)

// Connection is a resolved connector reference. It carries identity and
// provider metadata only — never credentials, tokens, or secret-bearing
// URLs. Credentials stay in the Studio secret store the real
// implementation integrates with.
type Connection struct {
	// ID is the opaque logical identifier from the spec.
	ID string
	// Provider names the connector provider for diagnostics and policy.
	Provider string
}

// Registry resolves connection IDs to server-side connections.
// Implementations must reject unknown IDs with an error wrapping
// ErrUnknownConnection. Implementations must never return credentials.
type Registry interface {
	Resolve(ctx context.Context, id string) (Connection, error)
}

// ErrUnknownConnection reports a connection ID with no server-side record.
type ErrUnknownConnection struct {
	ID string
}

// Error identifies the unknown connection without echoing secrets: IDs are
// opaque references by construction, so echoing the ID is safe.
func (e *ErrUnknownConnection) Error() string {
	return fmt.Sprintf("connector: unknown connection %q", e.ID)
}

// FakeRegistry is a fixed in-memory Registry for unit tests and dry-run.
// It resolves exactly the configured IDs and rejects everything else.
type FakeRegistry struct {
	conns map[string]Connection
}

// NewFakeRegistry returns a Registry resolving the given connections.
func NewFakeRegistry(conns ...Connection) *FakeRegistry {
	f := &FakeRegistry{conns: map[string]Connection{}}
	for _, c := range conns {
		f.conns[c.ID] = c
	}
	return f
}

// Resolve returns the recorded connection or an *ErrUnknownConnection.
func (f *FakeRegistry) Resolve(_ context.Context, id string) (Connection, error) {
	if c, ok := f.conns[id]; ok {
		return c, nil
	}
	return Connection{}, &ErrUnknownConnection{ID: id}
}

// MapRegistry is the production static Registry (G2-03):
// host-populated at composition time from approved
// connection records, thereafter immutable and fail-closed
// on unknown IDs. It is NOT a catalog or runtime registry —
// no discovery, no mutation after construction; hosts that
// need dynamic resolution implement Registry themselves.
type MapRegistry struct {
	conns map[string]Connection
}

// NewMapRegistry validates and copies the connection set:
// keys must equal connection IDs, IDs and providers non-empty.
func NewMapRegistry(conns map[string]Connection) (*MapRegistry, error) {
	out := make(map[string]Connection, len(conns))
	for id, c := range conns {
		if id == "" || c.ID != id {
			return nil, fmt.Errorf("connector: registry key %q does not match connection ID %q", id, c.ID)
		}
		if c.Provider == "" {
			return nil, fmt.Errorf("connector: connection %q has empty Provider", id)
		}
		out[id] = c
	}
	return &MapRegistry{conns: out}, nil
}

// Resolve returns the recorded connection or an *ErrUnknownConnection.
func (r *MapRegistry) Resolve(_ context.Context, id string) (Connection, error) {
	if c, ok := r.conns[id]; ok {
		return c, nil
	}
	return Connection{}, &ErrUnknownConnection{ID: id}
}
