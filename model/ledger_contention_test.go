package model

import (
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/stretchr/testify/require"
)

// Release both callers together. Join them even if an assertion later fails,
// since the parent restores the global test database after the subtest.
func contend(fn func(int) error) [2]error {
	var ready, workers sync.WaitGroup
	var result [2]error
	ready.Add(len(result))
	for i := range result {
		workers.Go(func() {
			ready.Done()
			ready.Wait()
			result[i] = fn(i)
		})
	}
	workers.Wait()
	return result
}

func singleWinner(t *testing.T, result [2]error, expected error) int {
	t.Helper()
	winner := 0
	if result[0] != nil {
		winner = 1
	}
	require.NoError(t, result[winner])
	require.ErrorIs(t, result[1-winner], expected)
	return winner
}

func contentionUser(t *testing.T) User {
	t.Helper()
	id := GenerateTaskID()
	u := User{Username: id[5:20], AffCode: id[5:21], Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(&u).Error)
	return u
}

func testConcurrentFunding(t *testing.T) {
	const limit, charge = 5 * money.Dollar, 3 * money.Dollar
	u := contentionUser(t)
	require.NoError(t, DB.Model(&u).Update("quota", limit).Error)
	token := Token{UserId: u.Id, Name: "concurrent", Key: GenerateTaskID(), RemainQuota: 2 * limit}
	require.NoError(t, DB.Create(&token).Error)
	singleWinner(t, contend(func(_ int) error {
		c := RelayCharge{UserID: u.Id, TokenID: token.Id}
		return c.Apply(charge, true, false)
	}), ErrInsufficientWalletQuota)
	require.NoError(t, DB.First(&u, u.Id).Error)
	require.Equal(t, limit-charge, u.Quota)
	require.NoError(t, DB.First(&token, token.Id).Error)
	require.Equal(t, 2*limit-charge, token.RemainQuota)

	plan := SubscriptionPlan{Title: "limited"}
	require.NoError(t, DB.Create(&plan).Error)
	sub := UserSubscription{UserId: u.Id, PlanId: plan.Id, AmountTotal: limit, EndTime: time.Now().Unix() + 3600, Status: "active"}
	require.NoError(t, DB.Create(&sub).Error)
	singleWinner(t, contend(func(_ int) error {
		c := RelayCharge{UserID: u.Id, TokenID: token.Id, RequestID: GenerateTaskID()}
		_, err := c.ReserveSubscription(charge)
		return err
	}), ErrSubscriptionQuota)
	require.NoError(t, DB.First(&sub, sub.Id).Error)
	require.Equal(t, charge, sub.AmountUsed)
	require.NoError(t, DB.First(&token, token.Id).Error)
	require.Equal(t, 2*(limit-charge), token.RemainQuota)
	require.Equal(t, 2*charge, token.UsedQuota)
	var count int64
	require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("user_id = ?", u.Id).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func testConcurrentPayment(t *testing.T) {
	schema := DB
	if common.UsingMySQL {
		// The stock MySQL 5.7 container defaults to latin1. Payment logs contain Chinese.
		schema = schema.Set("gorm:table_options", "CHARACTER SET utf8mb4")
	}
	require.NoError(t, schema.AutoMigrate(&TopUp{}, &PaymentEvent{}, &WalletRefundApplication{}, &WalletRefund{}, &Log{}))
	u := contentionUser(t)
	order := TopUp{UserId: u.Id, Amount: 5 * money.Dollar, Money: 5, TradeNo: GenerateTaskID(), PaymentMethod: PaymentMethodXznPay, Status: common.TopUpStatusPending}
	require.NoError(t, DB.Create(&order).Error)
	event := XznPayEventInput{EventKey: GenerateTaskID(), TradeNo: order.TradeNo, ProviderStatus: "TRADE_SUCCESS"}
	var replies [2]*XznPayEventResult
	errs := contend(func(i int) error {
		reply, err := ApplyXznPayEvent(event, "127.0.0.1")
		replies[i] = reply
		return err
	})
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	require.NotEqual(t, replies[0].Duplicate, replies[1].Duplicate)
	require.NoError(t, DB.First(&u, u.Id).Error)
	require.Equal(t, order.Amount, u.Quota)
	var count int64
	require.NoError(t, DB.Model(&PaymentEvent{}).Where("trade_no = ?", order.TradeNo).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, LOG_DB.Model(&Log{}).Where("user_id = ? AND type = ?", u.Id, LogTypeTopup).Count(&count).Error)
	require.EqualValues(t, 1, count)

	errs = contend(func(_ int) error {
		_, err := CreateWalletRefund(u.Id, 300, GenerateTaskID())
		return err
	})
	require.NotEqual(t, errs[0] == nil, errs[1] == nil, "%v", errs)
	for _, err := range errs {
		if err != nil {
			require.ErrorContains(t, err, "可退款余额不足")
		}
	}
	require.NoError(t, DB.First(&u, u.Id).Error)
	require.Equal(t, 2*money.Dollar, u.Quota)
	require.NoError(t, DB.Model(&WalletRefund{}).Where("user_id = ? AND status = ?", u.Id, RefundPending).Count(&count).Error)
	require.EqualValues(t, 1, count)
}
