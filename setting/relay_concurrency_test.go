package setting

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestRelayConcurrencyPolicy(t *testing.T) {
	previous := relayConcurrency.Load()
	t.Cleanup(func() { relayConcurrency.Store(previous) })
	require.NoError(t, UpdateRelayConcurrency(`{"group_default":10,"user_default":4,"groups":{"fast":3},"users":{"42":0}}`))
	g, u := RelayConcurrencyLimits("fast", 42)
	require.Equal(t, 3, g)
	require.Zero(t, u)
	for _, v := range []string{`null`, `{"users":{"not-an-id":1}}`, `{"group_default":-1}`, `{"groups":{"bad":1.5}}`, `{"users":{"0":2}}`} {
		require.Error(t, UpdateRelayConcurrency(v))
	}
	g, u = RelayConcurrencyLimits("other", 43)
	require.Equal(t, 10, g)
	require.Equal(t, 4, u)
}
