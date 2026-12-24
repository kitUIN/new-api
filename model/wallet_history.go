package model

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

type WalletHistoryFilter struct {
	Keyword    string
	Channel    string
	User       string
	StartTime  int64
	EndTime    int64
	MinMoney   *float64
	MaxMoney   *float64
	RecordType string
}

type WalletHistoryRecord struct {
	CanReconcile       bool    `json:"can_reconcile" gorm:"-"`
	ID                 int     `json:"id"`
	UserID             int     `json:"user_id"`
	Username           string  `json:"username"`
	DisplayName        string  `json:"display_name"`
	Amount             float64 `json:"amount"`
	Money              float64 `json:"money"`
	TradeNo            string  `json:"trade_no"`
	OriginalTradeNo    string  `json:"original_trade_no"`
	PaymentMethod      string  `json:"payment_method"`
	ProviderPayType    string  `json:"provider_pay_type"`
	ProviderTradeNo    string  `json:"provider_trade_no"`
	ProviderStatus     string  `json:"provider_status"`
	CreateTime         int64   `json:"create_time"`
	CompleteTime       int64   `json:"complete_time"`
	Status             string  `json:"status"`
	RecordType         string  `json:"record_type"`
	RequestedByAdminID int     `json:"requested_by_admin_id,omitempty"`
	ReviewReason       string  `json:"review_reason"`
	LastError          string  `json:"last_error"`
	ReviewerID         int     `json:"reviewer_id"`
	ReviewTime         int64   `json:"review_time"`
}

func walletHistoryQuery(userID int, filter WalletHistoryFilter) (*gorm.DB, error) {
	topUps := DB.Model(&TopUp{}).Select("id, user_id, amount, money, trade_no, payment_method, provider_pay_type, provider_trade_no, provider_status, create_time, complete_time, status, 'topup' AS record_type, '' AS original_trade_no, '' AS review_reason, '' AS last_error, 0 AS reviewer_id, 0 AS review_time, 0 AS requested_by_admin_id")
	refunds := DB.Model(&WalletRefund{}).Select("id, user_id, quota * 1.0 / ? AS amount, amount_cents / 100.0 AS money, trade_no, payment_method, provider_pay_type, '' AS provider_trade_no, '' AS provider_status, create_time, complete_time, status, 'refund' AS record_type, original_trade_no, review_reason, last_error, reviewer_id, review_time, requested_by_admin_id", common.QuotaPerUnit)
	if userID > 0 {
		topUps, refunds = topUps.Where("user_id = ?", userID), refunds.Where("user_id = ?", userID)
	}
	query := DB.Table("(? UNION ALL ?) AS wallet_orders", topUps, refunds).Joins("LEFT JOIN users ON users.id = wallet_orders.user_id")
	if filter.Keyword != "" {
		pattern, err := sanitizeLikePattern(filter.Keyword)
		if err != nil {
			return nil, err
		}
		query = query.Where("(trade_no LIKE ? ESCAPE '!' OR original_trade_no LIKE ? ESCAPE '!')", pattern, pattern)
	}
	if filter.Channel != "" {
		query = query.Where("(payment_method = ? OR provider_pay_type = ?)", filter.Channel, filter.Channel)
	}
	if userID == 0 && filter.User != "" {
		pattern, err := sanitizeLikePattern(filter.User)
		if err != nil {
			return nil, err
		}
		id, _ := strconv.Atoi(filter.User)
		query = query.Where("(wallet_orders.user_id = ? OR users.username LIKE ? ESCAPE '!' OR users.display_name LIKE ? ESCAPE '!')", id, pattern, pattern)
	}
	if filter.StartTime > 0 {
		query = query.Where("create_time >= ?", filter.StartTime)
	}
	if filter.EndTime > 0 {
		query = query.Where("create_time <= ?", filter.EndTime)
	}
	if filter.MinMoney != nil {
		query = query.Where("money >= ?", *filter.MinMoney)
	}
	if filter.MaxMoney != nil {
		query = query.Where("money <= ?", *filter.MaxMoney)
	}
	if filter.RecordType != "" {
		query = query.Where("record_type = ?", filter.RecordType)
	}
	return query, nil
}

func GetWalletHistory(userID int, filter WalletHistoryFilter, page *common.PageInfo) ([]WalletHistoryRecord, int64, error) {
	query, err := walletHistoryQuery(userID, filter)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var records []WalletHistoryRecord
	err = query.Select("wallet_orders.*, users.username, users.display_name").Order("create_time DESC, record_type DESC, wallet_orders.id DESC").Limit(page.GetPageSize()).Offset(page.GetStartIdx()).Scan(&records).Error
	for i := range records {
		if userID > 0 {
			records[i].RequestedByAdminID = 0
		}
		records[i].CanReconcile = records[i].Status == RefundUnknown || (records[i].Status == RefundProcessing && common.GetTimestamp()-records[i].ReviewTime >= 60)
	}
	return records, total, err
}
