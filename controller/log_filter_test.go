package controller

import (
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
					Quota int         `json:"quota"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
			require.True(t, result.Success)
			if result.Data.Items != nil {
				require.Len(t, result.Data.Items, 1)
				require.Equal(t, tc.want, result.Data.Items[0].Quota)
			} else {
				require.Equal(t, tc.want, result.Data.Quota)
			}
		})
	}
}
