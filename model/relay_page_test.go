package model

import (
	"github.com/QuantumNous/new-api/internal/admission"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestRelayIndexedLivePageAndCursor(t *testing.T) {
	setupRelayRedis(t, `{"user_default":3}`)
	ctx := t.Context()
	c, info := relayRequest(42, "a")
	c.Set("channel_id", 7)
	require.Nil(t, BeginRequestLog(c, info, nil))
	defer FinishRequestLog(c, info, nil)
	live := func(group string, channel int) int {
		logs, count := (liveLogQuery{group: group, channel: channel}).page(0, 0, 20)
		require.Len(t, logs, count)
		return count
	}
	require.Equal(t, 1, live("a", 7))
	require.Equal(t, 1, live("a", 0))
	info.UsingGroup = "b"
	require.Nil(t, RebindRelayRoute(c, info, &Channel{Id: 8}))
	require.Zero(t, live("a", 0))
	require.Zero(t, live("", 7))
	require.Equal(t, 1, live("b", 8))
	require.EqualValues(t, 1, common.RDB.ZCard(ctx, relayGroupScope("b")+":live").Val())
	require.NoError(t, DB.Create(&[]Log{{Id: 1, UserId: 42}, {Id: 2, UserId: 43}, {Id: 3, UserId: 42}, {Id: 4, UserId: 42}}).Error)
	rows, total, err := GetUserLogs(42, 0, 0, 0, "", "", 0, 2, "", "", UsageLogFilter{})
	require.NoError(t, err)
	require.EqualValues(t, 4, total)
	require.Len(t, rows, 2)
	require.Equal(t, 4, rows[1].Id)
	require.NoError(t, DB.Create(&Log{Id: 5, UserId: 42}).Error)
	rows, total, err = GetUserLogs(42, 0, 0, 0, "", "", 2, 2, "", "", UsageLogFilter{BeforeID: 4, SkipTotal: true})
	require.NoError(t, err)
	require.EqualValues(t, -1, total)
	require.Len(t, rows, 2)
	require.Equal(t, 3, rows[0].Id)
	require.Equal(t, 1, rows[1].Id)
	FinishRequestLog(c, info, nil)
	require.Zero(t, common.RDB.ZCard(ctx, relayGroupScope("b")+":live").Val())
	require.Zero(t, common.RDB.HLen(ctx, relayLive+":routes").Val())
}

func TestReleaseNotifiesQueueHead(t *testing.T) {
	setupRelayRedis(t, `{"user_default":1}`)
	ctx := t.Context()
	sub := common.RDB.Subscribe(ctx, relayWakeTopic)
	defer sub.Close()
	_, err := sub.Receive(ctx)
	require.NoError(t, err)
	first := newRelayLease(42)
	second := newRelayLease(42)
	first.group, second.group = "g", "g"
	first.tracked, second.tracked = true, true
	a, b := pendingUsageLog{Session: admission.Session[relayLease]{Lease: first}}, pendingUsageLog{Session: admission.Session[relayLease]{Lease: second}}
	limits := relayLimits{caps: [4]int{0, 1, 0, 0}, queue: 1}
	code, apiErr := a.tryAdmission(ctx, limits, nil, false)
	require.Nil(t, apiErr)
	require.Equal(t, 1, code)
	code, apiErr = b.tryAdmission(ctx, limits, nil, false)
	require.Nil(t, apiErr)
	require.Zero(t, code)
	require.NoError(t, a.release(nil))
	select {
	case msg := <-sub.Channel():
		require.Equal(t, second.id, msg.Payload)
	case <-time.After(time.Second):
		t.Fatal("missing admission notification")
	}
	require.NoError(t, b.release(nil))
}

func TestEmptyHistoryReturnsArray(t *testing.T) {
	truncateTables(t)
	rows, count, err := GetUserLogs(1, 0, 0, 0, "", "", 0, 20, "", "", UsageLogFilter{})
	require.NoError(t, err)
	require.NotNil(t, rows)
	require.Empty(t, rows)
	require.Zero(t, count)
}
