package types

import "github.com/shopspring/decimal"

// TokenPrices holds independent USD prices per million tokens. Optional lanes
// inherit the corresponding text price when omitted. A specified zero is free.
type TokenPrices struct {
	Input        float64  `json:"input"`
	Output       float64  `json:"output"`
	CacheRead    *float64 `json:"cache_read,omitempty"`
	CacheWrite   *float64 `json:"cache_write,omitempty"`
	CacheWrite1h *float64 `json:"cache_write_1h,omitempty"`
	Image        *float64 `json:"image,omitempty"`
	AudioInput   *float64 `json:"audio_input,omitempty"`
	AudioOutput  *float64 `json:"audio_output,omitempty"`
}

func PriceOr(p *float64, fallback float64) float64 {
	if p != nil {
		return *p
	}
	return fallback
}

type TokenUsage struct {
	Input, Output, CacheRead, CacheWrite, CacheWrite1h, Image, AudioInput, AudioOutput int
}

// CostUSD expects disjoint usage buckets. Keep full precision until the final
// amount, including discounts and surcharges, is posted to the wallet.
func (p TokenPrices) CostUSD(u TokenUsage) decimal.Decimal {
	cost := decimal.Zero
	add := func(n int, price float64) {
		if n > 0 && price > 0 {
			cost = cost.Add(decimal.NewFromInt(int64(n)).Mul(decimal.NewFromFloat(price)))
		}
	}
	add(u.Input, p.Input)
	add(u.Output, p.Output)
	add(u.CacheRead, PriceOr(p.CacheRead, p.Input))
	add(u.CacheWrite, PriceOr(p.CacheWrite, p.Input))
	add(u.CacheWrite1h, PriceOr(p.CacheWrite1h, PriceOr(p.CacheWrite, p.Input)))
	add(u.Image, PriceOr(p.Image, p.Input))
	add(u.AudioInput, PriceOr(p.AudioInput, p.Input))
	add(u.AudioOutput, PriceOr(p.AudioOutput, p.Output))
	return cost.Shift(-6)
}

func (p TokenPrices) IsFree() bool {
	if p.Input != 0 || p.Output != 0 {
		return false
	}
	for _, v := range []*float64{p.AudioInput, p.AudioOutput, p.CacheRead, p.CacheWrite, p.CacheWrite1h, p.Image} {
		if v != nil && *v != 0 {
			return false
		}
	}
	return true
}
