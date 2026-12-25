package controller

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestTaskLogUserProfile(t *testing.T) {
	db := setupUserQuotaTest(t)
	require.NoError(t, db.Create(&model.User{Id: 42, Username: "account", DisplayName: "Nickname", QQId: "12345"}).Error)
	tasks := []*model.Task{{UserId: 42}}
	admin := tasksToDto(tasks, true)
	require.Equal(t, "Nickname", admin[0].DisplayName)
	require.Equal(t, "account", admin[0].Username)
	require.Equal(t, "12345", admin[0].QQId)
	self := tasksToDto(tasks, false)
	require.Empty(t, self[0].DisplayName)
	require.Empty(t, self[0].Username)
}

func TestUsageLogFilterScopes(t *testing.T) {
	db := setupUserQuotaTest(t)
	require.NoError(t, db.Create(&[]model.Log{
		{UserId: 42, Type: model.LogTypeConsume, Quota: 12, Other: `{"request_client":"codex"}`},
		{UserId: 42, Type: model.LogTypeConsume, Quota: 30, Other: `{"request_client":"codex-desktop"}`},
		{UserId: 99, Type: model.LogTypeConsume, Quota: 77, Other: `{"request_client":"codex"}`},
	}).Error)
	for _, tc := range []struct {
		path    string
		handler gin.HandlerFunc
		want    int
	}{
		{"/api/log/", GetAllLogs, 77},
		{"/api/log/stat", GetLogsStat, 77},
		{"/api/log/self", GetUserLogs, 12},
		{"/api/log/self/stat", GetLogsSelfStat, 12},
	} {
		t.Run(tc.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Set("id", 42)
			c.Request = httptest.NewRequest(http.MethodGet, tc.path+"?user_id=99&username=other&request_client=codex", nil)
			tc.handler(c)
			require.Equal(t, http.StatusOK, response.Code)
			var result struct {
				Success bool `json:"success"`
				Data    struct {
					Items []model.Log `json:"items"`
					Quota money.USD   `json:"quota"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
			require.True(t, result.Success)
			if result.Data.Items != nil {
				require.Len(t, result.Data.Items, 1)
				require.Equal(t, money.USD(tc.want), result.Data.Items[0].Quota)
			} else {
				require.Equal(t, money.USD(tc.want), result.Data.Quota)
			}
		})
	}
}

func TestCompactionLogFilterScopes(t *testing.T) {
	db := setupUserQuotaTest(t)
	require.NoError(t, db.Create(&[]model.Log{
		{UserId: 42, Type: model.LogTypeConsume, Quota: 12, Other: `{"native_compaction_v2":true,"request_client":"codex"}`},
		{UserId: 42, Type: model.LogTypeConsume, Quota: 7, Other: `{"request_path":"/v1/responses/compact"}`},
		{UserId: 42, Type: model.LogTypeConsume, Quota: 20, Other: `{"request_path":"/v1/responses","native_compaction_v2":false}`},
		{UserId: 42, Type: model.LogTypeConsume, Quota: 30, Other: `{"nested":{"native_compaction_v2":true,"request_path":"/v1/responses/compact"}}`},
		{UserId: 42, Type: model.LogTypeConsume, Quota: 40, Other: `{"native_compaction_v2":"true"}`},
		{UserId: 42, Type: model.LogTypeError, Other: `{"native_compaction_v2":true}`},
		{UserId: 99, Type: model.LogTypeConsume, Quota: 77, Other: `{"request_path":"/v1/responses/compact"}`},
	}).Error)
	for _, tc := range []struct {
		query        string
		handler      gin.HandlerFunc
		total, quota int
	}{
		{"compaction=true&page_size=1", GetAllLogs, 4, 0},
		{"compaction=true&user_id=99", GetUserLogs, 3, 0},
		{"compaction=true&type=2", GetUserLogs, 2, 0},
		{"compaction=true&request_client=codex", GetAllLogs, 1, 0},
		{"compaction=true", GetLogsStat, 0, 96},
		{"compaction=true&user_id=99", GetLogsSelfStat, 0, 19},
		{"type=2", GetUserLogs, 5, 0},
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Set("id", 42)
		c.Request = httptest.NewRequest(http.MethodGet, "/?"+tc.query, nil)
		tc.handler(c)
		var result struct {
			Success bool `json:"success"`
			Data    struct {
				Total int
				Quota money.USD
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &result))
		require.True(t, result.Success, tc.query)
		require.Equal(t, tc.total, result.Data.Total, tc.query)
		require.Equal(t, money.USD(tc.quota), result.Data.Quota, tc.query)
	}
}

func TestUsageLogStatConcurrencyScopes(t *testing.T) {
	db := setupUserQuotaTest(t)
	require.NoError(t, db.Create(&[]model.Log{
		{UserId: 42, Username: "alice", Type: model.LogTypePending, Status: "in_progress", RequestId: "first", Other: `{"request_client":"codex"}`},
		{UserId: 42, Username: "alice", Type: model.LogTypePending, Status: "queued", RequestId: "second", Other: `{"request_client":"codex"}`},
		{UserId: 99, Username: "bob", Type: model.LogTypePending, Status: "queued", RequestId: "first", Other: `{"request_client":"desktop"}`},
		{UserId: 42, Username: "alice", Type: model.LogTypeConsume, Status: "completed", Quota: 12, Other: `{"request_client":"codex"}`},
	}).Error)

	for _, tc := range []struct {
		name        string
		handler     gin.HandlerFunc
		query       string
		want, quota int
	}{
		{"admin total", GetLogsStat, "p=3&page_size=1", 3, 12},
		{"admin user ID wins", GetLogsStat, "user_id=99&username=alice", 1, 0},
		{"admin username", GetLogsStat, "username=alice", 2, 12},
		{"admin client", GetLogsStat, "request_client=desktop", 1, 0},
		{"self ignores other owner", GetLogsSelfStat, "user_id=99&username=bob&page_size=1", 2, 12},
		{"self request", GetLogsSelfStat, "request_id=first&type=7", 1, 12},
		{"self other client", GetLogsSelfStat, "request_client=desktop", 0, 0},
		{"self consuming history", GetLogsSelfStat, "type=2", 2, 12},
		{"admin past errors", GetLogsStat, "type=5&start_timestamp=1&end_timestamp=2", 3, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Set("id", 42)
			c.Request = httptest.NewRequest(http.MethodGet, "/?"+tc.query, nil)
			tc.handler(c)
			require.Equal(t, http.StatusOK, response.Code)
			var result struct {
				Success bool `json:"success"`
				Data    struct {
					Concurrency *int      `json:"concurrency"`
					Quota       money.USD `json:"quota"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
			require.True(t, result.Success)
			require.NotNil(t, result.Data.Concurrency)
			require.Equal(t, tc.want, *result.Data.Concurrency)
			require.Equal(t, money.USD(tc.quota), result.Data.Quota)
		})
	}

	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/log/self/stat?user_id=42", nil)
	GetLogsSelfStat(c)
	require.Equal(t, http.StatusUnauthorized, response.Code)
}
