package billingexpr

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/shopspring/decimal"
)

// QuotaRound converts a computed dollar amount to a ledger amount.
func QuotaRound(usd float64) money.USD { return money.Round(decimal.NewFromFloat(usd)) }
