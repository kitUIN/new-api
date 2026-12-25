package model

import (
	"errors"
	"github.com/QuantumNous/new-api/pkg/money"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

func applyXznPayWalletEvent(tx *gorm.DB, topUp *TopUp, input XznPayEventInput) (money.USD, error) {
	if input.ProviderTradeNo != "" && topUp.ProviderTradeNo != "" && input.ProviderTradeNo != topUp.ProviderTradeNo {
		return 0, errors.New("XznPay 平台订单号不匹配")
	}
	if input.ProviderStatus != "TRADE_REFUND" || topUp.WalletRefundID == 0 {
		return applyXznPayState(topUp, input)
	}
	var refund WalletRefund
	if err := tx.First(&refund, topUp.WalletRefundID).Error; err != nil {
		return 0, err
	}
	if refund.AmountCents == input.RefundAmountCents {
		return settleWalletRefund(tx, topUp, &refund, true)
	}
	// A provider-side refund changed the original order independently. Release
	// the local reservation before applying it, so it cannot be debited twice.
	var released money.USD
	if refund.Status != RefundSuccess {
		if topUp.ProviderFrozen {
			topUp.FrozenQuota += refund.Quota
		} else {
			released = refund.Quota
		}
		refund.Status, refund.CompleteTime = RefundRejected, common.GetTimestamp()
		refund.ReviewReason = "支付平台已发生其他金额退款，本地申请自动撤销"
		if err := tx.Save(&refund).Error; err != nil {
			return 0, err
		}
		topUp.WalletRefundID, topUp.WalletRefundQuota = 0, 0
	} else {
		// The known successful refund still needs its matching callback.
		return 0, errors.New("退款金额与待确认的支付退款不一致，请核对支付平台")
	}
	delta, err := applyXznPayState(topUp, input)
	return released + delta, err
}
