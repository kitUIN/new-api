package pricing

import (
	"testing"

	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/QuantumNous/new-api/types"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func TestQuoteParity(t *testing.T) {
	for _, fixed := range []bool{false, true} {
		for _, ratio := range []float64{0, 0.3, 1, 1.25} {
			rates := types.TokenPrices{Input: 2, Output: 8}
			window := &types.GroupTimedRatioSnapshot{}
			q := Quote{Price: types.PriceData{GroupRatioInfo: types.GroupRatioInfo{GroupRatio: ratio, TimedRatio: window}, UsePrice: fixed, TokenPrices: &rates, ModelPrice: 0.25}, Tier: 1.2}
			base := rates.CostUSD(types.TokenUsage{Input: 250000, Output: 3})
			if fixed {
				base = decimal.NewFromFloat(0.25)
			}
			want := base.Mul(decimal.NewFromFloat(ratio)).Mul(decimal.NewFromFloat(q.Tier))
			got, err := q.Estimate(10, 250000, 0, 3)
			require.NoError(t, err)
			require.Equal(t, money.Round(want), got)
			require.Equal(t, got, q.Actual(Usage{Prompt: 250000, Completion: 3}))
			require.Same(t, window, q.Price.GroupRatioInfo.TimedRatio)
		}
	}
}
