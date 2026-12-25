package routing

import "time"

// Budget counts upstream attempts across all members. Capacity probes and
// pre-dial credential selection never advance it. A deadline prevents starting
// another attempt without interrupting an already streaming response.
type Budget struct {
	Limit    int
	Ordinary int
	Deadline time.Time
}

func NewBudget(start time.Time, retries, members, limit int, window time.Duration) Budget {
	limit = max(1, limit)
	ordinary := min(max(0, retries), limit-1) + 1
	return Budget{Limit: min(limit, max(ordinary, members)), Ordinary: ordinary, Deadline: start.Add(window)}
}

func (b Budget) AllowsNext(completed int, now time.Time) bool {
	return completed < b.Limit && now.Before(b.Deadline)
}
