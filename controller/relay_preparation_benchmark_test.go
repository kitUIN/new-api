package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type benchQueries struct {
	logger.Interface
	count atomic.Int64
}

func (q *benchQueries) Trace(context.Context, time.Time, func() (string, int64), error) {
	q.count.Add(1)
}

type firstWrite struct {
	*httptest.ResponseRecorder
	first time.Time
}

func (w *firstWrite) Write(data []byte) (int, error) {
	if w.first.IsZero() {
		w.first = time.Now()
	}
	return w.ResponseRecorder.Write(data)
}

// One local, unqueued HTTP request at a time. Measure the time at which the
// stub receives the request and the first downstream body byte independently.
func BenchmarkRelayRound(b *testing.B) {
	queries := &benchQueries{Interface: logger.Discard}
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: queries})
	require.NoError(b, err)
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()
	require.NoError(b, db.AutoMigrate(&model.BillingOperation{}, &model.UsageJournal{}, &model.Log{}, &model.User{}, &model.Channel{}, &model.PerfMetricBucket{}))
	oldDB, oldLog, oldRedis, oldCount, oldLogEnabled, book := model.DB, model.LOG_DB, common.RedisEnabled, constant.CountToken, common.LogConsumeEnabled, ratio_setting.CurrentPrices()
	defer func() {
		model.DB, model.LOG_DB, common.RedisEnabled, constant.CountToken, common.LogConsumeEnabled = oldDB, oldLog, oldRedis, oldCount, oldLogEnabled
		ratio_setting.PublishPrices(book)
	}()
	model.DB, model.LOG_DB, common.RedisEnabled, constant.CountToken, common.LogConsumeEnabled = db, db, false, false, true
	require.NoError(b, db.Create(&model.User{Id: 42, Username: "bench", Quota: 10000 * money.Dollar}).Error)
	ratio_setting.PublishTokenPrices(ratio_setting.TokenCatalog{"bench-model": {Input: 1, Output: 2}})
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	seen := make(chan time.Time, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- time.Now()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"response","model":"bench-model","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12}}`))
	}))
	defer server.Close()
	start, first := make([]time.Duration, 0, b.N), make([]time.Duration, 0, b.N)
	b.ReportAllocs()
	queries.count.Store(0)
	b.ResetTimer()
	for range b.N {
		out := &firstWrite{ResponseRecorder: httptest.NewRecorder()}
		c, _ := gin.CreateTestContext(out)
		c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"bench-model","messages":[{"role":"user","content":"hello"}]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set(common.RequestIdKey, model.GenerateTaskID())
		c.Set("id", 42)
		common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenGroup, "default")
		common.SetContextKey(c, constant.ContextKeyOriginalModel, "bench-model")
		common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
		common.SetContextKey(c, constant.ContextKeyChannelId, 1)
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
		common.SetContextKey(c, constant.ContextKeyChannelKey, "test-key")
		common.SetContextKey(c, constant.ContextKeyIsPlayground, true)
		begin := time.Now()
		Relay(c, types.RelayFormatOpenAI)
		common.CleanupBodyStorage(c)
		if out.Code != 200 || out.first.IsZero() {
			b.Fatalf("unexpected result %d %s", out.Code, out.Body.String())
		}
		start = append(start, (<-seen).Sub(begin))
		first = append(first, out.first.Sub(begin))
	}
	b.StopTimer()
	b.ReportMetric(float64(queries.count.Load())/float64(b.N), "SQL/op")
	slices.Sort(start)
	slices.Sort(first)
	p := (b.N*95 - 1) / 100
	b.ReportMetric(float64(start[p].Microseconds()), "prepare-p95-us")
	b.ReportMetric(float64(first[p].Microseconds()), "first-byte-p95-us")
	var pending int64
	require.NoError(b, db.Model(&model.Log{}).Where("type = ?", model.LogTypePending).Count(&pending).Error)
	require.Zero(b, pending)
}
