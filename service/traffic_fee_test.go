package service

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"math"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestTrafficFeeRoundsOnlyExcess(t *testing.T) {
	const mib = 1 << 20
	for _, tc := range []struct {
		size  int64
		units float64
		quota float64
	}{
		{0, 0, 0},
		{15 * mib, 0, 0},
		{15*mib + mib/200, 0, 0},
		{15*mib + mib/200 + 1, 0.01, 1e-05},
		{15*mib + mib/8 - 1, 0.12, 0.00012},
		{15*mib + mib/8, 0.13, 0.00013}, // Exactly 0.125 MiB rounds up before pricing.
		{15*mib + mib/2, 0.50, 0.0005},
		{16 * mib, 1, 0.001},
		{20*mib + mib/2, 5.50, 0.0055},
	} {
		fee := calculateTrafficFee(tc.size, 15, 0.001)
		if tc.units == 0 {
			require.Nil(t, fee, "size=%d", tc.size)
			continue
		}
		require.NotNil(t, fee, "size=%d", tc.size)
		require.Equal(t, tc.units, fee.BillableMiB, "size=%d", tc.size)
		require.EqualValues(t, tc.quota, fee.Quota.Float64(), "size=%d", tc.size)
	}
	require.Equal(t, 0.000003, calculateTrafficFee(3*mib, 0, 0.000001).Quota.Float64(), "round total quota once")
	for _, price := range []float64{0, -1, math.Inf(1), math.NaN()} {
		require.Nil(t, calculateTrafficFee(30*mib, 15, price))
	}
}

func setupTrafficFee(t *testing.T) (*gin.Context, *relaycommon.RelayInfo) {
	t.Helper()
	truncate(t)
	cfg := operation_setting.GetQuotaSetting()
	old, logEnabled := *cfg, common.LogConsumeEnabled
	t.Cleanup(func() { *cfg = old; common.LogConsumeEnabled = logEnabled })
	cfg.TrafficFreeMiB, cfg.TrafficUSDPerMiB = 15, 0.001
	seedUser(t, 1, int(money.Dollar))
	seedChannel(t, 1)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	common.SetContextKey(c, constant.ContextKeyClientRequestBodyInfo, common.RequestBodyInfo{
		Size: common.GetPointer(int64(11 << 20)), RawSize: common.GetPointer(int64(20 << 20)), Encoding: "zstd",
	})
	info := &relaycommon.RelayInfo{UserId: 1, IsPlayground: true, ForcePreConsume: true,
		UserSetting: dto.UserSetting{BillingPreference: "wallet_only"}, StartTime: time.Now(), OriginModelName: "test-model",
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 1},
		PriceData:   types.PriceData{UsePrice: true, ModelPrice: 0.01, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 2}},
	}
	return c, info
}

func TestTrafficFeeSettlementSnapshot(t *testing.T) {
	for _, mode := range []string{"text", "audio", "free", "empty", "no-log"} {
		t.Run(mode, func(t *testing.T) {
			c, info := setupTrafficFee(t)
			if mode == "no-log" {
				common.LogConsumeEnabled = false
			}
			if mode == "free" {
				info.PriceData.FreeModel = true
				info.PriceData.ModelPrice = 0
			}
			require.Nil(t, PreConsumeBilling(c, 0, info))
			require.EqualValues(t, 0.005, info.FinalPreConsumedQuota.Float64())
			operation_setting.GetQuotaSetting().TrafficUSDPerMiB = 1 // must not reprice an in-flight request
			usage := &dto.Usage{PromptTokens: 10, TotalTokens: 10}
			want := money.Dollar / 40
			if mode == "free" {
				want = money.Dollar / 200
			}
			if mode == "empty" {
				usage = &dto.Usage{}
				want = 0
			}
			if mode == "audio" {
				PostAudioConsumeQuota(c, info, usage, "")
			} else {
				PostTextConsumeQuota(c, info, usage, nil)
			}
			require.Equal(t, int(money.Dollar-want), getUserQuota(t, 1))
			if mode == "no-log" {
				require.Zero(t, countLogs(t))
				return
			}
			log := getLastLog(t)
			require.NotNil(t, log)
			require.EqualValues(t, want, log.Quota)
			fee := gjson.Get(log.Other, "traffic_fee")
			if mode == "empty" {
				require.False(t, fee.Exists())
				return
			}
			require.EqualValues(t, 0.005, fee.Get("quota").Float())
			require.EqualValues(t, 15, fee.Get("free_mib").Int())
			require.EqualValues(t, 5, fee.Get("billable_mib").Int())
			require.Equal(t, 0.001, fee.Get("usd_per_mib").Float())
		})
	}
}

func TestOpenAIUsageExcludesGroupRatioAndTrafficFee(t *testing.T) {
	c, info := setupTrafficFee(t)
	info.OpenAIAccountID = 7
	info.SetUpstreamWindows(relaycommon.UpstreamWindows{AccountID: 7, FiveHour: "short", SevenDay: "week"})
	require.Nil(t, PreConsumeBilling(c, 0, info))
	PostTextConsumeQuota(c, info, &dto.Usage{PromptTokens: 10, TotalTokens: 10}, nil)

	// $0.01 at 2x plus the $0.005 request-body fee.
	log := getLastLog(t)
	require.Equal(t, money.Dollar/40, log.Quota)
	require.Equal(t, int(money.Dollar-log.Quota), getUserQuota(t, 1))
	require.NotNil(t, log.UpstreamWindow)
	require.NotNil(t, log.UpstreamWindow.StandardCost)
	require.Equal(t, money.Dollar/100, *log.UpstreamWindow.StandardCost)
}

func TestTrafficFeePreflightAndRefund(t *testing.T) {
	c, info := setupTrafficFee(t)
	info.IsCountTokens = true
	require.Nil(t, RequestTrafficFee(c, info))
	info.IsCountTokens = false
	info.ResponsesWebSocketWarmup = true
	require.Nil(t, RequestTrafficFee(c, info))
	info.ResponsesWebSocketWarmup = false
	require.NotNil(t, PreConsumeBilling(c, money.Dollar-1, info))
	require.Equal(t, int(money.Dollar), getUserQuota(t, 1))
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 1).Update("dividend_quota", money.Dollar*3/1000).Error)
	require.Nil(t, PreConsumeBilling(c, money.Dollar/5000, info))
	require.EqualValues(t, 0.0052, info.FinalPreConsumedQuota.Float64())
	require.EqualValues(t, 0.003, info.DividendCharged.Float64())
	require.Equal(t, int(money.Dollar*9978/10000), getUserQuota(t, 1))
	require.NoError(t, SettleBilling(c, info, 0))
	require.Equal(t, int(money.Dollar), getUserQuota(t, 1))
	var user model.User
	require.NoError(t, model.DB.First(&user, 1).Error)
	require.EqualValues(t, 0.003, user.DividendQuota.Float64())
}

func TestTrafficFeeTaskRepriceAndRefund(t *testing.T) {
	c, info := setupTrafficFee(t)
	require.Nil(t, PreConsumeBilling(c, money.Dollar/500, info))
	task := makeTask(1, 1, int(money.Dollar*7/1000), 0, BillingSourceWallet, 0)
	task.PrivateData.BillingContext.TrafficFeeQuota = info.TrafficFeeQuota()
	require.NoError(t, SettleBilling(c, info, task.Quota))
	repriceTestTask(t, t.Context(), task, money.Dollar*14/10000, "adjusted")
	require.EqualValues(t, 0.0064, task.Quota.Float64())
	require.Equal(t, int(money.Dollar*9936/10000), getUserQuota(t, 1))
	refundTestTask(t, t.Context(), task, "failed")
	require.Equal(t, int(money.Dollar), getUserQuota(t, 1))
}
