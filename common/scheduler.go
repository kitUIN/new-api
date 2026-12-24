package common

import (
	"context"
	"sync"
	"time"
)

// Scheduler owns the process lifetime of background loops. Each periodic job
// runs serially, even when a slow iteration takes longer than its interval.
type Scheduler struct {
	Context context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func NewScheduler(parent context.Context) *Scheduler {
	ctx, cancel := context.WithCancel(parent)
	return &Scheduler{Context: ctx, cancel: cancel}
}

func (s *Scheduler) Go(run func()) { s.wg.Go(run) }

func (s *Scheduler) Wait(delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-s.Context.Done():
		return false
	case <-timer.C:
		return s.Context.Err() == nil
	}
}

func (s *Scheduler) Every(interval time.Duration, immediate bool, run func()) {
	s.Go(func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		if immediate && s.Context.Err() == nil {
			run()
		}
		for {
			select {
			case <-s.Context.Done():
				return
			case <-ticker.C:
				if s.Context.Err() == nil {
					run()
				}
			}
		}
	})
}

func (s *Scheduler) Stop(ctx context.Context) error {
	s.cancel()
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
