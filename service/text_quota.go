package service

import (
	"fmt"
	"github.com/QuantumNous/new-api/pkg/money"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type textQuotaSummary struct {
	PromptTokens             int
	CompletionTokens         int
	TotalTokens              int
	CacheTokens              int
	CacheCreationTokens      int
	CacheCreationTokens5m    int
	CacheCreationTokens1h    int
	ImageTokens              int
	AudioTokens              int
	ModelName                string
	TokenName                string
	UseTimeSeconds           int64
	GroupRatio               float64
	ModelPrice               float64
	Quota                    money.USD
	IsClaudeUsageSemantic    bool
	UsageSemantic            string
	WebSearchPrice           float64
	WebSearchCallCount       int
	StandaloneSearch         bool
	ManagedToolUsage         bool
	ClaudeWebSearchPrice     float64
	ClaudeWebSearchCallCount int
	FileSearchPrice          float64
	FileSearchCallCount      int
	ImageGenerationCallPrice float64
	ToolSurchargeItems       []ToolSurchargeItem
	ToolCallSurchargeQuota   decimal.Decimal
}

type ToolSurchargeItem struct {
	Name  string  `json:"name"`
	Count int     `json:"count"`
	Price float64 `json:"price"`
}

func (s *textQuotaSummary) hasBillableUsage() bool {
	return s.StandaloneSearch || s.TotalTokens > 0 || !s.ToolCallSurchargeQuota.IsZero() || s.ManagedToolUsage
}

func calculateCustomToolCallSurcharge(relayInfo *relaycommon.RelayInfo, summary *textQuotaSummary) decimal.Decimal {
	if relayInfo == nil || relayInfo.ResponsesUsageInfo == nil || summary == nil {
		return decimal.Zero
	}

	items := make([]ToolSurchargeItem, 0)
	for name, tool := range relayInfo.ResponsesUsageInfo.BuiltInTools {
		if tool == nil || tool.CallCount <= 0 {
			continue
		}
		switch name {
		case dto.BuildInToolWebSearchPreview,
			dto.BuildInToolWebSearch,
			dto.BuildInToolFileSearch,
			dto.BuildInToolGoogleSearch,
			dto.BuildInToolImageGeneration:
			continue
		}
		price := operation_setting.GetToolPriceForModel(name, summary.ModelName)
		if price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
			continue
		}
		items = append(items, ToolSurchargeItem{Name: name, Count: tool.CallCount, Price: price})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	summary.ToolSurchargeItems = items

	surcharge := decimal.Zero
	for _, item := range items {
		surcharge = surcharge.Add(decimal.NewFromFloat(item.Price).
			Mul(decimal.NewFromInt(int64(item.Count))).
			Div(decimal.NewFromInt(1000)).
			Mul(decimal.NewFromFloat(summary.GroupRatio)))
	}
	return surcharge
}

func cacheWriteTokensTotal(summary textQuotaSummary) int {
	if summary.CacheCreationTokens5m > 0 || summary.CacheCreationTokens1h > 0 {
		splitCacheWriteTokens := summary.CacheCreationTokens5m + summary.CacheCreationTokens1h
		if summary.CacheCreationTokens > splitCacheWriteTokens {
			return summary.CacheCreationTokens
		}
		return splitCacheWriteTokens
	}
	return summary.CacheCreationTokens
}

func totalInputTokensForLog(summary textQuotaSummary, usage *dto.Usage) int {
	if usage != nil && usage.UsageSource == "anthropic" && usage.InputTokens > 0 {
		return usage.InputTokens
	}
	if summary.IsClaudeUsageSemantic {
		totalInput := summary.PromptTokens + summary.CacheTokens + cacheWriteTokensTotal(summary)
		if totalInput > 0 {
			return totalInput
		}
	}
	return summary.PromptTokens
}

func calculateTieredToolSurchargeQuota(summary textQuotaSummary) money.USD {
	dGroupRatio := decimal.NewFromFloat(summary.GroupRatio)
	surcharge := decimal.Zero

	if summary.WebSearchCallCount > 0 {
		surcharge = surcharge.Add(decimal.NewFromFloat(summary.WebSearchPrice).
			Mul(decimal.NewFromInt(int64(summary.WebSearchCallCount))).
			Div(decimal.NewFromInt(1000)).
			Mul(dGroupRatio))
	}
	if summary.ClaudeWebSearchCallCount > 0 {
		surcharge = surcharge.Add(decimal.NewFromFloat(summary.ClaudeWebSearchPrice).
			Div(decimal.NewFromInt(1000)).
			Mul(dGroupRatio).
			Mul(decimal.NewFromInt(int64(summary.ClaudeWebSearchCallCount))))
	}
	if summary.FileSearchCallCount > 0 {
		surcharge = surcharge.Add(decimal.NewFromFloat(summary.FileSearchPrice).
			Mul(decimal.NewFromInt(int64(summary.FileSearchCallCount))).
			Div(decimal.NewFromInt(1000)).
			Mul(dGroupRatio))
	}
	if summary.ImageGenerationCallPrice > 0 {
		surcharge = surcharge.Add(decimal.NewFromFloat(summary.ImageGenerationCallPrice).
			Mul(dGroupRatio))
	}
	surcharge = surcharge.Add(summary.ToolCallSurchargeQuota)

	return money.Round(surcharge)
}

func applyTieredTextQuota(relayInfo *relaycommon.RelayInfo, summary *textQuotaSummary, usage *dto.Usage) *billingexpr.TieredResult {
	if relayInfo == nil || relayInfo.TieredBillingSnapshot == nil || summary == nil {
		return nil
	}
	if usage == nil {
		usage = &dto.Usage{
			PromptTokens:     relayInfo.GetEstimatePromptTokens(),
			CompletionTokens: 0,
			TotalTokens:      relayInfo.GetEstimatePromptTokens(),
		}
	}

	usedVars := billingexpr.UsedVars(relayInfo.TieredBillingSnapshot.ExprString)
	params := BuildTieredTokenParams(usage, summary.IsClaudeUsageSemantic, usedVars)
	if usedVars["ai"] && relayInfo.IsAstraModel() {
		// A cached prefix may itself contain audio. Don't price those tokens
		// twice if the expression also has a separate cache-read rate.
		available := params.Len
		if usedVars["cr"] {
			available -= params.CR
		}
		params.AI = min(params.AI, max(0, available))
	}
	ok, tieredQuota, tieredResult := TryTieredSettle(relayInfo, params)
	if !ok {
		return nil
	}

	if tieredResult != nil {
		tieredResult.ActualQuotaBeforeGroup *= relayInfo.GetServiceTierBillingMultiplier()
		tieredResult.ActualQuotaAfterGroup = billingexpr.QuotaRound(
			tieredResult.ActualQuotaBeforeGroup * relayInfo.TieredBillingSnapshot.GroupRatio,
		)
		tieredQuota = tieredResult.ActualQuotaAfterGroup
	}
	summary.Quota = tieredQuota + calculateTieredToolSurchargeQuota(*summary)
	return tieredResult
}

func isLegacyClaudeDerivedOpenAIUsage(relayInfo *relaycommon.RelayInfo, usage *dto.Usage) bool {
	if relayInfo == nil || usage == nil {
		return false
	}
	if relayInfo.GetFinalRequestRelayFormat() == types.RelayFormatClaude {
		return false
	}
	if usage.UsageSource != "" || usage.UsageSemantic != "" {
		return false
	}
	return usage.ClaudeCacheCreation5mTokens > 0 || usage.ClaudeCacheCreation1hTokens > 0
}

func calculateTextQuotaSummary(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, usage *dto.Usage) textQuotaSummary {
	summary := textQuotaSummary{
		ModelName:      relayInfo.OriginModelName,
		TokenName:      ctx.GetString("token_name"),
		UseTimeSeconds: time.Now().Unix() - relayInfo.StartTime.Unix(),
		GroupRatio:     relayInfo.PriceData.GroupRatioInfo.GroupRatio,
		ModelPrice:     relayInfo.PriceData.ModelPrice,
		UsageSemantic:  usageSemanticFromUsage(relayInfo, usage),
	}
	summary.IsClaudeUsageSemantic = summary.UsageSemantic == "anthropic"
	if relayInfo.RelayFormat == types.RelayFormatOpenAIAlphaSearch {
		// Successful standalone searches have no model token usage.
		summary.StandaloneSearch = true
		summary.WebSearchCallCount = 1
		summary.WebSearchPrice = relayInfo.PriceData.WebSearchPrice
		summary.Quota = relayInfo.PriceData.AlphaSearchQuota()
		return summary
	}

	if usage == nil {
		usage = &dto.Usage{
			PromptTokens:     relayInfo.GetEstimatePromptTokens(),
			CompletionTokens: 0,
			TotalTokens:      relayInfo.GetEstimatePromptTokens(),
		}
	}

	summary.PromptTokens = usage.PromptTokens
	summary.CompletionTokens = usage.CompletionTokens
	summary.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	summary.CacheTokens = usage.PromptTokensDetails.CachedTokens
	summary.CacheCreationTokens = usage.PromptTokensDetails.CachedCreationTokens
	summary.CacheCreationTokens5m = usage.ClaudeCacheCreation5mTokens
	summary.CacheCreationTokens1h = usage.ClaudeCacheCreation1hTokens
	summary.ImageTokens = usage.PromptTokensDetails.ImageTokens
	summary.AudioTokens = usage.PromptTokensDetails.AudioTokens
	legacyClaudeDerived := isLegacyClaudeDerivedOpenAIUsage(relayInfo, usage)
	isOpenRouterClaudeBilling := relayInfo.ChannelMeta != nil &&
		relayInfo.ChannelType == constant.ChannelTypeOpenRouter &&
		summary.IsClaudeUsageSemantic

	if isOpenRouterClaudeBilling {
		summary.PromptTokens -= summary.CacheTokens
		if summary.CacheCreationTokens == 0 && !relayInfo.PriceData.UsePrice && ratio_setting.IsDefaultTokenPrice(summary.ModelName, relayInfo.PriceData.TokenPrices) {
			maybeCacheCreationTokens := CalcOpenRouterCacheCreateTokens(*usage, relayInfo.PriceData)
			if maybeCacheCreationTokens >= 0 && summary.PromptTokens >= maybeCacheCreationTokens {
				summary.CacheCreationTokens = maybeCacheCreationTokens
			}
		}
		summary.PromptTokens -= summary.CacheCreationTokens
	}

	dGroupRatio := decimal.NewFromFloat(summary.GroupRatio)
	summary.ToolCallSurchargeQuota = calculateCustomToolCallSurcharge(relayInfo, &summary)

	var dWebSearchQuota decimal.Decimal
	if relayInfo.ResponsesUsageInfo != nil {
		tools := relayInfo.ResponsesUsageInfo.BuiltInTools
		webSearchTool := tools[dto.BuildInToolWebSearchPreview]
		if webSearchTool == nil || webSearchTool.CallCount == 0 {
			webSearchTool = tools[dto.BuildInToolWebSearch]
		}
		if webSearchTool != nil && webSearchTool.CallCount > 0 {
			summary.WebSearchCallCount = webSearchTool.CallCount
			summary.WebSearchPrice = operation_setting.GetWebSearchPricePerThousand(summary.ModelName, webSearchTool.SearchContextSize)
			dWebSearchQuota = decimal.NewFromFloat(summary.WebSearchPrice).
				Mul(decimal.NewFromInt(int64(webSearchTool.CallCount))).
				Div(decimal.NewFromInt(1000)).Mul(dGroupRatio)
		}
	} else if strings.HasSuffix(summary.ModelName, "search-preview") {
		searchContextSize := ctx.GetString("chat_completion_web_search_context_size")
		if searchContextSize == "" {
			searchContextSize = "medium"
		}
		summary.WebSearchCallCount = 1
		summary.WebSearchPrice = operation_setting.GetWebSearchPricePerThousand(summary.ModelName, searchContextSize)
		dWebSearchQuota = decimal.NewFromFloat(summary.WebSearchPrice).
			Div(decimal.NewFromInt(1000)).Mul(dGroupRatio)
	}
	if ctx.GetBool("gemini_google_search_call") {
		summary.WebSearchCallCount = 1
		summary.WebSearchPrice = operation_setting.GetGeminiGoogleSearchPricePerThousand()
		dWebSearchQuota = decimal.NewFromFloat(summary.WebSearchPrice).
			Div(decimal.NewFromInt(1000)).Mul(dGroupRatio)
	}

	var dClaudeWebSearchQuota decimal.Decimal
	summary.ClaudeWebSearchCallCount = ctx.GetInt("claude_web_search_requests")
	if summary.ClaudeWebSearchCallCount > 0 {
		summary.ClaudeWebSearchPrice = operation_setting.GetClaudeWebSearchPricePerThousand()
		dClaudeWebSearchQuota = decimal.NewFromFloat(summary.ClaudeWebSearchPrice).
			Div(decimal.NewFromInt(1000)).Mul(dGroupRatio).
			Mul(decimal.NewFromInt(int64(summary.ClaudeWebSearchCallCount)))
	}

	var dFileSearchQuota decimal.Decimal
	if relayInfo.ResponsesUsageInfo != nil {
		if fileSearchTool, exists := relayInfo.ResponsesUsageInfo.BuiltInTools[dto.BuildInToolFileSearch]; exists && fileSearchTool.CallCount > 0 {
			summary.FileSearchCallCount = fileSearchTool.CallCount
			summary.FileSearchPrice = operation_setting.GetFileSearchPricePerThousand()
			dFileSearchQuota = decimal.NewFromFloat(summary.FileSearchPrice).
				Mul(decimal.NewFromInt(int64(fileSearchTool.CallCount))).
				Div(decimal.NewFromInt(1000)).Mul(dGroupRatio)
		}
	}

	var dImageGenerationCallQuota decimal.Decimal
	if relayInfo.ChannelMeta != nil && relayInfo.OpenAIAccountID > 0 {
		for _, image := range relayInfo.CodexImages {
			price := operation_setting.GetGPTImage1PriceOnceCall(image.Quality, image.Size)
			dImageGenerationCallQuota = dImageGenerationCallQuota.Add(decimal.NewFromFloat(price))
		}
		summary.ImageGenerationCallPrice = dImageGenerationCallQuota.InexactFloat64()
		dImageGenerationCallQuota = dImageGenerationCallQuota.Mul(dGroupRatio)
	} else if ctx.GetBool("image_generation_call") {
		summary.ImageGenerationCallPrice = operation_setting.GetGPTImage1PriceOnceCall(ctx.GetString("image_generation_call_quality"), ctx.GetString("image_generation_call_size"))
		dImageGenerationCallQuota = decimal.NewFromFloat(summary.ImageGenerationCallPrice).Mul(dGroupRatio)
	}

	amount := decimal.Zero
	if relayInfo.PriceData.UsePrice {
		amount = decimal.NewFromFloat(summary.ModelPrice)
	} else if relayInfo.TieredBillingSnapshot == nil && relayInfo.PriceData.TokenPrices != nil {
		prices := *relayInfo.PriceData.TokenPrices
		write := cacheWriteTokensTotal(summary)
		base := summary.PromptTokens
		if !summary.IsClaudeUsageSemantic && !legacyClaudeDerived {
			base -= summary.CacheTokens + write
		}
		base = max(0, base-summary.ImageTokens)
		audio := min(base, summary.AudioTokens)
		outputAudio := min(usage.CompletionTokenDetails.AudioTokens, summary.CompletionTokens)
		amount = prices.CostUSD(types.TokenUsage{
			Input: base - audio, Output: summary.CompletionTokens - outputAudio,
			CacheRead: summary.CacheTokens, CacheWrite: write - summary.CacheCreationTokens1h, CacheWrite1h: summary.CacheCreationTokens1h,
			Image: summary.ImageTokens, AudioInput: audio, AudioOutput: outputAudio,
		})
	}
	amount = amount.Mul(dGroupRatio).Mul(decimal.NewFromFloat(relayInfo.GetServiceTierBillingMultiplier()))
	amount = amount.Add(dWebSearchQuota).Add(dClaudeWebSearchQuota).Add(dFileSearchQuota).Add(dImageGenerationCallQuota)
	for _, multiplier := range relayInfo.PriceData.OtherRatios {
		amount = amount.Mul(decimal.NewFromFloat(multiplier))
	}
	summary.Quota = money.Round(amount.Add(summary.ToolCallSurchargeQuota))

	if relayInfo.ChannelMeta != nil && relayInfo.OpenAIAccountID > 0 {
		// Completed hosted calls can be the only billable product of the round.
		summary.ManagedToolUsage = summary.ImageGenerationCallPrice > 0 ||
			(summary.WebSearchCallCount > 0 && summary.WebSearchPrice > 0 && relayInfo.ResponsesUsageInfo != nil) ||
			(summary.FileSearchCallCount > 0 && summary.FileSearchPrice > 0)
	}
	if !summary.hasBillableUsage() {
		summary.Quota = 0
	}

	return summary
}

func usageSemanticFromUsage(relayInfo *relaycommon.RelayInfo, usage *dto.Usage) string {
	if usage != nil && usage.UsageSemantic != "" {
		return usage.UsageSemantic
	}
	if relayInfo != nil && relayInfo.GetFinalRequestRelayFormat() == types.RelayFormatClaude {
		return "anthropic"
	}
	return "openai"
}

// ChannelTestCost quotes the same usage as relay settlement, without charging
// the tester or writing a second log. Some providers return only a total.
func ChannelTestCost(ctx *gin.Context, info *relaycommon.RelayInfo, usage *dto.Usage) money.USD {
	if usage == nil {
		return 0
	}
	if info.PriceData.UsePrice && usage.PromptTokens+usage.CompletionTokens == 0 && usage.TotalTokens > 0 {
		normalized := *usage
		normalized.PromptTokens = usage.TotalTokens
		usage = &normalized
	}
	summary := calculateTextQuotaSummary(ctx, info, usage)
	applyTieredTextQuota(info, &summary, usage)
	return summary.Quota
}

func PostTextConsumeQuota(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, usage *dto.Usage, extraContent []string) {
	// A total without a breakdown is still metered. Attribute unknown tokens
	// to input, without changing the usage returned to the caller.
	totalOnly := relayInfo.ChannelMeta != nil && relayInfo.OpenAIAccountID > 0 && usage != nil && usage.TotalTokens > 0 && usage.PromptTokens == 0 && usage.CompletionTokens == 0
	if totalOnly {
		adjusted := *usage
		adjusted.InputTokens, adjusted.PromptTokens = usage.TotalTokens, usage.TotalTokens
		usage = &adjusted
		extraContent = append(extraContent, "上游仅返回总用量，按输入费率结算")
	}
	originUsage := usage
	if usage == nil {
		extraContent = append(extraContent, "上游无计费信息")
	}
	if originUsage != nil {
		ObserveChannelAffinityUsageCacheByRelayFormat(ctx, usage, relayInfo.GetFinalRequestRelayFormat())
	}

	adminRejectReason := common.GetContextKeyString(ctx, constant.ContextKeyAdminRejectReason)
	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)
	tieredResult := applyTieredTextQuota(relayInfo, &summary, usage)

	if summary.WebSearchCallCount > 0 {
		extraContent = append(extraContent, fmt.Sprintf("Web Search 调用 %d 次，调用花费 %s", summary.WebSearchCallCount, decimal.NewFromFloat(summary.WebSearchPrice).Mul(decimal.NewFromInt(int64(summary.WebSearchCallCount))).Div(decimal.NewFromInt(1000)).Mul(decimal.NewFromFloat(summary.GroupRatio)).String()))
	}
	if summary.ClaudeWebSearchCallCount > 0 {
		extraContent = append(extraContent, fmt.Sprintf("Claude Web Search 调用 %d 次，调用花费 %s", summary.ClaudeWebSearchCallCount, decimal.NewFromFloat(summary.ClaudeWebSearchPrice).Div(decimal.NewFromInt(1000)).Mul(decimal.NewFromFloat(summary.GroupRatio)).Mul(decimal.NewFromInt(int64(summary.ClaudeWebSearchCallCount))).String()))
	}
	if summary.FileSearchCallCount > 0 {
		extraContent = append(extraContent, fmt.Sprintf("File Search 调用 %d 次，调用花费 %s", summary.FileSearchCallCount, decimal.NewFromFloat(summary.FileSearchPrice).Mul(decimal.NewFromInt(int64(summary.FileSearchCallCount))).Div(decimal.NewFromInt(1000)).Mul(decimal.NewFromFloat(summary.GroupRatio)).String()))
	}
	if summary.ImageGenerationCallPrice > 0 {
		extraContent = append(extraContent, fmt.Sprintf("Image Generation Call 花费 %s", decimal.NewFromFloat(summary.ImageGenerationCallPrice).Mul(decimal.NewFromFloat(summary.GroupRatio)).String()))
	}
	for _, item := range summary.ToolSurchargeItems {
		cost := decimal.NewFromFloat(item.Price).
			Mul(decimal.NewFromInt(int64(item.Count))).
			Div(decimal.NewFromInt(1000)).
			Mul(decimal.NewFromFloat(summary.GroupRatio))
		extraContent = append(extraContent, fmt.Sprintf("%s 调用 %d 次，调用花费 %s", item.Name, item.Count, cost.String()))
	}

	if !summary.hasBillableUsage() {
		extraContent = append(extraContent, "上游没有返回计费信息，无法扣费（可能是上游超时）")
		logger.LogError(ctx, fmt.Sprintf("total tokens is 0, cannot consume quota, userId %d, channelId %d, tokenId %d, model %s， pre-consumed USD %s", relayInfo.UserId, relayInfo.ChannelId, relayInfo.TokenId, summary.ModelName, relayInfo.FinalPreConsumedQuota))
	} else {
		summary.Quota += relayInfo.TrafficFeeQuota()

	}

	if err := SettleBilling(ctx, relayInfo, summary.Quota); err != nil {
		logger.LogError(ctx, "error settling billing: "+err.Error())
	} else if summary.hasBillableUsage() {
		model.UpdateUserUsedQuotaAndRequestCount(relayInfo.UserId, summary.Quota)
		model.UpdateChannelUsedQuota(relayInfo.ChannelId, summary.Quota)
	}

	logModel := summary.ModelName
	if strings.HasPrefix(logModel, "gpt-4-gizmo") {
		logModel = "gpt-4-gizmo-*"
		extraContent = append(extraContent, fmt.Sprintf("模型 %s", summary.ModelName))
	}
	if strings.HasPrefix(logModel, "gpt-4o-gizmo") {
		logModel = "gpt-4o-gizmo-*"
		extraContent = append(extraContent, fmt.Sprintf("模型 %s", summary.ModelName))
	}

	logContent := strings.Join(extraContent, ", ")
	logPromptTokens := totalInputTokensForLog(summary, usage)
	logTokenUsed := logPromptTokens + summary.CompletionTokens
	other := GenerateTextOtherInfo(ctx, relayInfo, summary.CacheTokens)
	if summary.IsClaudeUsageSemantic {
		other["claude"] = true
		other["usage_semantic"] = "anthropic"
	}
	if totalOnly {
		other["codex_total_only"] = true
	}
	if summary.hasBillableUsage() && relayInfo.TrafficFee != nil {
		other["traffic_fee"] = relayInfo.TrafficFee
	}
	if adminRejectReason != "" {
		other["reject_reason"] = adminRejectReason
	}
	if tieredResult != nil {
		other["tiered_actual_quota_before_group"] = tieredResult.ActualQuotaBeforeGroup
		other["tiered_actual_quota_after_group"] = tieredResult.ActualQuotaAfterGroup
		other["tiered_crossed_tier"] = tieredResult.CrossedTier
		if tieredResult.MatchedTier != "" {
			other["matched_tier"] = tieredResult.MatchedTier
		}
	}
	if summary.ImageTokens != 0 {
		other["image"] = true
		other["image_output"] = summary.ImageTokens
	}
	if summary.WebSearchCallCount > 0 {
		other["web_search"] = true
		other["web_search_call_count"] = summary.WebSearchCallCount
		other["web_search_price"] = summary.WebSearchPrice
	} else if summary.ClaudeWebSearchCallCount > 0 {
		other["web_search"] = true
		other["web_search_call_count"] = summary.ClaudeWebSearchCallCount
		other["web_search_price"] = summary.ClaudeWebSearchPrice
	}
	if summary.FileSearchCallCount > 0 {
		other["file_search"] = true
		other["file_search_call_count"] = summary.FileSearchCallCount
		other["file_search_price"] = summary.FileSearchPrice
	}
	if usage != nil && (summary.AudioTokens > 0 || usage.CompletionTokenDetails.AudioTokens > 0) {
		other["audio"] = true
		other["audio_input"] = summary.AudioTokens
		other["audio_input_token_count"] = summary.AudioTokens
		other["audio_output"] = usage.CompletionTokenDetails.AudioTokens
		other["text_input"] = usage.PromptTokensDetails.TextTokens
		other["text_output"] = usage.CompletionTokenDetails.TextTokens

	}
	if summary.ImageGenerationCallPrice > 0 {
		other["image_generation_call"] = true
		other["image_generation_call_price"] = summary.ImageGenerationCallPrice
		if relayInfo.ChannelMeta != nil && len(relayInfo.CodexImages) > 0 {
			other["image_generation_call_count"] = len(relayInfo.CodexImages)
		}
	}
	if len(summary.ToolSurchargeItems) > 0 {
		other["tool_surcharges"] = summary.ToolSurchargeItems
	}
	if summary.CacheCreationTokens > 0 {
		other["cache_creation_tokens"] = summary.CacheCreationTokens
	}
	if summary.CacheCreationTokens5m > 0 {
		other["cache_creation_tokens_5m"] = summary.CacheCreationTokens5m
	}
	if summary.CacheCreationTokens1h > 0 {
		other["cache_creation_tokens_1h"] = summary.CacheCreationTokens1h
	}
	cacheWriteTokens := cacheWriteTokensTotal(summary)
	if cacheWriteTokens > 0 {
		// cache_write_tokens: normalized cache creation total for UI display.
		// If split 5m/1h values are present, this is their sum; otherwise it falls back
		// to cache_creation_tokens.
		other["cache_write_tokens"] = cacheWriteTokens
	}
	if logPromptTokens > summary.PromptTokens {
		// input_tokens_total: explicit normalized total input used by the usage log UI.
		other["input_tokens_total"] = logPromptTokens
	}

	model.RecordConsumeLog(ctx, relayInfo.UserId, model.RecordConsumeLogParams{
		DividendQuota:       relayInfo.DividendCharged,
		ChannelId:           relayInfo.ChannelId,
		PromptTokens:        logPromptTokens,
		CompletionTokens:    summary.CompletionTokens,
		CacheTokens:         summary.CacheTokens,
		CacheCreationTokens: summary.CacheCreationTokens,
		ModelName:           logModel,
		TokenName:           summary.TokenName,
		Quota:               summary.Quota,
		Content:             logContent,
		TokenId:             relayInfo.TokenId,
		UseTimeSeconds:      int(summary.UseTimeSeconds),
		IsStream:            relayInfo.IsStream,
		Group:               relayInfo.UsingGroup,
		Other:               other,
		RelayInfo:           relayInfo,
		TokenUsed:           logTokenUsed,
	})
}
