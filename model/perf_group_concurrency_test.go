package model

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/require"
)

func TestPerfGroupConcurrencyLifecycle(t *testing.T) {
	for _, distributed := range []bool{false, true} {
		t.Run("redis="+strconv.FormatBool(distributed), func(t *testing.T) {
			setupRelayRedis(t, `{"groups":{"vip":1}}`)
			common.RedisEnabled, common.LogConsumeEnabled = distributed, false
			insertEnabledChannel(t, 1, "default,vip")
			check := func(normal, vip int64) {
				t.Helper()
				summary, err := GetPerfGroupHealthSummary(1, 10)
				require.NoError(t, err)
				first := requirePerfGroupHealth(t, summary.Groups, "default")
				second := requirePerfGroupHealth(t, summary.Groups, "vip")
				require.Equal(t, &normal, first.ConcurrencyUsed)
				require.EqualValues(t, 8, first.ConcurrencyLimit)
				require.Equal(t, &vip, second.ConcurrencyUsed)
				require.EqualValues(t, 1, second.ConcurrencyLimit)
			}
			c, info := relayRequest(42, "default")
			common.SetContextKey(c, constant.ContextKeyChannelId, 1)
			require.Nil(t, BeginRequestLog(c, info, nil))
			defer FinishRequestLog(c, info, nil)
			check(1, 0)
			info.UsingGroup = "vip"
			require.Nil(t, RebindRelayRoute(c, info, &Channel{Id: 1}))
			check(0, 1)

			waiter, other := relayRequest(43, "vip")
			ctx, cancel := context.WithCancel(context.Background())
			waiter.Request = waiter.Request.WithContext(ctx)
			done := make(chan struct{})
			go func() {
				defer close(done)
				err := BeginRequestLog(waiter, other, nil)
				FinishRequestLog(waiter, other, err)
			}()
			defer func() { cancel(); <-done }()
			require.Eventually(t, func() bool {
				key := relayGroupScope("vip")
				if distributed {
					return common.RDB.ZCard(ctx, key+":wait").Val() == 1
				}
				localRelays.Lock()
				defer localRelays.Unlock()
				return len(localRelays.scopes[key].waiting) == 1
			}, time.Second, 10*time.Millisecond)
			check(0, 1)
			cancel()
			<-done
			FinishRequestLog(c, info, nil)
			check(0, 0)
		})
	}
}

func TestPerfGroupConcurrencyPoolsAndExpiry(t *testing.T) {
	server := setupRelayRedis(t, `{"channels":{"1":5,"2":10}}`)
	now := time.Now()
	server.SetTime(now)
	channels := []Channel{
		{Id: 1, Group: "a,b"},
		{Id: 2, Group: "a,b,c", ConcurrencyLimit: common.GetPointer(3), GroupOverrides: GroupChannelOverrides{
			"b": {ConcurrencyLimit: common.GetPointer(4)},
			"c": {ConcurrencyLimit: common.GetPointer(0)},
		}},
	}
	groups := []PerfGroupHealth{
		{Group: "a"}, {Group: "b"}, {Group: "c"},
		{Group: "combo", CombinationMembers: []PerfGroupCombinationMember{{Group: "a"}, {Group: "b"}}},
	}
	for _, name := range []string{"a", "b"} {
		_, err := server.ZAdd(relayGroupScope(name)+":run", float64(now.Unix()+120), "active")
		require.NoError(t, err)
		_, err = server.ZAdd(relayGroupScope(name)+":run", float64(now.Unix()), "expired")
		require.NoError(t, err)
	}
	applyPerfGroupConcurrency(groups, channels)
	for i, limit := range []int64{8, 9, 0, 12} {
		require.Equal(t, limit, groups[i].ConcurrencyLimit)
		require.NotNil(t, groups[i].ConcurrencyUsed)
	}
	require.EqualValues(t, 2, *groups[3].ConcurrencyUsed)
	server.SetTime(now.Add(120 * time.Second))
	applyPerfGroupConcurrency(groups, channels)
	require.Zero(t, *groups[3].ConcurrencyUsed)
}

func TestPerfGroupConcurrencyUnavailableIsNotIdle(t *testing.T) {
	server := setupRelayRedis(t, `{}`)
	insertEnabledChannel(t, 1, "default")
	require.NoError(t, server.Set(relayGroupScope("default")+":run", "wrong type"))
	summary, err := GetPerfGroupHealthSummary(1, 10)
	require.NoError(t, err)
	group := requirePerfGroupHealth(t, summary.Groups, "default")
	require.Nil(t, group.ConcurrencyUsed)
	require.EqualValues(t, 8, group.ConcurrencyLimit)
}
