package session

import (
	"context"
	"slices"
	"sync"

	"recoveryquiz/internal/quiz"
)

// MemoryStore is a Store in memory, for tests and local experiments. It
// copies sessions in and out, like a real database would.
type MemoryStore struct {
	mu       sync.Mutex
	sessions map[string]Session
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{sessions: make(map[string]Session)}
}

// Create implements Store.
func (m *MemoryStore) Create(ctx context.Context, s Session) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sessions[s.ID]; ok {
		return ErrExists
	}
	m.sessions[s.ID] = clone(s)
	return nil
}

// Get implements Store.
func (m *MemoryStore) Get(ctx context.Context, id string) (Session, error) {
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return Session{}, ErrNotFound
	}
	return clone(s), nil
}

// Update implements Store.
func (m *MemoryStore) Update(ctx context.Context, id string, version int64, answers []quiz.Answer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok || s.Version != version {
		return ErrConflict
	}
	s.Answers = slices.Clone(answers)
	s.Version = version + 1
	m.sessions[id] = s
	return nil
}

// Len returns how many sessions are stored, expired ones included.
func (m *MemoryStore) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

func clone(s Session) Session {
	s.Answers = slices.Clone(s.Answers)
	return s
}
