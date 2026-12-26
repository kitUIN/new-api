package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRelayTaskCommitBeforeSuccess(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()
	require.NoError(t, db.AutoMigrate(&model.Task{}, &model.TaskSubmission{}, &model.User{}, &model.Token{}, &model.Channel{}, &model.Log{}, &model.UsageJournal{}))
	oldDB, logs, redis, book, enabled := model.DB, model.LOG_DB, common.RedisEnabled, ratio_setting.CurrentPrices(), common.LogConsumeEnabled
	defer func() {
		model.DB, model.LOG_DB, common.RedisEnabled, common.LogConsumeEnabled = oldDB, logs, redis, enabled
		ratio_setting.PublishPrices(book)
	}()
	model.DB, model.LOG_DB, common.RedisEnabled, common.LogConsumeEnabled = db, db, false, true
	ratio_setting.PublishPrices(ratio_setting.PriceBook{Fixed: map[string]float64{"video-test": 1}})
	require.NoError(t, db.Create(&model.User{Id: 11, Username: "test", Quota: 10 * money.Dollar}).Error)
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"id":"upstream-id","status":"queued"}`))
	}))
	defer server.Close()
	submit := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/v1/videos", strings.NewReader(`{"prompt":"test","model":"video-test","seconds":"1"}`))
		defer common.CleanupBodyStorage(c)
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set(common.RequestIdKey, model.GenerateTaskID())
		c.Set("id", 11)
		c.Set("platform", strconv.Itoa(constant.ChannelTypeSora))
		common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeSora)
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
		common.SetContextKey(c, constant.ContextKeyChannelId, 1)
		common.SetContextKey(c, constant.ContextKeyOriginalModel, "video-test")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		common.SetContextKey(c, constant.ContextKeyIsPlayground, true)
		common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
		RelayTask(c)
		return w
	}
	require.NoError(t, db.Exec("CREATE TRIGGER reject_task BEFORE INSERT ON tasks BEGIN SELECT RAISE(ABORT,'injected'); END").Error)
	w := submit()
	require.Equal(t, http.StatusBadGateway, w.Code, w.Body.String())
	require.Empty(t, w.Header().Get("X-New-Api-Other-Ratios"))
	require.NotContains(t, w.Body.String(), "upstream-id")
	require.EqualValues(t, 1, calls.Load())
	var count int64
	require.NoError(t, db.Model(&model.Task{}).Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, db.Exec("DROP TRIGGER reject_task").Error)
	w = submit()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.JSONEq(t, `{"seconds":1,"size":1}`, w.Header().Get("X-New-Api-Other-Ratios"))
	require.NotContains(t, w.Body.String(), "upstream-id")
	var task model.Task
	require.NoError(t, db.First(&task).Error)
	require.Contains(t, w.Body.String(), task.TaskID)
	require.Equal(t, "upstream-id", task.GetUpstreamTaskID())
	require.NoError(t, db.Model(&model.Log{}).Where("type = ?", model.LogTypeConsume).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestLocalDrawingWorkerEndToEnd(t *testing.T) {
	db := setupDrawingModelsTest(t)
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.Task{}, &model.DrawingMessage{}, &model.DrawingDispatch{}, &model.User{}, &model.Channel{}, &model.Log{}, &model.BillingOperation{}, &model.UsageJournal{}, &model.UserSubscription{}))
	oldLogs, redis, cache, book, enabled := model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled, ratio_setting.CurrentPrices(), common.LogConsumeEnabled
	defer func() {
		model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled, common.LogConsumeEnabled = oldLogs, redis, cache, enabled
		ratio_setting.PublishPrices(book)
	}()
	model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled, common.LogConsumeEnabled = db, false, false, true
	ratio_setting.PublishPrices(ratio_setting.PriceBook{Fixed: map[string]float64{"local-image": 1}})
	require.NoError(t, db.Create(&model.User{Id: 11, Username: "drawing", Quota: 10 * money.Dollar, Group: "default"}).Error)
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"created":1,"data":[{"url":"/pg/drawing/files/local.png"}]}`))
	}))
	defer server.Close()
	ch := model.Channel{Id: 1, Name: "test", Key: "test", BaseURL: &server.URL, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Group: "default", Models: "local-image"}
	require.NoError(t, db.Create(&ch).Error)
	require.NoError(t, ch.AddAbilities(nil))
	id := model.GenerateTaskID()
	task := &model.Task{TaskID: id, UserId: 11, Group: "default", Platform: constant.TaskPlatformImage, Status: model.TaskStatusSubmitted, Action: "generate"}
	msg := &model.DrawingMessage{UserId: 11, TaskID: id, Status: "pending", Model: "local-image", Size: "1024x1024", Prompt: "test"}
	require.NoError(t, model.CreateDrawingTask(t.Context(), msg, task))
	scheduler := common.NewScheduler(t.Context())
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, scheduler.Stop(ctx))
	}()
	service.StartImageTaskWorker(scheduler, ProcessImageTask)
	var result model.DrawingMessage
	require.Eventually(t, func() bool {
		return db.First(&result, msg.ID).Error == nil && (result.Status == "success" || result.Status == "failure")
	}, 5*time.Second, 25*time.Millisecond)
	require.Equal(t, "success", result.Status, result.FailReason)
	require.Contains(t, string(result.ResultData), "local.png")
	require.EqualValues(t, 1, calls.Load())
	var user model.User
	require.NoError(t, db.First(&user, 11).Error)
	require.Equal(t, 9*money.Dollar, user.Quota)
}
