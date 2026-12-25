package relay

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/money"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestSoraSubmissionRecovery(t *testing.T) {
	redis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = redis })
	original, oldSQLite, book := model.DB, common.UsingSQLite, ratio_setting.CurrentPrices()
	t.Cleanup(func() { model.DB = original; common.UsingSQLite = oldSQLite; ratio_setting.PublishPrices(book) })
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	model.DB = db
	common.UsingSQLite = true
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()
	require.NoError(t, db.AutoMigrate(&model.TaskSubmission{}, &model.Task{}, &model.User{}, &model.Token{}, &model.TaskSettlement{}))
	ratio_setting.PublishPrices(ratio_setting.PriceBook{Fixed: map[string]float64{"sora-test": 1}})
	service.InitHttpClient()
	const usd money.USD = 1000000000
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "test", Quota: 10 * usd}).Error)
	require.NoError(t, db.Create(&model.Token{Id: 1, UserId: 1, RemainQuota: 10 * usd, Key: "key"}).Error)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"id":"private","status":"queued"}`))
	}))
	defer server.Close()
	submit := func(wantErr bool) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/v1/videos", strings.NewReader(`{"prompt":"test","model":"sora-test","seconds":"1"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("platform", strconv.Itoa(constant.ChannelTypeSora))
		common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeSora)
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
		common.SetContextKey(c, constant.ContextKeyChannelId, 1)
		info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{}, UserId: 1, TokenId: 1, TokenKey: "key", OriginModelName: "sora-test", UsingGroup: "default"}
		info.UserSetting.BillingPreference = "wallet_only"
		defer service.CancelUnsentTask(info)
		res, failure := RelayTaskSubmit(c, info)
		require.False(t, c.Writer.Written())
		if wantErr {
			require.NotNil(t, failure)
			require.True(t, failure.LocalError)
			require.Nil(t, res)
		} else {
			require.Nil(t, failure)
			_, exists, err := model.GetByOnlyTaskId(info.PublicTaskID)
			require.NoError(t, err)
			require.True(t, exists)
			require.Contains(t, res.Ratios, "seconds")
		}
		return info.PublicTaskID
	}
	balance := func(n money.USD) {
		var user model.User
		var token model.Token
		require.NoError(t, db.First(&user, 1).Error)
		require.NoError(t, db.First(&token, 1).Error)
		require.Equal(t, n*usd, user.Quota)
		require.Equal(t, user.Quota, token.RemainQuota)
	}
	block := func(table string) {
		require.NoError(t, db.Exec("CREATE TRIGGER stop_insert BEFORE INSERT ON "+table+" BEGIN SELECT RAISE(ABORT, 'injected'); END").Error)
	}
	unblock := func() { require.NoError(t, db.Exec("DROP TRIGGER stop_insert").Error) }
	block("task_submissions")
	submit(true)
	balance(10)
	require.Zero(t, calls.Load())
	unblock()
	block("tasks")
	id := submit(true)
	balance(9)
	require.EqualValues(t, 1, calls.Load())
	_, exists, err := model.GetByOnlyTaskId(id)
	require.NoError(t, err)
	require.False(t, exists)
	unblock()
	for range 2 {
		require.NoError(t, model.RecoverSubmissions(t.Context(), time.Now().Unix()))
	}
	task, exists, err := model.GetByOnlyTaskId(id)
	require.NoError(t, err)
	require.True(t, exists)
	require.Equal(t, "private", task.GetUpstreamTaskID())
	balance(9)
	require.EqualValues(t, 1, calls.Load())
	old := task.Status
	task.Status = model.TaskStatusFailure
	won, err := model.QueueTaskSettlement(t.Context(), task, old, 0, "failed")
	require.NoError(t, err)
	require.True(t, won)
	won, err = model.QueueTaskSettlement(t.Context(), task, old, 0, "duplicate")
	require.NoError(t, err)
	require.False(t, won)
	require.NoError(t, db.Exec("CREATE TRIGGER fail_token BEFORE UPDATE ON tokens BEGIN SELECT RAISE(ABORT, 'injected'); END").Error)
	_, _, err = model.ApplyTaskSettlement(t.Context(), task.ID)
	require.Error(t, err)
	balance(9)
	require.NoError(t, db.Exec("DROP TRIGGER fail_token").Error)
	for range 2 {
		_, _, err = model.ApplyTaskSettlement(t.Context(), task.ID)
		require.NoError(t, err)
	}
	balance(10)
	submit(false)
	balance(9)
}
