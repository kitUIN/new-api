package model

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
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
				require.EqualValues(t, 8, second.ConcurrencyLimit)
			}
			c, info := relayRequest(42, "default")
			common.SetContextKey(c, constant.ContextKeyChannelId, 1)
			require.Nil(t, BeginRequestLog(c, info, nil))
			defer FinishRequestLog(c, info, nil)
			check(1, 1)
			info.UsingGroup = "vip"
			require.Nil(t, RebindRelayRoute(c, info, &Channel{Id: 1}))
			check(1, 1)

			waiter, other := relayRequest(43, "vip")
			common.SetContextKey(waiter, constant.ContextKeyChannelId, 1)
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
			check(2, 2)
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
		{Id: 2, Group: "a,b", ConcurrencyLimit: common.GetPointer(3)},
		{Id: 3, Group: "c", ConcurrencyLimit: common.GetPointer(0)},
	}
	groups := []PerfGroupHealth{
		{Group: "a"}, {Group: "b"}, {Group: "c"},
		{Group: "combo", CombinationMembers: []PerfGroupCombinationMember{{Group: "a"}, {Group: "b"}}},
	}
	for _, id := range []int{1, 2} {
		_, err := server.ZAdd(relayChannelScope(id)+":run", float64(now.Unix()+120), "active")
		require.NoError(t, err)
		_, err = server.ZAdd(relayChannelScope(id)+":run", float64(now.Unix()), "expired")
		require.NoError(t, err)
	}
	applyPerfGroupConcurrency(groups, channels)
	for i, limit := range []int64{8, 8, 0, 8} {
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
	require.NoError(t, server.Set(relayChannelScope(1)+":run", "wrong type"))
	summary, err := GetPerfGroupHealthSummary(1, 10)
	require.NoError(t, err)
	group := requirePerfGroupHealth(t, summary.Groups, "default")
	require.Nil(t, group.ConcurrencyUsed)
	require.EqualValues(t, 8, group.ConcurrencyLimit)
}

func TestPerfGroupConcurrencyExcludesHiddenChannels(t *testing.T) {
	server := setupRelayRedis(t, `{}`)
	original := ratio_setting.GroupCombinations2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(original)) })
	require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(`{"legacy":{"m1":1,"m2":2}}`))

	const hidden = `{"hide_group_concurrency":true}`
	channels := []Channel{
		{Id: 1, Group: "a,b", ConcurrencyLimit: common.GetPointer(5)},
		{Id: 2, Group: "a,c", ConcurrencyLimit: common.GetPointer(0), OtherSettings: hidden},
		{Id: 3, Group: "b,c", OtherSettings: hidden},
	}
	groups := []PerfGroupHealth{
		{Group: "a"}, {Group: "b"}, {Group: "legacy"},
		{Group: "combo", CombinationMembers: []PerfGroupCombinationMember{{Group: "a"}, {Group: "b"}, {Group: "c"}}},
		{Group: "c"},
	}
	expires := float64(time.Now().Unix() + 120)
	for _, channel := range channels {
		for _, suffix := range []string{":run", ":wait"} {
			_, err := server.ZAdd(relayChannelScope(channel.Id)+suffix, expires, "request")
			require.NoError(t, err)
		}
	}
	applyPerfGroupConcurrency(groups, channels)
	for _, group := range groups[:4] {
		require.False(t, group.ConcurrencyHidden, group.Group)
		require.EqualValues(t, 5, group.ConcurrencyLimit, group.Group)
		require.Equal(t, common.GetPointer(int64(2)), group.ConcurrencyUsed, group.Group)
	}
	require.True(t, groups[4].ConcurrencyHidden)
	require.Nil(t, groups[4].ConcurrencyUsed)
	require.Zero(t, groups[4].ConcurrencyLimit)

	// Restoring visibility picks up existing leases and the original unlimited limit.
	channels[1].OtherSettings = "{}"
	applyPerfGroupConcurrency(groups, channels)
	require.False(t, groups[4].ConcurrencyHidden)
	require.Zero(t, groups[4].ConcurrencyLimit)
	require.EqualValues(t, 2, *groups[4].ConcurrencyUsed)
	require.Zero(t, groups[3].ConcurrencyLimit)
	require.EqualValues(t, 4, *groups[3].ConcurrencyUsed)
}
