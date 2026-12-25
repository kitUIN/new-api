package model

import (
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/QuantumNous/new-api/types"
	"gorm.io/gorm"
)

func invalidateBalances(userID, tokenID, subscriptionID int) {
	if subscriptionID == 0 {
		clearWalletCache(userID)
	}
	if common.RedisEnabled && tokenID > 0 {
		var token Token
		if err := DB.Unscoped().Select(commonKeyCol).First(&token, tokenID).Error; err == nil {
			if err = cacheDeleteToken(token.Key); err != nil {
				common.SysError(err.Error())
			}
		}
	}
}

// All three ledgers use the caller's transaction. There is no intermediate
// state in which funding committed and the token still needs to be adjusted.
func adjustTokenInTx(tx *gorm.DB, userID, tokenID int, delta money.USD, reserve bool) error {
	if delta == 0 || tokenID == 0 {
		return nil
	}
	q := tx.Model(&Token{}).Where("id = ? AND user_id = ?", tokenID, userID)
	if reserve {
		q = q.Where("(unlimited_quota = ? OR remain_quota >= ?)", true, delta)
	} else {
		q = q.Unscoped()
	}
	result := q.Updates(map[string]any{"remain_quota": gorm.Expr("remain_quota - ?", delta), "used_quota": gorm.Expr("used_quota + ?", delta), "accessed_time": common.GetTimestamp()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskTokenQuota
	}
	return nil
}

// RelayCharge is the funding receipt for one round. The caller publishes
// changes only after the database commits both balances.
type RelayCharge struct {
	UserID, TokenID, SubscriptionID int
	RequestID                       string
	Charged, Dividend               money.USD
	Lots                            types.TemporaryLots
}

func (c *RelayCharge) Apply(delta money.USD, precharge, cancel bool) error {
	if delta == 0 {
		return nil
	}
	next := *c
	next.Lots = slices.Clone(c.Lots)
	err := DB.Transaction(func(tx *gorm.DB) error {
		if c.SubscriptionID > 0 {
			if err := adjustSubscription(tx, c.SubscriptionID, delta); err != nil {
				return err
			}
			if cancel {
				if err := tx.Model(&SubscriptionPreConsumeRecord{}).Where("request_id = ? AND user_subscription_id = ?", c.RequestID, c.SubscriptionID).Update("status", "refunded").Error; err != nil {
					return err
				}
			}
		} else {
			change, err := adjustWalletInTx(tx, c.UserID, delta, c.Charged, c.Dividend, &next.Lots, precharge)
			if err != nil {
				return err
			}
			next.Dividend += change
		}
		return adjustTokenInTx(tx, c.UserID, c.TokenID, delta, precharge)
	})
	if err != nil {
		return err
	}
	next.Charged += delta
	*c = next
	invalidateBalances(c.UserID, c.TokenID, c.SubscriptionID)
	return nil
}

func (c *RelayCharge) ReserveSubscription(amount money.USD) (*SubscriptionPreConsumeResult, error) {
	var result *SubscriptionPreConsumeResult
	now := GetDBTimestamp()
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		result, err = reserveSubscription(tx, c.RequestID, c.UserID, amount, now)
		if err != nil {
			return err
		}
		if result.Reused {
			return ErrSubmissionState
		}
		return adjustTokenInTx(tx, c.UserID, c.TokenID, amount, true)
	})
	if err != nil {
		return nil, err
	}
	c.SubscriptionID = result.UserSubscriptionId
	c.Charged = result.PreConsumed
	invalidateBalances(c.UserID, c.TokenID, c.SubscriptionID)
	return result, nil
}
