package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/routing"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestUsageLogRouteVisibilityAcrossRetry(t *testing.T) {
	truncateTables(t)
	c, info, id := startTestUsageLog(t, "route-visibility")
	plan := routing.Begin(c, "default", "bundle", "test-model")
	plan.Decision = routing.RouteDecision{ChannelID: 8, Attempt: 1, MaxAttempts: 2}
	TraceGroup(c, "combination", "bundle")
	GroupRouteStep{Reason: "member", Group: "first", Rank: 1}.Record(c)
	ChannelRouteStep{Reason: "affinity", Group: "first", Channel: 8}.Record(c)
	info.UsingGroup = "first"
	require.Nil(t, RebindRelayRoute(c, info, &Channel{Id: 8}))
	RecordErrorLog(c, 42, 8, "test-model", "", "status_code=503", 7, 1, false, "first", nil)
	plan.Decision.Attempt = 2
	plan.Decision.ChannelID = 9
	TraceGroup(c, "retry", "first")
	GroupRouteStep{Reason: "member", Group: "second", Rank: 2}.Record(c)
	ChannelRouteStep{Reason: "weighted", Group: "second", Channel: 9, Priority: 0, Candidates: 2, Weight: 3, TotalWeight: 10}.Record(c)
	info.UsingGroup = "second"
	require.Nil(t, RebindRelayRoute(c, info, &Channel{Id: 9}))

	check := func(logs []*Log, admin bool) {
		t.Helper()
		require.Len(t, logs, 1)
		log := logs[0]
		require.Equal(t, "second", log.Group)
		require.JSONEq(t, `[{"reason":"combination","group":"bundle"},{"reason":"member","group":"first","rank":1},{"reason":"retry","group":"first"},{"reason":"member","group":"second","rank":2}]`, gjson.Get(log.Other, "group_route").Raw)
		route := gjson.Get(log.Other, "admin_info.channel_route")
		if !admin {
			require.False(t, route.Exists())
			require.NotContains(t, log.Other, "route_decision")
			require.NotContains(t, log.Other, "total_weight")
			return
		}
		require.EqualValues(t, 9, gjson.Get(log.Other, "admin_info.route_decision.channel_id").Int())
		require.EqualValues(t, 2, route.Get("1.attempt").Int())
		require.Equal(t, "affinity", route.Get("0.reason").String())
		require.Equal(t, "weighted", route.Get("1.reason").String())
		require.True(t, route.Get("1.priority").Exists())
		require.EqualValues(t, 9, route.Get("1.channel").Int())
	}
	for _, finished := range []bool{false, true} {
		if finished {
			RecordConsumeLog(c, 42, RecordConsumeLogParams{TokenId: 7, ChannelId: 9, Group: info.UsingGroup, Other: map[string]any{"admin_info": map[string]any{"local_count_tokens": true}}})
			FinishRequestLog(c, info, nil)
		}
		for _, owner := range []int{42, 0} {
			logs, err := RefreshUsageLogs(owner, []int{id}, nil)
			require.NoError(t, err)
			check(logs, owner == 0)
			if finished && owner == 0 {
				require.True(t, gjson.Get(logs[0].Other, "admin_info.local_count_tokens").Bool())
				require.EqualValues(t, 8, gjson.Get(logs[0].Other, "admin_info.retry_errors.0.channel").Int())
			}
		}
		logs, _, err := GetUserLogs(42, 0, 0, 0, "", "", 0, 10, "", "", UsageLogFilter{})
		require.NoError(t, err)
		check(logs, false)
		logs, err = GetLogByTokenId(7)
		require.NoError(t, err)
		check(logs, false)
		logs, _, err = GetAllLogs(0, 0, 0, "", "", 0, 10, 0, "", "", UsageLogFilter{})
		require.NoError(t, err)
		check(logs, true)
	}
}

func TestResponsesSSEFallbackMarkerOnlyVisibleToAdmins(t *testing.T) {
	truncateTables(t)
	// The client used SSE throughout. Only the channel transport changed.
	log := &Log{
		UserId: 42, TokenId: 7, Type: LogTypeConsume, IsStream: true, Status: "completed",
		Other: `{"ws_sse_fallback_started":true,"stream_status":{"status":"ok"},"admin_info":{"local_count_tokens":true}}`,
	}
	require.NoError(t, LOG_DB.Create(log).Error)
	check := func(rows []*Log, admin bool) {
		t.Helper()
		require.Len(t, rows, 1)
		require.True(t, rows[0].IsStream)
		require.Equal(t, "completed", rows[0].Status)
		if admin {
			require.JSONEq(t, log.Other, rows[0].Other)
		} else {
			require.JSONEq(t, `{"stream_status":{"status":"ok"},"admin_info":{"local_count_tokens":true}}`, rows[0].Other)
		}
	}
	rows, _, err := GetUserLogs(42, 0, 0, 0, "", "", 0, 10, "", "", UsageLogFilter{})
	require.NoError(t, err)
	check(rows, false)
	rows, err = GetLogByTokenId(7)
	require.NoError(t, err)
	check(rows, false)
	for _, owner := range []int{42, 0} {
		rows, err = RefreshUsageLogs(owner, []int{log.Id}, nil)
		require.NoError(t, err)
		check(rows, owner == 0)
	}
	rows, _, err = GetAllLogs(0, 0, 0, "", "", 0, 10, 0, "", "", UsageLogFilter{})
	require.NoError(t, err)
	check(rows, true)
}

func TestChannelRouteReflectsActualSelectionPool(t *testing.T) {
	truncateTables(t)
	original := common.MemoryCacheEnabled
	t.Cleanup(func() { common.MemoryCacheEnabled = original; InitChannelCache() })
	for i, weight := range []uint{3, 7, 90} {
		priority := int64(8)
		if i == 2 {
			priority = 0
		}
		ch := &Channel{Id: i + 1, Group: "test", Models: "m", Status: common.ChannelStatusEnabled, Priority: &priority, Weight: &weight}
		require.NoError(t, DB.Create(ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
	}
	for _, cached := range []bool{false, true} {
		common.MemoryCacheEnabled = cached
		InitChannelCache()
		ch, step, err := SelectChannelWithTrace("test", "m", 0, nil)
		require.NoError(t, err)
		require.Equal(t, ch.Id, step.Channel)
		require.Equal(t, 2, step.Candidates)
		require.EqualValues(t, 8, step.Priority)
		require.Equal(t, "weighted", step.Reason)
		require.Equal(t, 10, step.TotalWeight)
		require.Equal(t, ch.GetWeight(), step.Weight)
		_, step, err = SelectChannelWithTrace("test", "m", 1, []int{ch.Id})
		require.NoError(t, err)
		require.Equal(t, ChannelRouteStep{Reason: "priority", Group: "test", Channel: 3, Candidates: 1, PriorityRetry: 1}, step)
	}
}
