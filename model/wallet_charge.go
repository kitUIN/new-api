package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AdjustWalletCharge returns the signed change to the dividend-funded portion
// of this charge. A partial refund unwinds the ordinary portion first, so the
// final charge uses the same split as a direct debit of the final amount.
func AdjustWalletCharge(userID, delta, charged, dividendCharged int) (int, error) {
	if delta == 0 {
		return 0, nil
	}
	dividend := 0
	err := DB.Transaction(func(tx *gorm.DB) error {
		wallet := func() *gorm.DB { return tx.Model(&User{}).Where("id = ?", userID) }
		if delta > 0 {
			// Most wallets have no dividends. This conditional write also obtains
			// SQLite's write lock before reading the balance in the mixed case.
			result := wallet().Where("dividend_quota = 0").UpdateColumn("quota", gorm.Expr("quota - ?", delta))
			if result.Error != nil || result.RowsAffected == 1 {
				return result.Error
			}
			var user User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("dividend_quota").First(&user, userID).Error; err != nil {
				return err
			}
			dividend = min(delta, user.DividendQuota)
		} else {
			if -delta > charged || dividendCharged < 0 || dividendCharged > charged {
				return errors.New("invalid wallet refund")
			}
			dividend = -max(0, -delta-(charged-dividendCharged))
		}
		result := wallet().UpdateColumns(map[string]any{
			"quota":          gorm.Expr("quota - ?", delta-dividend),
			"dividend_quota": gorm.Expr("dividend_quota - ?", dividend),
		})
		if result.Error == nil && result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return result.Error
	})
	if err != nil {
		return 0, err
	}
	if err := invalidateUserCache(userID); err != nil {
		common.SysLog("failed to invalidate wallet cache: " + err.Error())
	}
	return dividend, nil
}
