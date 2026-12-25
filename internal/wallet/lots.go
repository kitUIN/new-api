package wallet

import (
	"errors"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/QuantumNous/new-api/types"
)

// Debit consumes a locked, expiry-sorted wallet. The difference between the
// temporary balance and the dated lots is the non-expiring portion.
func Debit(amount, temporary money.USD, active, used types.TemporaryLots) (money.USD, types.TemporaryLots, types.TemporaryLots) {
	debit := min(amount, temporary)
	for left := debit; left > 0 && len(active) > 0; {
		lot := active[0]
		lot.Quota = min(left, lot.Quota)
		used = append(used, lot)
		left -= lot.Quota
		active[0].Quota -= lot.Quota
		if active[0].Quota == 0 {
			active = active[1:]
		}
	}
	return debit, active, used
}

// Refund unwinds ordinary credit first. Returned dated lots pass through the
// store's expiry and audit checks before they become available again.
func Refund(amount, charged, temporary money.USD, used types.TemporaryLots) (money.USD, types.TemporaryLots, types.TemporaryLots, error) {
	if amount < 0 || amount > charged || temporary < 0 || temporary > charged {
		return 0, nil, nil, errors.New("invalid wallet refund")
	}
	delta := -max(0, amount-(charged-temporary))
	keep := temporary + delta
	remaining := used[:0]
	var returned types.TemporaryLots
	for _, lot := range used {
		n := min(keep, lot.Quota)
		if n > 0 {
			part := lot
			part.Quota = n
			remaining = append(remaining, part)
			keep -= n
		}
		lot.Quota -= n
		if lot.Quota > 0 {
			returned = append(returned, lot)
		}
	}
	return delta, remaining, returned, nil
}
