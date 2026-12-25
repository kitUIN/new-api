package monitoring

import (
	"context"
	"sync"
	"time"
)

// Run always completes the claimed round, even if a sample adapter panics.
func Run[S, R any](parent context.Context, timeout time.Duration, valid bool, sample func() (S, error), detect func(context.Context, S) R, finish func(R, string)) {
	var result R
	var failure string
	defer func() {
		if recover() != nil {
			failure = "detector_error"
		}
		finish(result, failure)
	}()
	if !valid {
		failure = "invalid_model"
		return
	}
	input, err := sample()
	if err != nil {
		failure = "request_error"
		return
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	result = detect(ctx, input)
}

func ForEachDue(ids []int, run func(int)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 3)
	for _, id := range ids {
		slots <- struct{}{}
		wg.Go(func() { defer func() { <-slots }(); run(id) })
	}
	wg.Wait()
}
