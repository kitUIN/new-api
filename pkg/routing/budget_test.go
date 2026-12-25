package routing

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAttemptBudget(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct{ retries, members, limit, want int }{
		{0, 1, 16, 1}, {0, 3, 16, 3}, {1, 2, 16, 2}, {3, 3, 16, 4}, {100, 100, 16, 16}, {-1, 1, 16, 1}, {5, 7, 1, 1},
	} {
		b := NewBudget(now, tc.retries, tc.members, tc.limit, time.Minute)
		require.Equal(t, tc.want, b.Limit)
		require.True(t, b.AllowsNext(tc.want-1, now))
		require.False(t, b.AllowsNext(tc.want, now))
		require.False(t, b.AllowsNext(0, now.Add(time.Minute)))
	}
}
