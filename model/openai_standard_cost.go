package model

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/internal/pricing"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/QuantumNous/new-api/types"
	"github.com/shopspring/decimal"
)

// Use the same frozen inputs for new settlements and pre-upgrade windows.
// A free group can still consume upstream capacity, so dividing the wallet
// charge by the group ratio cannot recover the account's usage in general.
type openAIPriceSnapshot struct {
	TokenPrices     *types.TokenPrices `json:"token_prices"`
	ModelPrice      *float64           `json:"model_price"`
	TieredCost      *float64           `json:"tiered_actual_quota_before_group"`
	TieredEstimate  *float64           `json:"estimated_quota_before_group"`
	CacheRead       int                `json:"cache_tokens"`
	CacheWrite      int                `json:"cache_write_tokens"`
	WriteHour       int                `json:"cache_creation_tokens_1h"`
	Image           int                `json:"image_output"`
	AudioInput      int                `json:"audio_input_token_count"`
	AudioOutput     int                `json:"audio_output"`
	WebSearchPrice  float64            `json:"web_search_price"`
	WebSearchCount  int                `json:"web_search_call_count"`
	FileSearchPrice float64            `json:"file_search_price"`
	FileSearchCount int                `json:"file_search_call_count"`
	ImageCallCost   float64            `json:"image_generation_call_price"`
	Tools           []struct {
		Price float64 `json:"price"`
		Count int     `json:"count"`
	} `json:"tool_surcharges"`
	GroupRatio *float64 `json:"group_ratio"`
	TrafficFee struct {
		Quota money.USD `json:"quota"`
	} `json:"traffic_fee"`
}

func (p openAIPriceSnapshot) toolsUSD() decimal.Decimal {
	// Search and custom tools are priced per thousand calls. The image
	// amount already includes every completed image in the round.
	total := decimal.NewFromFloat(p.ImageCallCost)
	add := func(price float64, count int) {
		if price > 0 && count > 0 {
			total = total.Add(decimal.NewFromFloat(price).Mul(decimal.NewFromInt(int64(count))).Shift(-3))
		}
	}
	add(p.WebSearchPrice, p.WebSearchCount)
	add(p.FileSearchPrice, p.FileSearchCount)
	for _, tool := range p.Tools {
		add(tool.Price, tool.Count)
	}
	return total
}

func (log *Log) openAIStandardCost() money.USD {
	var p openAIPriceSnapshot
	if log.Other != "" && common.UnmarshalJsonStr(log.Other, &p) != nil {
		return 0
	}
	// Migrated token-priced logs can still carry the old -1 sentinel.
	if p.ModelPrice != nil && *p.ModelPrice < 0 {
		p.ModelPrice = nil
	}
	tools := p.toolsUSD()
	var amount decimal.Decimal
	switch {
	case p.TieredCost != nil:
		amount = decimal.NewFromFloat(*p.TieredCost).Add(tools)
	case p.TieredEstimate != nil:
		// A failed tiered expression settles against its frozen estimate.
		amount = decimal.NewFromFloat(*p.TieredEstimate).Add(tools)
	case p.ModelPrice != nil || p.TokenPrices != nil:
		if log.PromptTokens+log.CompletionTokens == 0 && tools.IsZero() {
			return 0
		}
		price := types.PriceData{TokenPrices: p.TokenPrices, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}}
		if p.ModelPrice != nil {
			price.UsePrice, price.ModelPrice = true, *p.ModelPrice
		}
		amount = (pricing.Quote{Price: price, Tier: 1}).Amount(pricing.Usage{
			Prompt: log.PromptTokens, Completion: log.CompletionTokens,
			CacheRead: max(log.CacheTokens, p.CacheRead), CacheWrite: max(log.CacheCreationTokens, p.CacheWrite),
			WriteHour: p.WriteHour, Image: p.Image, AudioInput: p.AudioInput, AudioOutput: p.AudioOutput,
			Hosted: tools,
		})
	case !tools.IsZero():
		amount = tools
	default:
		// Older logs without unit prices may only carry the effective ratio.
		// The local traffic fee is independent of both model and group.
		if p.GroupRatio == nil || *p.GroupRatio <= 0 {
			return 0
		}
		amount = (log.Quota - p.TrafficFee.Quota).Decimal().Div(decimal.NewFromFloat(*p.GroupRatio))
	}
	cost, err := money.FromDecimal(amount)
	if err != nil || cost < 0 {
		return 0
	}
	return cost
}
