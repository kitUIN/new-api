package controller

import (
	"context"
	"fmt"
	"github.com/QuantumNous/new-api/pkg/money"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRelayUsageLogVisibleWhileUpstreamIsStillRunning(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.BillingOperation{}, &model.UsageJournal{}, &model.Log{}, &model.User{}, &model.Channel{}, &model.PerfMetricBucket{}))
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldCount, oldConsume, oldRetry := constant.CountToken, common.LogConsumeEnabled, common.RetryTimes
	oldRatios := ratio_setting.TokenPricesSnapshot()
	oldFree := operation_setting.GetQuotaSetting().EnableFreeModelPreConsume
	model.DB, model.LOG_DB = db, db
	constant.CountToken, common.LogConsumeEnabled, common.RetryTimes = false, true, 0
	operation_setting.GetQuotaSetting().EnableFreeModelPreConsume = false
	ratio_setting.PublishTokenPrices(ratio_setting.TokenCatalog{"live-log-test": {Input: 0, Output: 0}})
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		constant.CountToken, common.LogConsumeEnabled, common.RetryTimes = oldCount, oldConsume, oldRetry
		operation_setting.GetQuotaSetting().EnableFreeModelPreConsume = oldFree
		ratio_setting.PublishTokenPrices(oldRatios)
		_ = sqlDB.Close()
	})
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chat-1","model":"live-log-test","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12}}`))
	}))
	defer server.Close()
	defer once.Do(func() { close(release) })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"live-log-test","messages":[{"role":"user","content":"hello"}]}`)).WithContext(ctx)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(common.RequestIdKey, "live-log-request")
	c.Set("id", 42)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
	common.SetContextKey(c, constant.ContextKeyTokenGroup, "default")
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "live-log-test")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelId, 1)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
	common.SetContextKey(c, constant.ContextKeyChannelKey, "test-key")
	common.SetContextKey(c, constant.ContextKeyIsPlayground, true)
	done := make(chan struct{})
	go func() { defer close(done); Relay(c, types.RelayFormatOpenAI) }()
	select {
	case <-started:
	case <-done:
		t.Fatal("relay ended before upstream call")
	case <-ctx.Done():
		t.Fatal("upstream did not start")
	}
	var log model.Log
	require.NoError(t, db.First(&log).Error)
	require.Equal(t, model.LogTypePending, log.Type)
	require.Equal(t, "in_progress", log.Status)
	require.Zero(t, log.Quota)
	id := log.Id
	once.Do(func() { close(release) })
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("relay did not finish")
	}
	var logs []model.Log
	require.NoError(t, db.Find(&logs).Error)
	require.Len(t, logs, 1)
	require.Equal(t, id, logs[0].Id)
	require.Equal(t, "completed", logs[0].Status)
	require.Equal(t, 10, logs[0].PromptTokens)
	require.Equal(t, 2, logs[0].CompletionTokens)
}

func TestManagedCodexRoundSettlesOnce(t *testing.T) {
	const progress = `data: {"type":"response.in_progress","response":{"usage":{"input_tokens":100,"output_tokens":10}}}` + "\n\n"
	const delta = `data: {"type":"response.output_text.delta","output_index":0,"delta":"part"}` + "\n\n"
	for _, tc := range []struct {
		name, wire, expected string
		totalOnly            bool
	}{
		{"cancel", progress + `data: {"type":"response.cancelled","response":{"id":"resp_test","status":"cancelled"}}`, "cancelled", false},
		{"failed", delta + `data: {"type":"response.failed","response":{"id":"resp_test","error":{"code":"server_error","message":"metered failure"},"usage":{"input_tokens":100,"output_tokens":10}}}`, "metered failure", false},
		{"failed_after_progress", progress + delta + `data: {"type":"error","message":"metered failure"}`, "metered failure", false},
		{"total_only", `data: {"type":"response.completed","response":{"id":"resp_test","output":[],"usage":{"total_tokens":110}}}`, "resp_test", true},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.name, stream), func(t *testing.T) {
				testManagedCodexSettlement(t, tc.wire, tc.expected, tc.totalOnly, stream)
			})
		}
	}
}

func testManagedCodexSettlement(t *testing.T, wire, expected string, totalOnly, stream bool) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.BillingOperation{}, &model.UsageJournal{}, &model.Log{}, &model.Channel{}, &model.OpenAIAccount{}, &model.UpstreamWindowSnapshot{}, &model.PerfMetricBucket{}))
	oldRedis, oldBatch, oldSQLite := common.RedisEnabled, common.BatchUpdateEnabled, common.UsingSQLite
	common.RedisEnabled, common.BatchUpdateEnabled, common.UsingSQLite = false, false, true
	t.Cleanup(func() {
		common.RedisEnabled, common.BatchUpdateEnabled, common.UsingSQLite = oldRedis, oldBatch, oldSQLite
	})
	oldDB, oldLogs := model.DB, model.LOG_DB
	oldCount, oldConsume, oldRetry := constant.CountToken, common.LogConsumeEnabled, common.RetryTimes
	oldRatios := ratio_setting.TokenPricesSnapshot()
	model.DB, model.LOG_DB = db, db
	constant.CountToken, common.LogConsumeEnabled, common.RetryTimes = false, true, 2
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogs
		constant.CountToken, common.LogConsumeEnabled, common.RetryTimes = oldCount, oldConsume, oldRetry
		ratio_setting.PublishTokenPrices(oldRatios)
		_ = sqlDB.Close()
	})
	ratio_setting.PublishTokenPrices(ratio_setting.TokenCatalog{"codex-cancel-test": {Input: 2, Output: 2}})
	require.NoError(t, db.Create(&model.User{Id: 42, Username: "cancel", Quota: 1000000, DividendQuota: 50}).Error)
	require.NoError(t, db.Create(&model.OpenAIAccount{ID: 1, Identity: "mock", Name: "local"}).Error)
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Codex-Secondary-Window-Minutes", "10080")
		w.Header().Set("X-Codex-Secondary-Used-Percent", "5")
		w.Header().Set("X-Codex-Secondary-Reset-After-Seconds", "50000")
		attempts.Add(1)
		_, _ = w.Write([]byte(wire + "\n\n"))
	}))
	defer server.Close()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest("POST", "/v1/responses", strings.NewReader(fmt.Sprintf(`{"model":"codex-cancel-test","input":"hello","stream":%t}`, stream)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(common.RequestIdKey, "codex-cancel-test")
	c.Set("id", 42)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
	common.SetContextKey(c, constant.ContextKeyTokenGroup, "default")
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "codex-cancel-test")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
	common.SetContextKey(c, constant.ContextKeyChannelId, 1)
	common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, 1)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
	common.SetContextKey(c, constant.ContextKeyChannelKey, `{"access_token":"test","account_id":"test"}`)
	common.SetContextKey(c, constant.ContextKeyIsPlayground, true)
	common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
	Relay(c, types.RelayFormatOpenAIResponses)
	require.Contains(t, rec.Body.String(), expected)
	require.EqualValues(t, 1, attempts.Load())
	var logs []model.Log
	require.NoError(t, db.Find(&logs).Error)
	require.Len(t, logs, 1)
	entry := logs[0]
	require.Equal(t, model.LogTypeConsume, entry.Type)
	if totalOnly {
		require.Equal(t, 110, entry.PromptTokens)
		require.Zero(t, entry.CompletionTokens)
		require.Contains(t, entry.Other, "codex_total_only")
	} else {
		require.Equal(t, 100, entry.PromptTokens)
		require.Equal(t, 10, entry.CompletionTokens)
	}
	require.Greater(t, entry.Quota, money.USD(50))
	var other struct {
		Temporary money.USD `json:"temporary_quota_used"`
	}
	require.NoError(t, common.UnmarshalJsonStr(entry.Other, &other))
	require.Equal(t, money.USD(50), other.Temporary)
	require.NotNil(t, entry.UpstreamWindow)
	require.Equal(t, model.LocalOpenAIProvider, entry.UpstreamWindow.BaseURL)
	require.NotEmpty(t, entry.UpstreamWindow.WindowKey)
	var user model.User
	require.NoError(t, db.First(&user, 42).Error)
	require.Zero(t, user.DividendQuota)
	require.Equal(t, 1000050-entry.Quota, user.Quota)
}
