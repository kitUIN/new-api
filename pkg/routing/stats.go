package routing

import "sync/atomic"

// Counters are process-local and bounded. Never label metrics with keys,
// user-provided models, session IDs or channel names.
var counters struct {
	closed      atomic.Uint64
	unavailable atomic.Uint64
	binding     atomic.Uint64
	attempts    atomic.Uint64
	exhausted   atomic.Uint64
}

func RejectClosed()      { counters.closed.Add(1) }
func RejectUnavailable() { counters.unavailable.Add(1) }
func RejectBinding()     { counters.binding.Add(1) }
func Retry()             { counters.attempts.Add(1) }
func Exhausted()         { counters.exhausted.Add(1) }

func Stats() map[string]uint64 {
	return map[string]uint64{
		"closed": counters.closed.Load(), "unavailable": counters.unavailable.Load(),
		"binding_failed": counters.binding.Load(), "retries": counters.attempts.Load(),
		"budget_exhausted": counters.exhausted.Load(),
	}
}
