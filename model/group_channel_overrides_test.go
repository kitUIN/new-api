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

func TestGroupChannelOverrides(t *testing.T) {
	truncateTables(t)
	previous := common.MemoryCacheEnabled
	t.Cleanup(func() { common.MemoryCacheEnabled = previous; InitChannelCache() })
	for id := 1; id <= 2; id++ {
		ch := Channel{Id: id, Key: "secret", Group: "main,second", Models: "m", Tag: common.GetPointer("tag"),
			Priority: common.GetPointer(int64(id)), Weight: common.GetPointer(uint(5)), ConcurrencyLimit: common.GetPointer(3)}
		require.NoError(t, ch.Insert())
	}
	o := GroupChannelOverride{Priority: common.GetPointer(int64(0)), Weight: common.GetPointer(uint(0)), ConcurrencyLimit: common.GetPointer(0)}
	require.NoError(t, SetGroupChannelBindings("second", []int{1, 2}, map[int]GroupChannelOverride{2: o}))
	require.NoError(t, SetGroupChannels("second", []int{1, 2})) // legacy client
	bindings, err := GetChannelGroupBindings()
	require.NoError(t, err)
	require.Equal(t, o, bindings["second"][1].Overrides)
	require.Empty(t, bindings["main"][1].Overrides)
	options, err := GetGroupChannelOptions()
	require.NoError(t, err)
	require.EqualValues(t, 2, options[1].Priority)
	require.Equal(t, 5, options[1].Weight)
	require.Equal(t, 3, options[1].ConcurrencyLimit)

	for _, cache := range []bool{false, true} {
		common.MemoryCacheEnabled = cache
		InitChannelCache()
		for _, tc := range []struct {
			group                    string
			retry, channel, priority int
		}{
			{"main", 0, 2, 2}, {"second", 0, 1, 1}, {"second", 1, 2, 0},
		} {
			ch, step, err := SelectChannelWithTrace(tc.group, "m", tc.retry, nil)
			require.NoError(t, err)
			require.NotNil(t, ch)
			require.Equal(t, tc.channel, ch.Id)
			require.EqualValues(t, tc.priority, step.Priority)
			require.Equal(t, 5, ch.GetWeight(), "shared channel defaults must not change")
		}
	}
	// Updating the channel defaults changes only fields still inherited.
	require.NoError(t, EditChannelByTag("tag", nil, nil, nil, nil, common.GetPointer(int64(0)), common.GetPointer(uint(9)), nil, nil))
	for _, cache := range []bool{false, true} {
		common.MemoryCacheEnabled = cache
		InitChannelCache()
		ch, step, err := SelectChannelWithTrace("second", "m", 0, nil)
		require.NoError(t, err)
		require.NotNil(t, ch)
		if cache {
			require.Equal(t, 1, ch.Id)
			require.Equal(t, 9, step.TotalWeight)
		} else {
			require.Equal(t, 29, step.TotalWeight) // DB uses weight + 10 per candidate.
		}
	}
	require.NoError(t, SetGroupChannelBindings("main", []int{1, 2}, map[int]GroupChannelOverride{2: {Priority: common.GetPointer(int64(-5))}}))
	require.NoError(t, SetGroupChannelBindings("second", []int{1, 2}, map[int]GroupChannelOverride{}))
	ch, err := GetChannelById(2, true)
	require.NoError(t, err)
	require.EqualValues(t, -5, ch.groupPriority("main"))
	require.Equal(t, 9, ch.groupWeight("second"))
	require.NotContains(t, ch.GroupOverrides, "second")
	require.NoError(t, SetGroupChannels("main", []int{1}))
	require.NoError(t, SetGroupChannels("main", []int{1, 2}))
	ch, err = GetChannelById(2, true)
	require.NoError(t, err)
	require.Empty(t, ch.GroupOverrides)
}

func TestGroupChannelOverrideValidation(t *testing.T) {
	truncateTables(t)
	ch := Channel{Id: 1, Key: "secret", Group: "main", Models: "m"}
	require.NoError(t, ch.Insert())
	for _, overrides := range []map[int]GroupChannelOverride{
		{2: {}}, {1: {ConcurrencyLimit: common.GetPointer(-1)}}, {1: {Weight: common.GetPointer(uint(100000001))}},
	} {
		require.Error(t, SetGroupChannelBindings("extra", []int{1}, overrides))
	}
	require.NoError(t, DB.First(&ch, 1).Error)
	require.Equal(t, "main", ch.Group)
}

func TestGroupChannelConcurrency(t *testing.T) {
	for _, redis := range []bool{false, true} {
		t.Run(strconv.FormatBool(redis), func(t *testing.T) {
			setupRelayRedis(t, `{"user_default":0,"channel_default":0}`)
			common.RedisEnabled, common.LogConsumeEnabled = redis, false
			ch := Channel{Id: 18, ConcurrencyLimit: common.GetPointer(1), GroupOverrides: GroupChannelOverrides{
				"restricted": {ConcurrencyLimit: common.GetPointer(1)}, "unlimited": {ConcurrencyLimit: common.GetPointer(0)},
			}}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			first, a := relayRequest(1, "normal")
			common.SetContextKey(first, constant.ContextKeyChannelId, ch.Id)
			ch.SetConcurrencyContext(first)
			require.Nil(t, BeginRequestLog(first, a, nil))
			defer FinishRequestLog(first, a, nil)
			retry, b := relayRequest(2, "auto")
			retry.Request = retry.Request.WithContext(ctx)
			common.SetContextKey(retry, constant.ContextKeyAutoGroup, "restricted")
			common.SetContextKey(retry, constant.ContextKeyChannelId, ch.Id)
			ch.SetConcurrencyContext(retry)
			require.Nil(t, BeginRequestLog(retry, b, nil))
			defer FinishRequestLog(retry, b, nil)
			original := pendingLog(retry).lease.scopes()[2]
			require.NotEqual(t, pendingLog(first).lease.scopes()[2], original)
			count := func(scope string) int {
				if redis {
					return int(common.RDB.ZCard(ctx, scope+":run").Val())
				}
				localRelays.Lock()
				defer localRelays.Unlock()
				if s := localRelays.scopes[scope]; s != nil {
					return len(s.running)
				}
				return 0
			}
			require.Equal(t, 1, count(original))
			b.UsingGroup = "unlimited"
			require.Nil(t, RebindRelayRoute(retry, b, &ch))
			require.Zero(t, count(original))
			require.Zero(t, count(pendingLog(retry).lease.scopes()[2]))
			b.UsingGroup = "restricted"
			require.Nil(t, RebindRelayRoute(retry, b, &ch))
			require.Equal(t, 1, count(original))
			FinishRequestLog(retry, b, nil)
			require.Zero(t, count(original))
			require.Equal(t, 1, count(pendingLog(first).lease.scopes()[2]))
		})
	}
}
