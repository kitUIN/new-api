// Package admission owns the lifetime and wait history of a request's slot.
package admission

import (
	"sync/atomic"
	"time"
)

type Interval struct {
	StartAt time.Time `json:"start_at"`
	EndAt   time.Time `json:"end_at,omitzero"`
}

type Session[L any] struct {
	Lease     L
	Reserved  bool
	Waited    time.Duration
	QueuedAt  time.Time
	intervals []Interval
	finished  atomic.Bool
}

func (s *Session[L]) Finished() bool { return s.finished.Load() }
func (s *Session[L]) Finish() bool   { return s.finished.CompareAndSwap(false, true) }
func (s *Session[L]) EndWait(now time.Time, record bool) {
	if s.QueuedAt.IsZero() {
		return
	}
	s.Waited += now.Sub(s.QueuedAt)
	if record {
		s.intervals = append(s.intervals, Interval{s.QueuedAt, now})
	}
	s.QueuedAt = time.Time{}
}

func (s *Session[L]) Snapshot(now time.Time, queued bool) ([]Interval, time.Duration) {
	intervals, elapsed := s.intervals, s.Waited
	if !s.QueuedAt.IsZero() {
		i := Interval{StartAt: s.QueuedAt}
		if !queued {
			i.EndAt = now
			elapsed += now.Sub(i.StartAt)
		}
		intervals = append(intervals[:len(intervals):len(intervals)], i)
	}
	return intervals, elapsed
}
