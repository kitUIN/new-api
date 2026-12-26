package service

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestTextSettlementFailureDoesNotPublishUsage(t *testing.T) {
	truncate(t)
	seedUser(t, 1, 1000000000)
	seedToken(t, 1, 1, "receipt", 1000000000)
	seedChannel(t, 1)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	ctx.Set("username", "test_user")
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 1},
		UserId:      1, TokenId: 1, ForcePreConsume: true,
		OriginModelName: "example", UsingGroup: "default", StartTime: time.Now(),
		RelayFormat: types.RelayFormatOpenAI, UserSetting: dto.UserSetting{BillingPreference: "wallet_only"},
		PriceData: types.PriceData{TokenPrices: &types.TokenPrices{Input: 2, Output: 4}, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
	}
	session, apiErr := NewBillingSession(ctx, info, 1000000)
	require.Nil(t, apiErr)
	info.Billing = session
	count := func() int64 {
		var n int64
		require.NoError(t, model.DB.Model(&model.UsageJournal{}).Count(&n).Error)
		return n
	}
	baseline := count()
	require.NoError(t, model.DB.Exec("CREATE TRIGGER reject_counter BEFORE UPDATE ON tokens BEGIN SELECT RAISE(ABORT, 'test settlement error'); END").Error)
	t.Cleanup(func() { model.DB.Exec("DROP TRIGGER IF EXISTS reject_counter") })
	usage := &dto.Usage{PromptTokens: 1000, TotalTokens: 1000}
	PostTextConsumeQuota(ctx, info, usage, nil)
	require.False(t, session.settled)
	require.Equal(t, 999000000, getUserQuota(t, 1))
	require.Equal(t, baseline, count())
	var n int64
	require.NoError(t, model.DB.Model(&model.Log{}).Where("type = ?", model.LogTypeConsume).Count(&n).Error)
	require.Zero(t, n)
	require.NoError(t, model.DB.Exec("DROP TRIGGER reject_counter").Error)
	previous := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() { common.LogConsumeEnabled = previous })
	for range 2 {
		PostTextConsumeQuota(ctx, info, usage, nil)
	}
	require.True(t, session.settled)
	require.Equal(t, 998000000, getUserQuota(t, 1))
	require.Equal(t, baseline+1, count())
	var u model.User
	require.NoError(t, model.DB.First(&u, 1).Error)
	require.Equal(t, 1, u.RequestCount)
}
