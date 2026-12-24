package common

import (
	"context"
	"testing"
	"time"
)

func TestSchedulerStopsSleepingJobs(t *testing.T) {
	jobs := NewScheduler(t.Context())
	started := make(chan struct{})
	jobs.Every(time.Hour, true, func() { close(started) })
	jobs.Go(func() {
		if jobs.Wait(time.Hour) {
			t.Error("wait outlived scheduler")
		}
	})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("initial run missing")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := jobs.Stop(ctx); err != nil {
		t.Fatal(err)
	}
}
