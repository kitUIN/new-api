package service

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestResponsesFallbackWindows(t *testing.T) {
	var windows responsesFallbackWindows
	now := time.Now()
	var starts atomic.Int32
	var workers sync.WaitGroup
	for range 20 {
		workers.Go(func() {
			if windows.start(42, now) {
				starts.Add(1)
			}
		})
	}
	workers.Wait()
	require.EqualValues(t, 1, starts.Load())
	require.False(t, windows.active(43, now))
	require.True(t, windows.active(42, now.Add(299*time.Second)))
	require.False(t, windows.start(42, now.Add(299*time.Second)))
	require.False(t, windows.active(42, now.Add(300*time.Second)))
	require.True(t, windows.start(42, now.Add(300*time.Second)))
	require.True(t, windows.active(42, now.Add(599*time.Second)))
	require.False(t, windows.active(42, now.Add(600*time.Second)))
}
