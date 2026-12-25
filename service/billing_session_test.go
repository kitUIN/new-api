package service

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestWalletSettlesActualUsageBeforeCheckingNextRequest(t *testing.T) {
	truncate(t)
	seedUser(t, 1, 10)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{
		UserId: 1, IsPlayground: true, ForcePreConsume: true,
		UserSetting: dto.UserSetting{BillingPreference: "wallet_only"},
	}
	session, apiErr := NewBillingSession(ctx, info, 10)
	require.Nil(t, apiErr)
	require.Zero(t, getUserQuota(t, 1))
	require.NoError(t, session.Settle(15))
	require.Equal(t, -5, getUserQuota(t, 1))

	_, apiErr = NewBillingSession(ctx, info, 1)
	require.NotNil(t, apiErr)
	require.Equal(t, types.ErrorCodeInsufficientUserQuota, apiErr.GetErrorCode())

	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 1).Update("allow_negative_balance", true).Error)
	session, apiErr = NewBillingSession(ctx, info, 5)
	require.Nil(t, apiErr)
	require.Equal(t, -10, getUserQuota(t, 1))
	require.NoError(t, session.Settle(2))
	require.Equal(t, -7, getUserQuota(t, 1))
}

func TestWalletNegativeBalanceLimitUsesActualSettlement(t *testing.T) {
	truncate(t)
	seedUser(t, 1, 5)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 1).Updates(map[string]any{
		"allow_negative_balance": true,
		"negative_balance_limit": money.USD(5),
	}).Error)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{
		UserId: 1, IsPlayground: true, ForcePreConsume: true,
		UserSetting: dto.UserSetting{BillingPreference: "wallet_only"},
	}
	session, apiErr := NewBillingSession(ctx, info, 5)
	require.Nil(t, apiErr)
	require.NoError(t, session.Settle(10))
	require.Equal(t, -5, getUserQuota(t, 1))

	_, apiErr = NewBillingSession(ctx, info, 1)
	require.NotNil(t, apiErr)
	require.Equal(t, types.ErrorCodeInsufficientUserQuota, apiErr.GetErrorCode())
}

func TestWalletPrechargeRespectsNegativeLimit(t *testing.T) {
	truncate(t)
	seedUser(t, 1, -4)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 1).Updates(map[string]any{
		"allow_negative_balance": true, "negative_balance_limit": money.USD(5),
	}).Error)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{
		UserId: 1, IsPlayground: true, ForcePreConsume: true,
		UserSetting: dto.UserSetting{BillingPreference: "wallet_only"},
	}
	_, apiErr := NewBillingSession(ctx, info, 100)
	require.NotNil(t, apiErr)
	require.Equal(t, types.ErrorCodeInsufficientUserQuota, apiErr.GetErrorCode())
	require.Equal(t, -4, getUserQuota(t, 1))

	session, apiErr := NewBillingSession(ctx, info, 1)
	require.Nil(t, apiErr)
	require.Equal(t, -5, getUserQuota(t, 1))
	require.NoError(t, session.Settle(3))
	require.Equal(t, -7, getUserQuota(t, 1))
}

func TestWalletPrechargeRechecksBalanceAndRollsBackToken(t *testing.T) {
	truncate(t)
	seedUser(t, 1, 2)
	seedToken(t, 1, 1, "precharge", 50)
	lots := types.TemporaryLots{{Quota: 3, ExpiresAt: time.Now().Unix() + 3600, Description: "grant"}}
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 1).Updates(map[string]any{
		"allow_negative_balance": true, "negative_balance_limit": money.USD(5),
		"dividend_quota": money.USD(3), "temporary_lots": lots, "next_quota_expiry": lots[0].ExpiresAt,
	}).Error)
	// Both requests can pass preflight before the first takes the last credit.
	for range 2 {
		_, allowed, err := model.CheckWalletQuota(1, 10)
		require.NoError(t, err)
		require.True(t, allowed)
	}
	first := &model.RelayCharge{UserID: 1}
	require.ErrorIs(t, first.Apply(11, true, false), model.ErrInsufficientWalletQuota)
	require.NoError(t, first.Apply(10, true, false))
	require.Equal(t, lots, first.Lots)
	require.Equal(t, -5, getUserQuota(t, 1))

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	second := &BillingSession{
		relayInfo: &relaycommon.RelayInfo{UserId: 1, TokenId: 1, TokenKey: "precharge", ForcePreConsume: true},
		funding:   &WalletFunding{},
	}
	apiErr := second.preConsume(ctx, 10)
	require.NotNil(t, apiErr)
	require.Equal(t, types.ErrorCodeInsufficientUserQuota, apiErr.GetErrorCode())
	require.Equal(t, 50, getTokenRemainQuota(t, 1))
	require.Zero(t, getTokenUsedQuota(t, 1))
	require.Equal(t, -5, getUserQuota(t, 1))
	require.NoError(t, first.Apply(-first.Charged, false, true))
	var restored model.User
	require.NoError(t, model.DB.First(&restored, 1).Error)
	require.EqualValues(t, 2, restored.Quota)
	require.EqualValues(t, 3, restored.DividendQuota)
	require.Equal(t, lots, restored.TemporaryLots)
}

func TestDividendWalletSettleAndRefund(t *testing.T) {
	truncate(t)
	seedUser(t, 1, 10)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 1).Update("dividend_quota", money.USD(8)).Error)
	balance, allowed, err := model.CheckWalletQuota(1, 18)
	require.NoError(t, err)
	require.True(t, allowed)
	require.Equal(t, money.USD(18), balance)
	wallet := &model.RelayCharge{UserID: 1}
	check := func(ordinary, dividend int) {
		var u model.User
		require.NoError(t, model.DB.First(&u, 1).Error)
		require.EqualValues(t, ordinary, u.Quota)
		require.EqualValues(t, dividend, u.DividendQuota)
	}
	require.NoError(t, wallet.Apply(12, true, false))
	check(6, 0)
	require.NoError(t, wallet.Apply(-6, false, false))
	check(10, 2)
	require.NoError(t, wallet.Apply(5, false, false))
	check(7, 0)
	require.NoError(t, wallet.Apply(-wallet.Charged, false, true))
	require.NoError(t, wallet.Apply(-wallet.Charged, false, true))
	check(10, 8)
	// A delayed task refund uses its persisted split, even after an unrelated top-up.
	task := makeTask(1, 0, 0, 0, BillingSourceWallet, 0)
	change, err := model.AdjustWalletCharge(task.UserId, 11, 0, 0, &task.PrivateData.TemporaryDebits)
	require.NoError(t, err)
	task.PrivateData.DividendCharged = change
	task.Quota = 11
	require.Equal(t, money.USD(8), task.PrivateData.DividendCharged)
	require.NoError(t, model.IncreaseUserQuota(1, 3, true))
	refundTestTask(t, t.Context(), task, "failed")
	check(13, 8)
}

func TestAtomicSessionTokenFailure(t *testing.T) {
	truncate(t)
	seedUser(t, 1, 100)
	seedToken(t, 1, 1, "atomic", 100)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{UserId: 1, TokenId: 1, TokenKey: "atomic", ForcePreConsume: true, UserSetting: dto.UserSetting{BillingPreference: "wallet_only"}}
	s, apiErr := NewBillingSession(c, info, 10)
	require.Nil(t, apiErr)
	require.NoError(t, model.DB.Exec("CREATE TRIGGER fail_session_token BEFORE UPDATE ON tokens BEGIN SELECT RAISE(ABORT,'token'); END").Error)
	t.Cleanup(func() { model.DB.Exec("DROP TRIGGER IF EXISTS fail_session_token") })
	require.Error(t, s.Settle(15))
	require.Equal(t, 90, getUserQuota(t, 1))
	require.Equal(t, 90, getTokenRemainQuota(t, 1))
	require.NoError(t, model.DB.Exec("DROP TRIGGER fail_session_token").Error)
	for range 2 {
		require.NoError(t, s.Settle(15))
		s.Refund(c)
	}
	require.Equal(t, 85, getUserQuota(t, 1))
	require.Equal(t, 85, getTokenRemainQuota(t, 1))
}
