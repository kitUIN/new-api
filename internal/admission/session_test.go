package admission

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSessionFinishAndWait(t *testing.T) {
	now := time.Unix(10, 0)
	s := Session[int]{QueuedAt: now}
	_, elapsed := s.Snapshot(now.Add(time.Second), true)
	require.Zero(t, elapsed)
	s.EndWait(now.Add(time.Second), false)
	require.Equal(t, time.Second, s.Waited)
	var winners atomic.Int32
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			if s.Finish() {
				winners.Add(1)
			}
		})
	}
	wg.Wait()
	require.EqualValues(t, 1, winners.Load())
}
