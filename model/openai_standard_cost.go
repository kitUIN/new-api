package model

import (
	"encoding/base64"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/internal/pricing"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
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
	MatchedTier     string             `json:"matched_tier"`
	ExprB64         string             `json:"expr_b64"`
	BillingGroup    string             `json:"billing_group"`
	ServiceTier     float64            `json:"service_tier_multiplier"`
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

func (log *Log) openAIWindowCosts() (cost, surcharge money.USD) {
	var p openAIPriceSnapshot
	if log.Other != "" && common.UnmarshalJsonStr(log.Other, &p) != nil {
		return 0, 0
	}
	cost = p.standardCost(log)
	if cost > 0 && p.MatchedTier == "long_context" && p.TieredCost != nil {
		surcharge = p.contextSurcharge(log)
	}
	return cost, surcharge
}

func (p openAIPriceSnapshot) standardCost(log *Log) money.USD {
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

// Reprice only the model tokens. Tools and service-tier pricing are independent
// of the context tier. Never guess a multiplier or apply today's prices to an
// older window if the frozen expression cannot reproduce its recorded charge.
func (p openAIPriceSnapshot) contextSurcharge(log *Log) money.USD {
	raw, err := base64.StdEncoding.DecodeString(p.ExprB64)
	if err != nil || len(raw) == 0 {
		return 0
	}
	expr := string(raw)
	vars := billingexpr.UsedVars(expr)
	if !vars["len"] {
		return 0
	}
	params := billingexpr.TokenParams{
		P: float64(log.PromptTokens), C: float64(log.CompletionTokens), Len: float64(log.PromptTokens),
		CR: float64(max(log.CacheTokens, p.CacheRead)), CC: float64(max(log.CacheCreationTokens, p.CacheWrite)),
		CC1h: float64(p.WriteHour), Img: float64(p.Image), AI: float64(p.AudioInput), AO: float64(p.AudioOutput),
	}
	// OpenAI prompt/completion counts already include separately priced tokens.
	if vars["cr"] {
		params.P -= params.CR
	}
	if vars["cc1h"] {
		params.CC -= params.CC1h
		params.P -= params.CC1h
	}
	if vars["cc"] {
		params.P -= params.CC
	}
	if vars["img"] {
		params.P -= params.Img
	}
	if vars["ai"] {
		params.AI = min(params.AI, max(0, params.P))
		params.P -= params.AI
	}
	if vars["ao"] {
		params.C -= params.AO
	}
	request := billingexpr.RequestInput{Group: p.BillingGroup}
	long, trace, err := billingexpr.RunExprWithRequest(expr, params, request)
	if err != nil || trace.MatchedTier != "long_context" || long <= 0 {
		return 0
	}
	multiplier := decimal.NewFromFloat(max(1, p.ServiceTier))
	charged, err := money.FromDecimal(decimal.NewFromFloat(long).Shift(-6).Mul(multiplier))
	if err != nil {
		return 0
	}
	recorded, err := money.FromDecimal(decimal.NewFromFloat(*p.TieredCost))
	if err != nil || recorded != charged {
		return 0
	}
	// Only the tier selector changes. All billable token counts stay intact.
	params.Len = 0
	regular, trace, err := billingexpr.RunExprWithRequest(expr, params, request)
	if err != nil || (trace.MatchedTier != "standard" && trace.MatchedTier != "base") {
		return 0
	}
	base, err := money.FromDecimal(decimal.NewFromFloat(regular).Shift(-6).Mul(multiplier))
	if err != nil {
		return 0
	}
	return max(0, charged-base)
}
