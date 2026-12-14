package service

import (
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
		quota int
	}{
		{0, 0, 0},
		{15 * mib, 0, 0},
		{15*mib + mib/200, 0, 0},
		{15*mib + mib/200 + 1, 0.01, 5},
		{15*mib + mib/8 - 1, 0.12, 60},
		{15*mib + mib/8, 0.13, 65}, // Exactly 0.125 MiB rounds up before pricing.
		{15*mib + mib/2, 0.50, 250},
		{16 * mib, 1, 500},
		{20*mib + mib/2, 5.50, 2750},
	} {
		fee := calculateTrafficFee(tc.size, 15, 0.001, 500000)
		if tc.units == 0 {
			require.Nil(t, fee, "size=%d", tc.size)
			continue
		}
		require.NotNil(t, fee, "size=%d", tc.size)
		require.Equal(t, tc.units, fee.BillableMiB, "size=%d", tc.size)
		require.Equal(t, tc.quota, fee.Quota, "size=%d", tc.size)
	}
	require.Equal(t, 2, calculateTrafficFee(3*mib, 0, 0.000001, 500000).Quota, "round total quota once")
	for _, price := range []float64{0, -1, math.Inf(1), math.NaN()} {
		require.Nil(t, calculateTrafficFee(30*mib, 15, price, 500000))
	}
}

func setupTrafficFee(t *testing.T) (*gin.Context, *relaycommon.RelayInfo) {
	t.Helper()
	truncate(t)
	cfg := operation_setting.GetQuotaSetting()
	old, unit, logEnabled := *cfg, common.QuotaPerUnit, common.LogConsumeEnabled
	t.Cleanup(func() { *cfg = old; common.QuotaPerUnit = unit; common.LogConsumeEnabled = logEnabled })
	cfg.TrafficFreeMiB, cfg.TrafficUSDPerMiB = 15, 0.001
	common.QuotaPerUnit = 500000
	seedUser(t, 1, 1000000)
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
			require.Equal(t, 2500, info.FinalPreConsumedQuota)
			operation_setting.GetQuotaSetting().TrafficUSDPerMiB = 1 // must not reprice an in-flight request
			usage := &dto.Usage{PromptTokens: 10, TotalTokens: 10}
			want := 12500
			if mode == "free" {
				want = 2500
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
			require.Equal(t, 1000000-want, getUserQuota(t, 1))
			if mode == "no-log" {
				require.Zero(t, countLogs(t))
				return
			}
			log := getLastLog(t)
			require.NotNil(t, log)
			require.Equal(t, want, log.Quota)
			fee := gjson.Get(log.Other, "traffic_fee")
			if mode == "empty" {
				require.False(t, fee.Exists())
				return
			}
			require.EqualValues(t, 2500, fee.Get("quota").Int())
			require.EqualValues(t, 15, fee.Get("free_mib").Int())
			require.EqualValues(t, 5, fee.Get("billable_mib").Int())
			require.Equal(t, 0.001, fee.Get("usd_per_mib").Float())
		})
	}
}

func TestTrafficFeePreflightAndRefund(t *testing.T) {
	c, info := setupTrafficFee(t)
	info.IsCountTokens = true
	require.Nil(t, RequestTrafficFee(c, info))
	info.IsCountTokens = false
	info.ResponsesWebSocketWarmup = true
	require.Nil(t, RequestTrafficFee(c, info))
	info.ResponsesWebSocketWarmup = false
	require.NotNil(t, PreConsumeBilling(c, 999000, info))
	require.Equal(t, 1000000, getUserQuota(t, 1))
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 1).Update("dividend_quota", 1500).Error)
	require.Nil(t, PreConsumeBilling(c, 100, info))
	require.Equal(t, 2600, info.FinalPreConsumedQuota)
	require.Equal(t, 1500, info.DividendCharged)
	require.Equal(t, 998900, getUserQuota(t, 1))
	require.NoError(t, SettleBilling(c, info, 0))
	require.Equal(t, 1000000, getUserQuota(t, 1))
	var user model.User
	require.NoError(t, model.DB.First(&user, 1).Error)
	require.Equal(t, 1500, user.DividendQuota)
}

func TestTrafficFeeTaskRepriceAndRefund(t *testing.T) {
	c, info := setupTrafficFee(t)
	require.Nil(t, PreConsumeBilling(c, 1000, info))
	task := makeTask(1, 1, 3500, 0, BillingSourceWallet, 0)
	task.PrivateData.BillingContext.TrafficFeeQuota = info.TrafficFeeQuota()
	require.NoError(t, SettleBilling(c, info, task.Quota))
	RecalculateTaskQuota(t.Context(), task, 700, "adjusted")
	require.Equal(t, 3200, task.Quota)
	require.Equal(t, 996800, getUserQuota(t, 1))
	RefundTaskQuota(t.Context(), task, "failed")
	require.Equal(t, 1000000, getUserQuota(t, 1))
}
