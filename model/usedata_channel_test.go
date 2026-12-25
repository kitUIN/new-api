package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestChannelQuotaData(t *testing.T) {
	truncateTables(t)
	// Only the main DB has channel names and user profiles.
	logs, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	db, err := logs.DB()
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	old := LOG_DB
	LOG_DB = logs
	t.Cleanup(func() { LOG_DB = old; db.Close() })
	require.NoError(t, logs.AutoMigrate(&Log{}))
	require.NoError(t, DB.Create(&[]Channel{{Id: 1, Name: "shared"}, {Id: 2, Name: "shared"}}).Error)
	require.NoError(t, DB.Create(&User{Id: 7, Username: "alice", DisplayName: "Alice", QQId: "123"}).Error)
	require.NoError(t, logs.Create(&[]Log{
		{ChannelId: 1, Type: LogTypeConsume, CreatedAt: 10, ModelName: "m", Group: "a", UserId: 7, Username: "alice", Quota: 20, PromptTokens: 50, CompletionTokens: 5, CacheTokens: 12, CacheCreationTokens: 6, Other: `{"first_response_ms":100,"frt":99,"total_ms":450}`},
		{ChannelId: 1, Type: LogTypeConsume, CreatedAt: 20, ModelName: "m", Group: "b", UserId: 8, Username: "bob", Quota: 10, PromptTokens: 10, CompletionTokens: 2, UseTime: 1, Other: `{"frt":200}`},
		{ChannelId: 1, Type: LogTypeConsume, CreatedAt: 15, ModelName: "n", UserId: 7, Username: "alice", Quota: 3},
		{ChannelId: 2, Type: LogTypeConsume, CreatedAt: 15, ModelName: "m", UserId: 7, Username: "alice", Quota: 5},
		{ChannelId: 3, Type: LogTypeConsume, CreatedAt: 15, ModelName: "m", UserId: 7, Username: "alice"},
		{ChannelId: 1, Type: LogTypeConsume, CreatedAt: 9, Quota: 100},
		{ChannelId: 1, Type: LogTypeConsume, CreatedAt: 21, Quota: 100},
		{ChannelId: 1, Type: LogTypeError, CreatedAt: 15, UserId: 9},
		{ChannelId: 1, Type: LogTypePending, CreatedAt: 15, UserId: 9},
		{ChannelId: 0, Type: LogTypeConsume, CreatedAt: 15, UserId: 9, Quota: 100},
	}).Error)

	rows, err := GetChannelQuotaData(t.Context(), 10, 20, 0, "model", true)
	require.NoError(t, err)
	require.Len(t, rows, 4)
	byChannel := make(map[int]ChannelQuotaData)
	for _, row := range rows {
		if row.ModelName == "m" {
			byChannel[row.ChannelID] = row
		}
	}
	require.Len(t, byChannel, 3)
	require.Equal(t, ChannelQuotaData{
		QuotaDataUser: QuotaDataUser{Quota: 30}, ChannelID: 1, ChannelName: "shared", ModelName: "m", Count: 2,
		PromptTokens: 60, CompletionTokens: 7, TokenUsed: 67, CacheReadTokens: 12, CacheWriteTokens: 6,
		LatencyCount: 2, TotalLatencyMs: 1450, TTFTCount: 2, TotalTTFTMs: 300, PerfCompletionTokens: 7, TotalTPSLatencyMs: 1450,
	}, byChannel[1])
	require.Equal(t, "shared", byChannel[2].ChannelName)
	require.EqualValues(t, 5, byChannel[2].Quota)
	require.Empty(t, byChannel[3].ChannelName)
	require.EqualValues(t, 1, byChannel[3].Count)
	require.Zero(t, byChannel[3].LatencyCount)

	rows, err = GetChannelQuotaData(t.Context(), 10, 20, 8, "model", true)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.EqualValues(t, 10, rows[0].Quota)
	require.Zero(t, rows[0].LatencyCount)

	rows, err = GetChannelQuotaData(t.Context(), 10, 20, 7, "user", false)
	require.NoError(t, err)
	require.Len(t, rows, 3)
	for _, row := range rows {
		require.Equal(t, 7, row.UserID)
		require.Equal(t, "Alice", row.DisplayName)
		require.Equal(t, "123", row.QQId)
		if row.ChannelID == 1 {
			require.EqualValues(t, 23, row.Quota)
			require.EqualValues(t, 2, row.Count)
		}
	}
	users, err := GetChannelQuotaUsers(t.Context(), 10, 20)
	require.NoError(t, err)
	require.ElementsMatch(t, []*QuotaDataUser{
		{UserID: 7, Username: "alice", DisplayName: "Alice", QQId: "123", Quota: 28},
		{UserID: 8, Username: "bob", Quota: 10},
	}, users)
}
