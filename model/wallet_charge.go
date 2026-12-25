package model

import (
	"errors"
	"github.com/QuantumNous/new-api/pkg/money"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"gorm.io/gorm"
)

var ErrInsufficientWalletQuota = errors.New("insufficient wallet quota")

// PreConsumeWalletQuota rechecks the available credit in the debit transaction.
// Settlement must still charge actual usage even when it exceeds the estimate.
func PreConsumeWalletQuota(userID int, amount money.USD, debits *types.TemporaryLots) (money.USD, error) {
	if amount < 0 {
		return 0, errors.New("invalid wallet precharge")
	}
	return adjustWalletCharge(userID, amount, 0, 0, debits, true)
}

// AdjustWalletCharge returns the signed change to the dividend-funded portion
// of this charge. A partial refund unwinds the ordinary portion first, so the
// final charge uses the same split as a direct debit of the final amount.
func AdjustWalletCharge(userID int, delta, charged, dividendCharged money.USD, debits *types.TemporaryLots) (money.USD, error) {
	return adjustWalletCharge(userID, delta, charged, dividendCharged, debits, false)
}

func adjustWalletCharge(userID int, delta, charged, dividendCharged money.USD, debits *types.TemporaryLots, precharge bool) (money.USD, error) {
	var change money.USD
	var lots types.TemporaryLots
	if debits != nil {
		lots = slices.Clone(*debits)
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		change, err = adjustWalletInTx(tx, userID, delta, charged, dividendCharged, &lots, precharge)
		return err
	})
	if err != nil {
		return 0, err
	}
	if debits != nil {
		*debits = lots
	}
	if delta != 0 {
		clearWalletCache(userID)
	}
	return change, nil
}

func adjustWalletInTx(tx *gorm.DB, userID int, delta, charged, dividendCharged money.USD, debits *types.TemporaryLots, precharge bool) (money.USD, error) {
	if delta == 0 {
		return 0, nil
	}
	var dividend money.USD
	lots := *debits
	err := func() error {
		if delta > 0 {
			// Most wallets have no dividends. This conditional write also obtains
			// SQLite's write lock before reading the balance in the mixed case.
			query := tx.Model(&User{}).Where("id = ? AND dividend_quota = 0", userID)
			if precharge {
				query = query.Where("quota >= ?", delta)
			}
			result := query.UpdateColumn("quota", gorm.Expr("quota - ?", delta))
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
			if precharge && !user.canPreConsume(user.Quota+user.DividendQuota, delta) {
				return ErrInsufficientWalletQuota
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
	}()
	if err == nil {
		*debits = lots
	}
	return dividend, err
}
