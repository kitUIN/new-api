package payment

import "github.com/QuantumNous/new-api/pkg/money"

// RefundableCents caps a provider refund by ordinary credit and the amount
// paid. Cost uses the original payment ratio and cumulative rounding.
func RefundableCents(available int64, ordinary money.USD, cost func(int64) money.USD) int64 {
	low, high := int64(0), available
	for low < high {
		mid := low + (high-low+1)/2
		if cost(mid) <= ordinary {
			low = mid
		} else {
			high = mid - 1
		}
	}
	return low
}
