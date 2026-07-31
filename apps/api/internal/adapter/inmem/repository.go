// Package inmem implements the usecase ports in memory.
//
// This is not a mocking framework and not test-only scaffolding: it is the
// second implementation of the same ports, selected by one branch in main, and
// it is what makes `make mock-api` run with no database at all. Because it also
// serves as the test double, it is exercised constantly and cannot rot.
package inmem

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/supercalc/api/internal/domain"
)

type Repository struct {
	mu           sync.RWMutex
	sessions     map[string]domain.Session
	calculations []domain.Calculation
	now          func() time.Time
}

func NewRepository(seed []domain.Calculation) *Repository {
	r := &Repository{
		sessions:     make(map[string]domain.Session),
		calculations: append([]domain.Calculation(nil), seed...),
		now:          time.Now,
	}
	for _, c := range seed {
		r.sessions[c.SessionID] = domain.Session{ID: c.SessionID, CreatedAt: c.CreatedAt, LastSeenAt: c.CreatedAt}
	}
	return r
}

func (r *Repository) TouchSession(_ context.Context, s domain.Session) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	existing, ok := r.sessions[s.ID]
	if !ok {
		s.CreatedAt = r.now()
		s.LastSeenAt = s.CreatedAt
		r.sessions[s.ID] = s
		return true, nil
	}
	existing.LastSeenAt = r.now()
	if s.UserAgent != "" {
		existing.UserAgent = s.UserAgent
	}
	r.sessions[s.ID] = existing
	return false, nil
}

func (r *Repository) SaveCalculation(_ context.Context, c *domain.Calculation) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if c.CreatedAt.IsZero() {
		c.CreatedAt = r.now()
	}
	r.calculations = append(r.calculations, *c)
	return nil
}

func (r *Repository) History(_ context.Context, sessionID string, limit int) ([]domain.Calculation, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]domain.Calculation, 0, limit)
	for _, c := range r.calculations {
		if c.SessionID == sessionID {
			out = append(out, c)
		}
	}
	// Same ordering as the SQL implementation. A fake that returns a different
	// order produces UI that works in mock mode and is wrong in production.
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })

	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
