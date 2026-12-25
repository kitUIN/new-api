package model

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/require"
)

func setupWalletRefundTest(t *testing.T, quota int) {
	t.Helper()
	setupXznPayTopUpTest(t, 0)
	require.NoError(t, DB.AutoMigrate(&WalletRefund{}, &WalletRefundApplication{}))
	require.NoError(t, DB.Exec("DELETE FROM wallet_refunds").Error)
	require.NoError(t, DB.Exec("DELETE FROM wallet_refund_applications").Error)
	t.Cleanup(func() {
		DB.Exec("DELETE FROM wallet_refunds")
		DB.Exec("DELETE FROM wallet_refund_applications")
	})
	rate := operation_setting.USDExchangeRate
	// A configured USD rate must not convert the wallet's CNY balance.
	operation_setting.USDExchangeRate = 7.2
	t.Cleanup(func() { operation_setting.USDExchangeRate = rate })
	applyXznPayTestEvent(t, "paid", "TRADE_SUCCESS", 0)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", 901).Updates(map[string]any{"quota": money.USD(quota) * money.Dollar / 100, "dividend_quota": 8 * money.Dollar}).Error)
}

func TestWalletRefundAllOrdinaryBalanceOnly(t *testing.T) {
	for _, tc := range []struct {
		quota   int
		maximum int64
	}{{0, 0}, {1, 1}, {99, 99}, {100, 100}, {101, 101}, {150, 150}, {300, 300}, {1200, 1000}} {
		t.Run(common.GetRandomString(8), func(t *testing.T) {
			setupWalletRefundTest(t, tc.quota)
			quote, err := GetWalletRefundQuote(901)
			require.NoError(t, err)
			require.Zero(t, quote.ReservedQuota)
			require.Equal(t, tc.maximum, quote.MaxAmountCents)
			_, err = CreateWalletRefund(901, tc.maximum+1, "test-request-overspend")
			require.Error(t, err)
			if tc.maximum > 0 {
				parts, err := CreateWalletRefund(901, tc.maximum, "test-request-valid")
				require.NoError(t, err)
				require.Len(t, parts, 1)
				require.Equal(t, tc.quota-int(tc.maximum), getUserQuotaForPaymentGuardTest(t, 901))
			}
			var user User
			require.NoError(t, DB.First(&user, 901).Error)
			require.Equal(t, 8*money.Dollar, user.DividendQuota)
		})
	}
}

func TestWalletRefundRejectAndSubmissionIdempotency(t *testing.T) {
	setupWalletRefundTest(t, 500)
	parts, err := CreateWalletRefund(901, 150, "test-refund-idempotency")
	require.NoError(t, err)
	duplicate, err := CreateWalletRefund(901, 150, "test-refund-idempotency")
	require.NoError(t, err)
	require.Equal(t, parts[0].ID, duplicate[0].ID)
	require.Equal(t, 350, getUserQuotaForPaymentGuardTest(t, 901))
	_, err = CreateWalletRefund(901, 200, "test-refund-idempotency")
	require.Error(t, err)
	_, err = ReviewWalletRefund(parts[0].ID, 1, false, "拒绝退款")
	require.NoError(t, err)
	require.Equal(t, 500, getUserQuotaForPaymentGuardTest(t, 901))
	_, err = ReviewWalletRefund(parts[0].ID, 1, false, "重复驳回")
	require.Error(t, err)
	require.Equal(t, 500, getUserQuotaForPaymentGuardTest(t, 901))
}

func TestWalletRefundCallbackAndResponseOrdering(t *testing.T) {
	for _, callbackFirst := range []bool{false, true} {
		t.Run(map[bool]string{true: "callback-first", false: "response-first"}[callbackFirst], func(t *testing.T) {
			setupWalletRefundTest(t, 500)
			parts, err := CreateWalletRefund(901, 150, "test-refund-settlement")
			require.NoError(t, err)
			id := parts[0].ID
			_, err = ReviewWalletRefund(id, 1, true, "通过")
			require.NoError(t, err)
			_, err = ReviewWalletRefund(id, 1, true, "重复通过")
			require.Error(t, err)
			if callbackFirst {
				applyXznPayTestEvent(t, "refunded", "TRADE_REFUND", 150)
			}
			require.NoError(t, FinishWalletRefund(id, RefundSuccess, ""))
			applyXznPayTestEvent(t, "refunded", "TRADE_REFUND", 150)
			applyXznPayTestEvent(t, "refunded", "TRADE_REFUND", 150)
			require.Equal(t, 350, getUserQuotaForPaymentGuardTest(t, 901))
			var order TopUp
			require.NoError(t, DB.Where("trade_no = ?", "XZN-ORDER-1").First(&order).Error)
			require.EqualValues(t, 150, order.ProviderRefundedAmount)
			require.Zero(t, order.WalletRefundID)
			require.Zero(t, order.WalletRefundQuota)
		})
	}
}

func TestWalletRefundUnknownMustReconcile(t *testing.T) {
	setupWalletRefundTest(t, 500)
	parts, err := CreateWalletRefund(901, 150, "test-refund-timeout")
	require.NoError(t, err)
	id := parts[0].ID
	_, err = ReviewWalletRefund(id, 1, true, "通过")
	require.NoError(t, err)
	require.NoError(t, FinishWalletRefund(id, RefundUnknown, "timeout"))
	_, err = ReviewWalletRefund(id, 1, false, "驳回")
	require.Error(t, err)
	_, err = ReviewWalletRefund(id, 1, true, "重试")
	require.Error(t, err)
	require.Equal(t, 350, getUserQuotaForPaymentGuardTest(t, 901))
	require.NoError(t, ReconcileWalletRefund(id, 1, false, "已核对平台流水确认没有退款"))
	_, err = ReviewWalletRefund(id, 1, false, "驳回")
	require.NoError(t, err)
	require.Equal(t, 500, getUserQuotaForPaymentGuardTest(t, 901))
}

func TestWalletRefundProviderFreezeAndReject(t *testing.T) {
	setupWalletRefundTest(t, 1000)
	parts, err := CreateWalletRefund(901, 150, "test-refund-frozen")
	require.NoError(t, err)
	applyXznPayTestEvent(t, "freeze", "TRADE_FREEZE", 0)
	require.Equal(t, 0, getUserQuotaForPaymentGuardTest(t, 901))
	_, err = ReviewWalletRefund(parts[0].ID, 1, false, "驳回")
	require.NoError(t, err)
	require.Equal(t, 0, getUserQuotaForPaymentGuardTest(t, 901))
	applyXznPayTestEvent(t, "unfreeze", "TRADE_UNFREEZE", 0)
	require.Equal(t, 1000, getUserQuotaForPaymentGuardTest(t, 901))
}

func TestWalletRefundSplitsOrdersAtOriginalRate(t *testing.T) {
	setupWalletRefundTest(t, 1500)
	second := TopUp{UserId: 901, Amount: 10, Money: 20, CreditedQuota: 10 * money.Dollar, TradeNo: "XZN-SECOND", PaymentMethod: PaymentMethodXznPay, Status: common.TopUpStatusSuccess}
	require.NoError(t, DB.Create(&second).Error)
	parts, err := CreateWalletRefund(901, 1800, "test-refund-split-orders")
	require.NoError(t, err)
	require.Len(t, parts, 2)
	require.EqualValues(t, 1000, parts[0].AmountCents)
	require.EqualValues(t, 800, parts[1].AmountCents)
	require.EqualValues(t, 4*money.Dollar, parts[1].Quota)
	require.Equal(t, 100, getUserQuotaForPaymentGuardTest(t, 901))
}

func TestWalletRefundNewestEligiblePaymentFirst(t *testing.T) {
	setupWalletRefundTest(t, 1500)
	require.NoError(t, DB.Model(&TopUp{}).Where("user_id = ?", 901).
		Updates(map[string]any{"complete_time": 10, "provider_pay_type": "wxpay"}).Error)
	add := func(trade string, paidAt int64, frozen bool, reservation int) TopUp {
		order := TopUp{UserId: 901, Money: 10, CreditedQuota: 5 * money.Dollar, TradeNo: trade,
			PaymentMethod: PaymentMethodXznPay, ProviderPayType: "alipay", Status: common.TopUpStatusSuccess,
			CompleteTime: paidAt, ProviderFrozen: frozen, WalletRefundID: reservation}
		require.NoError(t, DB.Create(&order).Error)
		return order
	}
	earlier := add("earlier-in-same-second", 30, false, 0)
	latest := add("latest", 30, false, 0)
	add("higher-id-paid-earlier", 20, false, 0)
	add("frozen", 40, true, 0)
	add("reserved", 50, false, 99)

	quote, err := GetWalletRefundQuote(901)
	require.NoError(t, err)
	require.EqualValues(t, 3000, quote.MaxAmountCents)
	parts, err := CreateWalletRefund(901, 1500, "newest-first-request")
	require.NoError(t, err)
	require.Len(t, parts, 2)
	require.Equal(t, latest.Id, parts[0].TopUpID)
	require.Equal(t, latest.TradeNo, parts[0].OriginalTradeNo)
	require.Equal(t, "alipay", parts[0].ProviderPayType)
	require.EqualValues(t, 1000, parts[0].AmountCents)
	require.Equal(t, earlier.Id, parts[1].TopUpID)
	require.EqualValues(t, 500, parts[1].AmountCents)
	require.Equal(t, 750, getUserQuotaForPaymentGuardTest(t, 901))
}

func TestWalletRefundConcurrentApplications(t *testing.T) {
	setupWalletRefundTest(t, 500)
	var wg sync.WaitGroup
	errors := make(chan error, 2)
	for _, key := range []string{"concurrent-request-one", "concurrent-request-two"} {
		wg.Add(1)
		go func(key string) { defer wg.Done(); _, err := CreateWalletRefund(901, 300, key); errors <- err }(key)
	}
	wg.Wait()
	close(errors)
	succeeded := 0
	for err := range errors {
		if err == nil {
			succeeded++
		}
	}
	require.Equal(t, 1, succeeded)
	require.Equal(t, 200, getUserQuotaForPaymentGuardTest(t, 901))
}

func TestWalletHistoryFiltersAndUserIsolation(t *testing.T) {
	setupWalletRefundTest(t, 500)
	_, err := CreateWalletRefund(901, 150, "test-history-filtering")
	require.NoError(t, err)
	minimum, maximum := 1.0, 2.0
	filter := WalletHistoryFilter{Channel: "alipay", User: "xzn_pay_user", MinMoney: &minimum, MaxMoney: &maximum, RecordType: "refund", StartTime: common.GetTimestamp() - 60, EndTime: common.GetTimestamp() + 60}
	page := &common.PageInfo{Page: 1, PageSize: 10}
	items, total, err := GetWalletHistory(0, filter, page)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	require.Equal(t, "xzn_pay_user", items[0].Username)
	_, total, err = GetWalletHistory(999, filter, page)
	require.NoError(t, err)
	require.Zero(t, total)
}

func TestPendingWalletRefundCountTracksReviewNotViewing(t *testing.T) {
	setupWalletRefundTest(t, 500)
	count, err := GetPendingWalletRefundCount()
	require.NoError(t, err)
	require.Zero(t, count)
	parts, err := CreateWalletRefund(901, 150, "pending-count-request")
	require.NoError(t, err)
	count, err = GetPendingWalletRefundCount()
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	_, _, err = GetWalletHistory(0, WalletHistoryFilter{}, &common.PageInfo{Page: 1, PageSize: 10})
	require.NoError(t, err)
	count, err = GetPendingWalletRefundCount()
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	_, err = ReviewWalletRefund(parts[0].ID, 1, false, "驳回")
	require.NoError(t, err)
	count, err = GetPendingWalletRefundCount()
	require.NoError(t, err)
	require.Zero(t, count)
	parts, err = CreateWalletRefund(901, 150, "pending-count-approved")
	require.NoError(t, err)
	_, err = ReviewWalletRefund(parts[0].ID, 1, true, "通过")
	require.NoError(t, err)
	count, err = GetPendingWalletRefundCount()
	require.NoError(t, err)
	require.Zero(t, count)
}
