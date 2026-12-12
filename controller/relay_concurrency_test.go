package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestRelayConcurrencyHTTPRejection(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	oldRedis, oldEnabled, oldLogs, oldPolicy := common.RDB, common.RedisEnabled, common.LogConsumeEnabled, setting.RelayConcurrencyJSON()
	defer func() {
		common.RDB, common.RedisEnabled, common.LogConsumeEnabled = oldRedis, oldEnabled, oldLogs
		_ = setting.UpdateRelayConcurrency(oldPolicy)
	}()
	common.RDB, common.RedisEnabled, common.LogConsumeEnabled = client, true, false
	require.NoError(t, setting.UpdateRelayConcurrency(`{"users":{"42":1},"groups":{"member":1}}`))
	first, _ := gin.CreateTestContext(httptest.NewRecorder())
	first.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	info := &relaycommon.RelayInfo{UserId: 42, TokenId: 1, UsingGroup: "member", StartTime: time.Now()}
	require.Nil(t, model.BeginRequestLog(first, info, nil))
	defer model.FinishRequestLog(first, info, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	second, _ := gin.CreateTestContext(httptest.NewRecorder())
	second.Request = httptest.NewRequest("POST", "/v1/responses", nil).WithContext(ctx)
	wait := &relaycommon.RelayInfo{UserId: 42, TokenId: 2, UsingGroup: "member", StartTime: time.Now()}
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := model.BeginRequestLog(second, wait, nil)
		model.FinishRequestLog(second, wait, err)
	}()
	defer func() { cancel(); <-done }()
	require.Eventually(t, func() bool { return client.ZCard(ctx, "new-api:{relay}:user:42:wait").Val() == 1 }, time.Second, 10*time.Millisecond)
	for _, tc := range []struct{ group, message string }{
		{"member", "“member”分组并发达到限制上限1/1"},
		{"other", "用户并发限制达到上限1/1"},
	} {
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"unpriced-model","messages":[{"role":"user","content":"test"}]}`)).WithContext(ctx)
		c.Request.Header.Set("Content-Type", "application/json")
		common.SetContextKey(c, constant.ContextKeyUserId, 42)
		common.SetContextKey(c, constant.ContextKeyTokenId, 3)
		common.SetContextKey(c, constant.ContextKeyTokenGroup, "combination")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, tc.group)
		common.SetContextKey(c, constant.ContextKeyOriginalModel, "unpriced-model")
		c.Set(common.RequestIdKey, "local-limit")
		Relay(c, types.RelayFormatOpenAI)
		require.Equal(t, 429, response.Code)
		require.Equal(t, tc.message, gjson.Get(response.Body.String(), "error.message").String())
		require.Empty(t, c.GetStringSlice("use_channel"))
	}
}
