package model

import (
	"context"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestLogStatConcurrencySeparateFromConsumption(t *testing.T) {
	truncateTables(t)
	today := time.Now()
	midnight := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location()).Unix()
	now := today.Unix()
	pending := Log{
		UserId: 42, Type: LogTypePending, Status: "in_progress", CreatedAt: midnight - 1, HeartbeatAt: now,
		ModelName: "my_model", TokenName: "key", ChannelId: 3, Group: "g", Other: `{"session":"abc-123"}`,
	}
	queued := pending
	queued.Status, queued.CreatedAt = "queued", now
	other := pending
	other.ModelName = "myXmodel"
	settled := queued
	settled.Type, settled.Status = LogTypeConsume, "completed"
	settled.Quota, settled.PromptTokens, settled.CompletionTokens = 17, 11, 4
	settled.CacheTokens, settled.CacheCreationTokens = 7, 3
	require.NoError(t, LOG_DB.Create(&[]Log{pending, queued, other, settled}).Error)

	filter := UsageLogFilter{UserID: 42, ChannelAffinityKey: "abc-123"}
	stat, err := SumUsedQuota(LogTypeConsume, midnight, now, "my_%", "key", 3, "g", filter)
	require.NoError(t, err)
	require.Equal(t, Stat{
		Concurrency: 2, Quota: 17, Rpm: 1, Tpm: 15,
		PromptTokens: 11, CompletionTokens: 4, CacheTokens: 7, CacheCreationTokens: 3,
	}, stat)

	// Even a historical error-only page should show the same active requests.
	stat, err = SumUsedQuota(LogTypeError, midnight-86400, midnight-2, "my_%", "key", 3, "g", filter)
	require.NoError(t, err)
	require.Equal(t, Stat{Concurrency: 2, Rpm: 1, Tpm: 15}, stat)
	filter.ChannelAffinityKey = "other-session"
	stat, err = SumUsedQuota(LogTypeUnknown, 0, 0, "", "", 0, "", filter)
	require.NoError(t, err)
	require.Zero(t, stat.Concurrency)
}

func TestCompactionLogLivePagination(t *testing.T) {
	setupRelayRedis(t, `{}`)
	history := Log{UserId: 42, Type: LogTypeConsume, Quota: 7, Other: `{"request_path":"/v1/responses/compact"}`}
	require.NoError(t, LOG_DB.Create(&history).Error)
	for _, other := range []map[string]any{
		{"request_path": responsesCompactPath},
		{"native_compaction_v2": true},
		{"request_path": "/v1/responses"},
	} {
		c, info := relayRequest(42, "selected")
		require.Nil(t, BeginRequestLog(c, info, other))
		defer FinishRequestLog(c, info, nil)
	}
	filter := UsageLogFilter{CompactionOnly: true}
	logs, total, err := GetUserLogs(42, 0, 0, 0, "", "", 1, 2, "", "", filter)
	require.NoError(t, err)
	require.EqualValues(t, 3, total)
	require.Len(t, logs, 2)
	require.NotEmpty(t, logs[0].LiveID)
	require.True(t, isCompactionLog(logs[0].Other))
	require.Equal(t, history.Id, logs[1].Id)
	stat, err := SumUsedQuota(0, 0, 0, "", "", 0, "", filter)
	require.NoError(t, err)
	require.Equal(t, 2, stat.Concurrency)
	require.EqualValues(t, 7, stat.Quota)
}

func TestLogStatRedisConcurrency(t *testing.T) {
	setupRelayRedis(t, `{"group_default":1}`)
	c, info := relayRequest(42, "selected")
	c.Set("channel_id", 3)
	c.Set("token_name", "key")
	info.StartTime = time.Now().Add(-2 * time.Minute)
	require.Nil(t, BeginRequestLog(c, info, nil))
	defer FinishRequestLog(c, info, nil)

	w, waiting := relayRequest(99, "selected")
	ctx, cancel := context.WithCancel(context.Background())
	w.Request = w.Request.WithContext(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := BeginRequestLog(w, waiting, nil)
		FinishRequestLog(w, waiting, err)
	}()
	defer func() { cancel(); <-done }()
	require.Eventually(t, func() bool {
		return common.RDB.HLen(ctx, relayQueued).Val() == 1
	}, 2*time.Second, 10*time.Millisecond)

	stat, err := SumUsedQuota(LogTypeUnknown, 0, 0, "", "", 0, "", UsageLogFilter{})
	require.NoError(t, err)
	require.Equal(t, Stat{Concurrency: 2}, stat)
	stat, err = SumUsedQuota(LogTypeConsume, 1, 2, "%model", "", 0, "selected", UsageLogFilter{RequestID: info.RequestId})
	require.NoError(t, err)
	require.Equal(t, 2, stat.Concurrency, "requests sharing a client ID have separate lifecycles")
	stat, err = SumUsedQuota(LogTypeUnknown, 0, 0, "", "key", 3, "selected", UsageLogFilter{UserID: 99})
	require.NoError(t, err)
	require.Zero(t, stat.Concurrency)
	stat, err = SumUsedQuota(LogTypeError, 1, 2, "", "", 0, "", UsageLogFilter{UserID: 99})
	require.NoError(t, err)
	require.Equal(t, 1, stat.Concurrency)

	cancel()
	<-done
	stat, err = SumUsedQuota(LogTypeUnknown, 0, 0, "", "", 0, "", UsageLogFilter{})
	require.NoError(t, err)
	require.Equal(t, Stat{Concurrency: 1}, stat)
}
