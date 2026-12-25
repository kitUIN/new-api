package model

import (
	"errors"
	"fmt"
	"github.com/QuantumNous/new-api/pkg/money"
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	RefundPending    = "refund_pending"
	RefundProcessing = "refund_processing"
	RefundUnknown    = "refund_unknown"
	RefundFailed     = "refund_failed"
	RefundRejected   = "refund_rejected"
	RefundSuccess    = "refund_success"
)

// The application key makes a retried submission safe even when it spans orders.
type WalletRefundApplication struct {
	ID          int    `json:"id"`
	UserID      int    `gorm:"uniqueIndex:idx_refund_application_key"`
	RequestKey  string `gorm:"type:varchar(64);uniqueIndex:idx_refund_application_key"`
	AmountCents int64
}

type WalletRefund struct {
	ID                 int       `json:"id"`
	ApplicationID      int       `json:"application_id" gorm:"index"`
	UserID             int       `json:"user_id" gorm:"index"`
	RequestedByAdminID int       `json:"requested_by_admin_id,omitempty" gorm:"not null;default:0"`
	TopUpID            int       `json:"top_up_id" gorm:"index"`
	TradeNo            string    `json:"trade_no" gorm:"type:varchar(255);uniqueIndex"`
	OriginalTradeNo    string    `json:"original_trade_no" gorm:"type:varchar(255)"`
	PaymentMethod      string    `json:"payment_method" gorm:"type:varchar(50)"`
	ProviderPayType    string    `json:"provider_pay_type" gorm:"type:varchar(50)"`
	AmountCents        int64     `json:"amount_cents"`
	Quota              money.USD `json:"quota"`
	Status             string    `json:"status" gorm:"type:varchar(32);index"`
	CreateTime         int64     `json:"create_time" gorm:"index"`
	CompleteTime       int64     `json:"complete_time"`
	ReviewerID         int       `json:"reviewer_id"`
	ReviewTime         int64     `json:"review_time"`
	ReviewReason       string    `json:"review_reason" gorm:"type:text"`
	LastError          string    `json:"last_error" gorm:"type:text"`
}

type WalletRefundQuote struct {
	MaxAmountCents    int64     `json:"max_amount_cents"`
	FrozenAmountCents int64     `json:"frozen_amount_cents"`
	ReservedQuota     money.USD `json:"reserved_quota"`
}

func GetPendingWalletRefundCount() (int64, error) {
	var count int64
	err := DB.Model(&WalletRefund{}).Where("status = ?", RefundPending).Count(&count).Error
	return count, err
}

func refundableTopUps(tx *gorm.DB, userID int) *gorm.DB {
	return tx.Where("user_id = ? AND payment_method = ? AND credited_quota > 0 AND provider_frozen = ? AND wallet_refund_id = 0 AND status IN ?", userID, PaymentMethodXznPay, false, []string{common.TopUpStatusSuccess, common.TopUpStatusPartialRefund}).
		Order("COALESCE(complete_time, 0) DESC, id DESC")
}

// Use the original payment/credit ratio, including discounts. Never refund more
// cash than was paid, or fund a refund from dividend quota.
func refundQuotaForCents(topUp TopUp, cents int64) money.USD {
	topUp.ProviderRefundedAmount += cents
	return calculateXznPayRefundedQuota(&topUp) - topUp.RefundedQuota
}

func allocateWalletRefund(topUps []TopUp, quota money.USD, requested int64) ([]WalletRefund, int64) {
	parts := make([]WalletRefund, 0)
	var total int64
	for _, topUp := range topUps {
		paid := decimal.NewFromFloat(topUp.Money).Round(2).Shift(2).IntPart()
		available := min(paid-topUp.ProviderRefundedAmount, requested-total)
		if available <= 0 || quota <= 0 {
			continue
		}
		low, high := int64(0), available
		for low < high {
			mid := low + (high-low+1)/2
			if refundQuotaForCents(topUp, mid) <= quota {
				low = mid
			} else {
				high = mid - 1
			}
		}
		cost := refundQuotaForCents(topUp, low)
		if low <= 0 || cost <= 0 {
			continue
		}
		parts = append(parts, WalletRefund{UserID: topUp.UserId, TopUpID: topUp.Id, OriginalTradeNo: topUp.TradeNo, PaymentMethod: topUp.PaymentMethod, ProviderPayType: topUp.ProviderPayType, AmountCents: low, Quota: cost, Status: RefundPending})
		quota -= cost
		total += low
	}
	return parts, total
}

// AdminID is set only by the authenticated admin route. A zero value is a
// self-service request. Recheck both accounts when reserving the balance.
type WalletRefundTarget struct {
	UserID  int
	AdminID int
}

func (target WalletRefundTarget) loadUser(tx *gorm.DB) (*User, error) {
	if target.UserID <= 0 {
		return nil, errors.New("无效的退款用户")
	}
	var user User
	if err := tx.Select("id, quota, role").First(&user, target.UserID).Error; err != nil {
		return nil, err
	}
	if target.AdminID != 0 {
		var admin User
		if err := tx.Select("id, role, status").First(&admin, target.AdminID).Error; err != nil {
			return nil, err
		}
		if admin.Status != common.UserStatusEnabled || admin.Id == user.Id ||
			(admin.Role != common.RoleRootUser && (admin.Role != common.RoleAdminUser || admin.Role <= user.Role)) {
			return nil, errors.New("无权代该用户申请退款")
		}
	}
	return &user, nil
}

func GetWalletRefundQuote(userID int) (*WalletRefundQuote, error) {
	return WalletRefundTarget{UserID: userID}.Quote()
}

func (target WalletRefundTarget) Quote() (*WalletRefundQuote, error) {
	user, err := target.loadUser(DB)
	if err != nil {
		return nil, err
	}
	var orders []TopUp
	if err := refundableTopUps(DB, user.Id).Find(&orders).Error; err != nil {
		return nil, err
	}
	_, maximum := allocateWalletRefund(orders, user.Quota, math.MaxInt64)
	quote := &WalletRefundQuote{MaxAmountCents: maximum}
	err = DB.Model(&WalletRefund{}).Where("user_id = ? AND status IN ?", user.Id, []string{RefundPending, RefundProcessing, RefundUnknown, RefundFailed}).Select("COALESCE(SUM(amount_cents), 0)").Scan(&quote.FrozenAmountCents).Error
	return quote, err
}

func CreateWalletRefund(userID int, cents int64, requestKey string) ([]WalletRefund, error) {
	return WalletRefundTarget{UserID: userID}.Request(cents, requestKey)
}

func (target WalletRefundTarget) Request(cents int64, requestKey string) ([]WalletRefund, error) {
	userID := target.UserID
	if cents <= 0 || len(requestKey) < 16 || len(requestKey) > 64 {
		return nil, errors.New("退款金额或请求标识无效")
	}
	var parts []WalletRefund
	err := DB.Transaction(func(tx *gorm.DB) error {
		application := WalletRefundApplication{UserID: userID, RequestKey: requestKey, AmountCents: cents}
		if err := tx.Create(&application).Error; err != nil {
			return err
		}
		var orders []TopUp
		if err := refundableTopUps(tx, userID).Clauses(clause.Locking{Strength: "UPDATE"}).Find(&orders).Error; err != nil {
			return err
		}
		user, err := target.loadUser(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Session(&gorm.Session{}))
		if err != nil {
			return err
		}
		var total int64
		parts, total = allocateWalletRefund(orders, user.Quota, cents)
		if total != cents {
			return errors.New("可退款余额不足：仅支持有可退原订单的普通余额")
		}
		var frozen money.USD
		for index := range parts {
			part := &parts[index]
			part.ApplicationID = application.ID
			part.RequestedByAdminID = target.AdminID
			part.TradeNo = fmt.Sprintf("REF-%d-%d", application.ID, part.TopUpID)
			part.CreateTime = common.GetTimestamp()
			if err := tx.Create(part).Error; err != nil {
				return err
			}
			result := tx.Model(&TopUp{}).Where("id = ? AND wallet_refund_id = 0", part.TopUpID).Updates(map[string]any{"wallet_refund_id": part.ID, "wallet_refund_quota": part.Quota})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errors.New("原订单退款状态已变化，请重试")
			}
			frozen += part.Quota
		}
		result := tx.Model(&User{}).Where("id = ? AND quota >= ?", userID, frozen).UpdateColumn("quota", gorm.Expr("quota - ?", frozen))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("普通余额不足")
		}
		return nil
	})
	if err != nil {
		var existing WalletRefundApplication
		if lookup := DB.Where("user_id = ? AND request_key = ?", userID, requestKey).First(&existing).Error; lookup == nil {
			if _, accessErr := target.loadUser(DB); accessErr != nil {
				return nil, accessErr
			}
			if existing.AmountCents != cents {
				return nil, errors.New("请勿使用同一请求标识提交不同金额")
			}
			err = DB.Where("application_id = ? AND requested_by_admin_id = ?", existing.ID, target.AdminID).Order("id ASC").Find(&parts).Error
			if err == nil && len(parts) == 0 {
				return nil, errors.New("请勿重复使用其他申请人的请求标识")
			}
		}
	}
	if err == nil {
		_ = InvalidateUserCache(userID)
	}
	return parts, err
}

// Lock in top-up -> refund -> user order, shared with provider callbacks.
func withWalletRefund(id int, fn func(*gorm.DB, *TopUp, *WalletRefund) error) error {
	var reference WalletRefund
	if err := DB.First(&reference, id).Error; err != nil {
		return err
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		// A write first also serializes transactions on SQLite.
		if err := tx.Model(&TopUp{}).Where("id = ?", reference.TopUpID).UpdateColumn("wallet_refund_id", gorm.Expr("wallet_refund_id")).Error; err != nil {
			return err
		}
		var topUp TopUp
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&topUp, reference.TopUpID).Error; err != nil {
			return err
		}
		var refund WalletRefund
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&refund, id).Error; err != nil {
			return err
		}
		return fn(tx, &topUp, &refund)
	})
	if err == nil {
		_ = InvalidateUserCache(reference.UserID)
	}
	return err
}

func ReviewWalletRefund(id, reviewer int, approve bool, reason string) (*WalletRefund, error) {
	var result WalletRefund
	err := withWalletRefund(id, func(tx *gorm.DB, topUp *TopUp, refund *WalletRefund) error {
		if refund.Status != RefundPending && refund.Status != RefundFailed {
			return errors.New("退款状态已变化，请刷新；处理中或结果未知的退款不能重复操作")
		}
		if topUp.WalletRefundID != refund.ID {
			return errors.New("原订单退款状态不一致")
		}
		refund.ReviewerID, refund.ReviewTime, refund.ReviewReason = reviewer, common.GetTimestamp(), reason
		if approve {
			if topUp.ProviderFrozen {
				return errors.New("原支付订单已被平台冻结，暂不能退款")
			}
			refund.Status, refund.LastError = RefundProcessing, ""
		} else {
			refund.Status, refund.CompleteTime = RefundRejected, common.GetTimestamp()
			if topUp.ProviderFrozen {
				topUp.FrozenQuota += refund.Quota
			} else if err := tx.Model(&User{}).Where("id = ?", refund.UserID).UpdateColumn("quota", gorm.Expr("quota + ?", refund.Quota)).Error; err != nil {
				return err
			}
			topUp.WalletRefundID, topUp.WalletRefundQuota = 0, 0
			if err := tx.Save(topUp).Error; err != nil {
				return err
			}
		}
		result = *refund
		return tx.Save(refund).Error
	})
	return &result, err
}

// A successful API reply and its callback settle the very same reservation.
// Retain the pointer after the reply until the callback arrives, so that the
// callback cannot debit the wallet a second time.
func settleWalletRefund(tx *gorm.DB, topUp *TopUp, refund *WalletRefund, callback bool) (money.USD, error) {
	var delta money.USD
	if refund.Status != RefundSuccess {
		if topUp.ProviderFrozen {
			topUp.FrozenQuota += refund.Quota
		}
		var err error
		delta, err = applyXznPayState(topUp, XznPayEventInput{ProviderStatus: "TRADE_REFUND", RefundAmountCents: refund.AmountCents})
		if err != nil {
			return 0, err
		}
		if !topUp.ProviderFrozen {
			delta += refund.Quota
		}
		refund.Status, refund.CompleteTime, refund.LastError = RefundSuccess, common.GetTimestamp(), ""
		topUp.WalletRefundQuota = 0
	}
	if callback {
		topUp.WalletRefundID = 0
	}
	return delta, tx.Save(refund).Error
}

func FinishWalletRefund(id int, status, message string) error {
	return withWalletRefund(id, func(tx *gorm.DB, topUp *TopUp, refund *WalletRefund) error {
		if refund.Status == RefundSuccess {
			return nil
		} // callback won the race
		if refund.Status != RefundProcessing && refund.Status != RefundUnknown {
			return errors.New("退款状态不允许结算")
		}
		if status == RefundSuccess {
			delta, err := settleWalletRefund(tx, topUp, refund, false)
			if err != nil {
				return err
			}
			if delta != 0 {
				if err := tx.Model(&User{}).Where("id = ?", refund.UserID).UpdateColumn("quota", gorm.Expr("quota + ?", delta)).Error; err != nil {
					return err
				}
			}
			return tx.Save(topUp).Error
		}
		if status != RefundFailed && status != RefundUnknown {
			return errors.New("无效的退款结果")
		}
		refund.Status, refund.LastError = status, message
		return tx.Save(refund).Error
	})
}

// Explicit reconciliation is required after a timeout/crash: never retry an
// ambiguous request against a provider without an idempotency key.
func ReconcileWalletRefund(id, reviewer int, succeeded bool, evidence string) error {
	if len(evidence) < 5 {
		return errors.New("请填写支付平台核对结果及凭据（至少 5 个字符）")
	}
	return withWalletRefund(id, func(tx *gorm.DB, topUp *TopUp, refund *WalletRefund) error {
		if refund.Status != RefundUnknown && !(refund.Status == RefundProcessing && common.GetTimestamp()-refund.ReviewTime >= 60) {
			return errors.New("仅允许核对结果未知或超过一分钟仍处理中的退款")
		}
		refund.ReviewerID, refund.ReviewTime = reviewer, common.GetTimestamp()
		refund.ReviewReason += "\n核对：" + evidence
		if succeeded {
			delta, err := settleWalletRefund(tx, topUp, refund, false)
			if err != nil {
				return err
			}
			if delta != 0 {
				if err := tx.Model(&User{}).Where("id = ?", refund.UserID).UpdateColumn("quota", gorm.Expr("quota + ?", delta)).Error; err != nil {
					return err
				}
			}
			return tx.Save(topUp).Error
		}
		refund.Status, refund.LastError = RefundFailed, "管理员已核实未退款，可重试或驳回"
		return tx.Save(refund).Error
	})
}
