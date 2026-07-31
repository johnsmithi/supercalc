package inmem

import (
	"time"

	"github.com/supercalc/api/internal/domain"
)

// DemoSessionID is the session mock mode pretends is already in progress, so
// /history has something to show without anyone typing first.
const DemoSessionID = "00000000-0000-4000-8000-000000000001"

// Seed returns deterministic data: fixed ids and timestamps, so mock mode is
// demoable, screenshot-stable and usable in tests.
func Seed() []domain.Calculation {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	return []domain.Calculation{
		{
			ID:         "00000000-0000-4000-8000-00000000000a",
			SessionID:  DemoSessionID,
			Expression: "2+2*2",
			Result:     6,
			CreatedAt:  base,
		},
		{
			ID:         "00000000-0000-4000-8000-00000000000b",
			SessionID:  DemoSessionID,
			Expression: "(1+2)*(3+4)",
			Result:     21,
			CreatedAt:  base.Add(time.Minute),
		},
	}
}
