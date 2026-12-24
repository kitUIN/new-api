package setting

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRelayConcurrencyPolicy(t *testing.T) {
	previous := relayConcurrency.Load()
	t.Cleanup(func() { relayConcurrency.Store(previous) })
	require.NoError(t, UpdateRelayConcurrency(`{"group_default":10,"user_default":4,"groups":{"fast":3},"users":{"42":0}}`))
	g, u, ch := RelayConcurrencyLimits("fast", 42, 1)
	require.Equal(t, 3, g)
	require.Zero(t, u)
	require.Equal(t, 8, ch)
	for _, v := range []string{`null`, `{"users":{"not-an-id":1}}`, `{"group_default":-1}`, `{"groups":{"bad":1.5}}`, `{"users":{"0":2}}`, `{"channels":{"-2":1}}`, `{"channel_default":-1}`, `{"channels":{"2":100000001}}`} {
		require.Error(t, UpdateRelayConcurrency(v))
	}
	g, u, ch = RelayConcurrencyLimits("other", 43, 2)
	require.Equal(t, 10, g)
	require.Equal(t, 4, u)
	require.Equal(t, 8, ch)
	require.NoError(t, UpdateRelayConcurrency(`{"channels":{"3":0},"channel_default":12}`))
	_, u, ch = RelayConcurrencyLimits("other", 43, 3)
	require.Equal(t, 4, u)
	require.Zero(t, ch)
	_, _, ch = RelayConcurrencyLimits("other", 43, 4)
	require.Equal(t, 12, ch)
	require.NoError(t, UpdateRelayConcurrency(`{"user_default":0,"channel_default":0}`))
	_, u, ch = RelayConcurrencyLimits("other", 43, 4)
	require.Zero(t, u)
	require.Zero(t, ch)
}

func TestRelayQueueAllowance(t *testing.T) {
	previous := relayConcurrency.Load()
	t.Cleanup(func() { relayConcurrency.Store(previous) })
	require.True(t, GroupOverflowAtCapacityEnabled.Load())
	require.False(t, SessionRerouteOnTokenGroupChangeEnabled.Load())
	for _, tc := range []struct {
		policy string
		want   int
	}{
		{`{"channel_default":12}`, 4},
		{`{"queue_limit":0}`, 0},
		{`{"queue_limit":13}`, 13},
	} {
		require.NoError(t, UpdateRelayConcurrency(tc.policy))
		_, _, _, queue := RelayAdmissionLimits("default", 12, 2)
		require.Equal(t, tc.want, queue)
		persisted, err := ParseRelayConcurrency(RelayConcurrencyJSON())
		require.NoError(t, err)
		require.Equal(t, tc.want, persisted.QueueLimit)
	}
	for _, value := range []string{`-1`, `1.5`, `100000001`, `"3"`} {
		require.Error(t, UpdateRelayConcurrency(`{"queue_limit":`+value+`}`))
	}
	_, _, _, queue := RelayAdmissionLimits("default", 12, 2)
	require.Equal(t, 13, queue)
}
