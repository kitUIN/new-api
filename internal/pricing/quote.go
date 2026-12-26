// Package pricing evaluates captured USD rates. It never consults a live catalog.
package pricing

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/QuantumNous/new-api/types"
	"github.com/shopspring/decimal"
)

type Quote struct {
	Price types.PriceData
	Tier  float64
}

func (q Quote) base(usage types.TokenUsage) decimal.Decimal {
	amount := decimal.Zero
	if q.Price.UsePrice {
		amount = decimal.NewFromFloat(q.Price.ModelPrice)
	} else if q.Price.TokenPrices != nil {
		amount = q.Price.TokenPrices.CostUSD(usage)
	}
	return amount.Mul(decimal.NewFromFloat(q.Price.GroupRatioInfo.GroupRatio)).Mul(decimal.NewFromFloat(q.Tier))
}

func (q Quote) Estimate(prompt, minimum, audio, output int) (money.USD, error) {
	audio = min(prompt, audio)
	return money.FromDecimal(q.base(types.TokenUsage{Input: max(prompt, minimum) - audio, AudioInput: audio, Output: output}))
}

type Usage struct {
	Prompt, Completion, CacheRead, CacheWrite, WriteHour, Image, AudioInput, AudioOutput int
	SeparateCache                                                                        bool
	Hosted, Custom                                                                       decimal.Decimal
}

// Hosted tool costs have the group multiplier applied already. A custom
// surcharge is added after per-request adjustments. Round only at the boundary.
func (q Quote) Actual(u Usage) money.USD {
	return money.Round(q.Amount(u))
}

// Amount returns the unrounded USD value of the captured usage.
func (q Quote) Amount(u Usage) decimal.Decimal {
	base := u.Prompt
	if !u.SeparateCache {
		base -= u.CacheRead + u.CacheWrite
	}
	base = max(0, base-u.Image)
	audio, outputAudio := min(base, u.AudioInput), min(u.Completion, u.AudioOutput)
	amount := q.base(types.TokenUsage{
		Input: base - audio, Output: u.Completion - outputAudio,
		CacheRead: u.CacheRead, CacheWrite: u.CacheWrite - u.WriteHour, CacheWrite1h: u.WriteHour,
		Image: u.Image, AudioInput: audio, AudioOutput: outputAudio,
	}).Add(u.Hosted)
	for _, r := range q.Price.OtherRatios {
		amount = amount.Mul(decimal.NewFromFloat(r))
	}
	return amount.Add(u.Custom)
}
