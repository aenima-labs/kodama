package handoff

import (
	"context"
	"sync"
)

// MemStore is an in-process Store for tests and local runs.
type MemStore struct {
	mu  sync.Mutex
	rec Record
	gen int64
}

// Get implements Store.
func (m *MemStore) Get(context.Context) (Record, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gen == 0 {
		return Record{}, 0, ErrNotFound
	}
	return m.rec, m.gen, nil
}

// Put implements Store.
func (m *MemStore) Put(_ context.Context, rec Record, ifGeneration int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ifGeneration != m.gen {
		return ErrConflict
	}
	m.rec = rec
	m.gen++
	return nil
}

// Snapshot returns the stored record (zero if absent).
func (m *MemStore) Snapshot() Record {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rec
}
