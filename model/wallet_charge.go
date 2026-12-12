package model

import (
	"errors"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"gorm.io/gorm"
)

// AdjustWalletCharge returns the signed change to the dividend-funded portion
// of this charge. A partial refund unwinds the ordinary portion first, so the
// final charge uses the same split as a direct debit of the final amount.
func AdjustWalletCharge(userID, delta, charged, dividendCharged int, debits *types.TemporaryLots) (int, error) {
	if delta == 0 {
		return 0, nil
	}
	dividend := 0
	var lots types.TemporaryLots
	if debits != nil {
		lots = slices.Clone(*debits)
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		if delta > 0 {
			// Most wallets have no dividends. This conditional write also obtains
			// SQLite's write lock before reading the balance in the mixed case.
			result := tx.Model(&User{}).Where("id = ? AND dividend_quota = 0", userID).UpdateColumn("quota", gorm.Expr("quota - ?", delta))
			if result.Error != nil || result.RowsAffected == 1 {
				return result.Error
			}
		}
		user, err := lockedWallet(tx, userID)
		if err != nil {
			return err
		}
		now := common.GetTimestamp()
		if delta > 0 {
			if err := user.expireLots(tx, now); err != nil {
				return err
			}
			dividend = min(delta, user.DividendQuota)
			for left := dividend; left > 0 && len(user.TemporaryLots) > 0; {
				lot := user.TemporaryLots[0]
				lot.Quota = min(left, lot.Quota)
				lots = append(lots, lot)
				left -= lot.Quota
				user.TemporaryLots[0].Quota -= lot.Quota
				if user.TemporaryLots[0].Quota == 0 {
					user.TemporaryLots = user.TemporaryLots[1:]
				}
			}
			user.DividendQuota -= dividend
		} else {
			if -delta > charged || dividendCharged < 0 || dividendCharged > charged {
				return errors.New("invalid wallet refund")
			}
			dividend = -max(0, -delta-(charged-dividendCharged))
			user.DividendQuota -= dividend
			// Preserve the earliest expiring credits in the final charge. Any
			// dated portion returned after expiry lapses in this transaction.
			keep := dividendCharged + dividend
			remaining := lots[:0]
			for _, lot := range lots {
				used := min(keep, lot.Quota)
				if used > 0 {
					part := lot
					part.Quota = used
					remaining = append(remaining, part)
					keep -= used
				}
				lot.Quota -= used
				if lot.Quota > 0 {
					user.addLot(lot)
				}
			}
			lots = remaining
			if err := user.expireLots(tx, now); err != nil {
				return err
			}
		}
		return user.saveWallet(tx, delta-dividend)
	})
	if err != nil {
		return 0, err
	}
	if debits != nil {
		*debits = lots
	}
	clearWalletCache(userID)
	return dividend, nil
}
