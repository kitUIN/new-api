package service

import (
	"net/http/httptest"
	"testing"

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
		"negative_balance_limit": 5,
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

func TestDividendWalletSettleAndRefund(t *testing.T) {
	truncate(t)
	seedUser(t, 1, 10)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 1).Update("dividend_quota", 8).Error)
	balance, allowed, err := model.CheckWalletQuota(1, 18)
	require.NoError(t, err)
	require.True(t, allowed)
	require.Equal(t, 18, balance)
	wallet := &WalletFunding{userId: 1}
	check := func(ordinary, dividend int) {
		var u model.User
		require.NoError(t, model.DB.First(&u, 1).Error)
		require.Equal(t, ordinary, u.Quota)
		require.Equal(t, dividend, u.DividendQuota)
	}
	require.NoError(t, wallet.PreConsume(12))
	check(6, 0)
	require.NoError(t, wallet.Settle(-6))
	check(10, 2)
	require.NoError(t, wallet.Settle(5))
	check(7, 0)
	require.NoError(t, wallet.Refund())
	require.NoError(t, wallet.Refund())
	check(10, 8)
	// A delayed task refund uses its persisted split, even after an unrelated top-up.
	task := makeTask(1, 0, 0, 0, BillingSourceWallet, 0)
	require.NoError(t, taskAdjustFunding(task, 11))
	task.Quota = 11
	require.Equal(t, 8, task.PrivateData.DividendCharged)
	require.NoError(t, model.IncreaseUserQuota(1, 3, true))
	RefundTaskQuota(t.Context(), task, "failed")
	check(13, 8)
}
