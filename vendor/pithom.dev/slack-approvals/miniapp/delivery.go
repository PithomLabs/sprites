package miniapp

// Class D delivery binding: the durable store contract is host-owned. This
// file names the contract and provides the in-memory implementation the
// offline tests use.

import "github.com/PithomLabs/miniapp-studio/t1/durable"

// MemoryDeliveryStore is the offline durable delivery store.
func MemoryDeliveryStore() *durable.MemoryStore { return durable.NewMemoryStore() }
