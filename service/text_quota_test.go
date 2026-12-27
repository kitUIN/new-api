package service

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCalculateTextQuotaSummaryUnifiedForClaudeSemantic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	usage := &dto.Usage{
		PromptTokens:     1000,
		CompletionTokens: 200,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         100,
			CachedCreationTokens: 50,
		},
		ClaudeCacheCreation5mTokens: 10,
		ClaudeCacheCreation1hTokens: 20,
	}

	priceData := types.PriceData{
		TokenPrices: &types.TokenPrices{Input: 2, Output: 4, CacheRead: common.GetPointer(float64(0.2)), CacheWrite: common.GetPointer(float64(2.5)), CacheWrite1h: common.GetPointer(float64(4))},
		GroupRatioInfo: types.GroupRatioInfo{
			GroupRatio: 1,
		},
	}

	chatRelayInfo := &relaycommon.RelayInfo{
		RelayFormat:             types.RelayFormatOpenAI,
		FinalRequestRelayFormat: types.RelayFormatClaude,
		OriginModelName:         "claude-3-7-sonnet",
		PriceData:               priceData,
		StartTime:               time.Now(),
	}
	messageRelayInfo := &relaycommon.RelayInfo{
		RelayFormat:             types.RelayFormatClaude,
		FinalRequestRelayFormat: types.RelayFormatClaude,
		OriginModelName:         "claude-3-7-sonnet",
		PriceData:               priceData,
		StartTime:               time.Now(),
	}

	chatSummary := calculateTextQuotaSummary(ctx, chatRelayInfo, usage)
	messageSummary := calculateTextQuotaSummary(ctx, messageRelayInfo, usage)

	require.EqualValues(t, messageSummary.Quota, chatSummary.Quota)
	require.Equal(t, messageSummary.CacheCreationTokens5m, chatSummary.CacheCreationTokens5m)
	require.Equal(t, messageSummary.CacheCreationTokens1h, chatSummary.CacheCreationTokens1h)
	require.True(t, chatSummary.IsClaudeUsageSemantic)
	require.Equal(t, "0.002975", chatSummary.Quota.String())
}

func TestCalculateTextQuotaSummaryUsesSplitClaudeCacheWritePrices(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		RelayFormat:             types.RelayFormatOpenAI,
		FinalRequestRelayFormat: types.RelayFormatClaude,
		OriginModelName:         "claude-3-7-sonnet",
		PriceData: types.PriceData{
			TokenPrices: &types.TokenPrices{Input: 2, Output: 2, CacheRead: common.GetPointer(float64(0)), CacheWrite: common.GetPointer(float64(2)), CacheWrite1h: common.GetPointer(float64(6))},
			GroupRatioInfo: types.GroupRatioInfo{
				GroupRatio: 1,
			},
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     100,
		CompletionTokens: 0,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedCreationTokens: 10,
		},
		ClaudeCacheCreation5mTokens: 2,
		ClaudeCacheCreation1hTokens: 3,
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	// 100 at $2/M, 7 short writes at $2/M and 3 long writes at $6/M.
	require.Equal(t, "0.000232", summary.Quota.String())
}

func TestCalculateTextQuotaSummaryUsesAnthropicUsageSemanticFromUpstreamUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		RelayFormat:     types.RelayFormatOpenAI,
		OriginModelName: "claude-3-7-sonnet",
		PriceData: types.PriceData{
			TokenPrices: &types.TokenPrices{Input: 2, Output: 4, CacheRead: common.GetPointer(float64(0.2)), CacheWrite: common.GetPointer(float64(2.5)), CacheWrite1h: common.GetPointer(float64(4))},
			GroupRatioInfo: types.GroupRatioInfo{
				GroupRatio: 1,
			},
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     1000,
		CompletionTokens: 200,
		UsageSemantic:    "anthropic",
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         100,
			CachedCreationTokens: 50,
		},
		ClaudeCacheCreation5mTokens: 10,
		ClaudeCacheCreation1hTokens: 20,
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	require.True(t, summary.IsClaudeUsageSemantic)
	require.Equal(t, "anthropic", summary.UsageSemantic)
	require.Equal(t, "0.002975", summary.Quota.String())
}

func TestCacheWriteTokensTotal(t *testing.T) {
	t.Run("split cache creation", func(t *testing.T) {
		summary := textQuotaSummary{
			CacheCreationTokens:   50,
			CacheCreationTokens5m: 10,
			CacheCreationTokens1h: 20,
		}
		require.Equal(t, 50, cacheWriteTokensTotal(summary))
	})

	t.Run("legacy cache creation", func(t *testing.T) {
		summary := textQuotaSummary{CacheCreationTokens: 50}
		require.Equal(t, 50, cacheWriteTokensTotal(summary))
	})

	t.Run("split cache creation without aggregate remainder", func(t *testing.T) {
		summary := textQuotaSummary{
			CacheCreationTokens5m: 10,
			CacheCreationTokens1h: 20,
		}
		require.Equal(t, 30, cacheWriteTokensTotal(summary))
	})
}

func TestCalculateTextQuotaSummaryHandlesLegacyClaudeDerivedOpenAIUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		RelayFormat:     types.RelayFormatOpenAI,
		OriginModelName: "claude-3-7-sonnet",
		PriceData: types.PriceData{
			TokenPrices:    &types.TokenPrices{Input: 2, Output: 10, CacheRead: common.GetPointer(float64(0.2)), CacheWrite: common.GetPointer(float64(2.5)), CacheWrite1h: common.GetPointer(float64(4))},
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     62,
		CompletionTokens: 95,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 3544,
		},
		ClaudeCacheCreation5mTokens: 586,
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	// 62 + 3544*0.1 + 586*1.25 + 95*5 = 1624.9 => 1624
	require.Equal(t, "0.0032478", summary.Quota.String())
}

func TestCalculateTextQuotaSummarySeparatesOpenRouterCacheReadFromPromptBilling(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		OriginModelName: "openai/gpt-4.1",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeOpenRouter,
		},
		PriceData: types.PriceData{
			TokenPrices:    &types.TokenPrices{Input: 2, Output: 2, CacheRead: common.GetPointer(float64(0.2)), CacheWrite: common.GetPointer(float64(2.5))},
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     2604,
		CompletionTokens: 383,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 2432,
		},
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	// OpenRouter OpenAI-format display keeps prompt_tokens as total input,
	// but billing still separates normal input from cache read tokens.
	// quota = (2604 - 2432) + 2432*0.1 + 383 = 798.2 => 798
	require.Equal(t, 2604, summary.PromptTokens)
	require.Equal(t, "0.0015964", summary.Quota.String())
}

func TestCalculateTextQuotaSummarySeparatesOpenRouterCacheCreationFromPromptBilling(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		OriginModelName: "openai/gpt-4.1",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeOpenRouter,
		},
		PriceData: types.PriceData{
			TokenPrices:    &types.TokenPrices{Input: 2, Output: 2, CacheWrite: common.GetPointer(float64(2.5))},
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     2604,
		CompletionTokens: 383,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedCreationTokens: 100,
		},
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	// prompt_tokens is still logged as total input, but cache creation is billed separately.
	// quota = (2604 - 100) + 100*1.25 + 383 = 3012
	require.Equal(t, 2604, summary.PromptTokens)
	require.Equal(t, "0.006024", summary.Quota.String())
}

func TestCalculateTextQuotaSummaryKeepsPrePRClaudeOpenRouterBilling(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	relayInfo := &relaycommon.RelayInfo{
		FinalRequestRelayFormat: types.RelayFormatClaude,
		OriginModelName:         "anthropic/claude-3.7-sonnet",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeOpenRouter,
		},
		PriceData: types.PriceData{
			TokenPrices:    &types.TokenPrices{Input: 2, Output: 2, CacheRead: common.GetPointer(float64(0.2)), CacheWrite: common.GetPointer(float64(2.5))},
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}

	usage := &dto.Usage{
		PromptTokens:     2604,
		CompletionTokens: 383,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 2432,
		},
	}

	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	// Pre-PR PostClaudeConsumeQuota behavior for OpenRouter:
	// prompt = 2604 - 2432 = 172
	// quota = 172 + 2432*0.1 + 383 = 798.2 => 798
	require.True(t, summary.IsClaudeUsageSemantic)
	require.Equal(t, 172, summary.PromptTokens)
	require.Equal(t, "0.0015964", summary.Quota.String())
}

func TestTotalInputTokensForLogUsesClaudePromptPlusCache(t *testing.T) {
	summary := textQuotaSummary{
		PromptTokens:          2,
		CacheTokens:           31001,
		CacheCreationTokens:   1207,
		IsClaudeUsageSemantic: true,
	}

	got := totalInputTokensForLog(summary, &dto.Usage{UsageSemantic: "anthropic"})

	require.Equal(t, 32210, got)
}

func TestTotalInputTokensForLogPrefersAnthropicNormalizedInputTokens(t *testing.T) {
	summary := textQuotaSummary{
		PromptTokens:          2,
		CacheTokens:           31001,
		CacheCreationTokens:   1207,
		IsClaudeUsageSemantic: true,
	}
	usage := &dto.Usage{
		InputTokens:   32210,
		UsageSource:   "anthropic",
		UsageSemantic: "openai",
	}

	got := totalInputTokensForLog(summary, usage)

	require.Equal(t, 32210, got)
}

func TestTotalInputTokensForLogDoesNotReuseNonAnthropicInputTokens(t *testing.T) {
	summary := textQuotaSummary{
		PromptTokens:          50,
		CacheTokens:           10,
		CacheCreationTokens:   5,
		IsClaudeUsageSemantic: false,
	}
	usage := &dto.Usage{
		InputTokens: 999,
		UsageSource: "other",
	}

	got := totalInputTokensForLog(summary, usage)

	require.Equal(t, 50, got)
}

func TestCalculateTextQuotaSummaryAppliesOpenAIFastModeMultiplier(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	usage := &dto.Usage{
		PromptTokens:     1000,
		CompletionTokens: 100,
		TotalTokens:      1100,
	}

	newRelayInfo := func(multiplier float64) *relaycommon.RelayInfo {
		return &relaycommon.RelayInfo{
			OriginModelName:              "gpt-4.1",
			ServiceTierBillingMultiplier: multiplier,
			PriceData: types.PriceData{
				TokenPrices:    &types.TokenPrices{Input: 2, Output: 4},
				GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
			},
			StartTime: time.Now(),
		}
	}

	standardSummary := calculateTextQuotaSummary(ctx, newRelayInfo(1), usage)
	fastSummary := calculateTextQuotaSummary(ctx, newRelayInfo(relaycommon.OpenAIFastModeBillingMultiplier), usage)
	ultrafastSummary := calculateTextQuotaSummary(ctx, newRelayInfo(relaycommon.OpenAIUltrafastModeBillingMultiplier), usage)

	require.Equal(t, "0.0024", standardSummary.Quota.String())
	require.Equal(t, standardSummary.Quota*5/2, fastSummary.Quota)
	require.Equal(t, 8*standardSummary.Quota, ultrafastSummary.Quota)
}

func TestCodexResponsesServiceTierSettlement(t *testing.T) {
	const expr = `len <= 272000 ? tier("standard", p * 8 + c * 40 + cr * 0.4) : tier("long_context", p * 16 + c * 80 + cr * 0.8)`
	usage := &dto.Usage{
		PromptTokens:        295589,
		PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 292495},
		CompletionTokens:    224,
	}
	for _, tc := range []struct {
		name, tier string
		allow      bool
		mode       dto.ServiceTierMode
		wantTier   string
		multiplier float64
		wantUSD    string
	}{
		{"priority", "priority", true, "", "fast", 2.5, "0.075355"},
		{"fast", "fast", true, "", "fast", 2.5, "0.075355"},
		{"ultrafast", "ultrafast", true, "", "ultrafast", 8, "0.241136"},
		{"filtered", "priority", false, "", "default", 1, "0.030142"},
		{"absent", "", true, "", "default", 1, "0.030142"},
		{"free fast", "ultrafast", true, dto.ServiceTierFast, "fast", 1, "0.030142"},
		{"free ultrafast", "", false, dto.ServiceTierUltrafast, "ultrafast", 1, "0.030142"},
		{"free priority upgrade", "priority", true, dto.ServiceTierUltrafast, "ultrafast", 1, "0.030142"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest("POST", "/v1/responses", nil)
			common.SetContextKey(ctx, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
			common.SetContextKey(ctx, constant.ContextKeyChannelOpenAIAccountID, 1)
			common.SetContextKey(ctx, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{AllowServiceTier: tc.allow, ServiceTierMode: tc.mode})
			info := relaycommon.GenRelayInfoResponses(ctx, &dto.OpenAIResponsesRequest{ServiceTier: tc.tier})
			info.InitChannelMeta(ctx)
			info.TieredBillingSnapshot = &billingexpr.BillingSnapshot{
				BillingMode: "tiered_expr", ExprString: expr, ExprHash: billingexpr.ExprHashString(expr),
				ExprVersion: billingexpr.ExprVersion(expr), GroupRatio: 0.1,
			}
			summary := textQuotaSummary{GroupRatio: 0.1}
			result := applyTieredTextQuota(info, &summary, usage)
			require.NotNil(t, result)
			require.Equal(t, "long_context", result.MatchedTier)
			require.Equal(t, tc.wantUSD, summary.Quota.String())

			other := map[string]any{}
			appendBillingInfo(info, other)
			require.Equal(t, tc.wantTier, other["service_tier"])
			require.Equal(t, tc.multiplier, other["service_tier_multiplier"])
		})
	}
}

func TestCalculateTextQuotaSummaryResponsesSearchCalls(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	usage := &dto.Usage{PromptTokens: 120, CompletionTokens: 7, TotalTokens: 127}
	for _, name := range []string{dto.BuildInToolWebSearchPreview, dto.BuildInToolWebSearch} {
		info := &relaycommon.RelayInfo{OriginModelName: "gpt-5", PriceData: types.PriceData{TokenPrices: &types.TokenPrices{Input: 2, Output: 2}, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
			ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{BuiltInTools: map[string]*relaycommon.BuildInToolInfo{name: {ToolName: name, SearchContextSize: "medium"}}}}
		noCalls := calculateTextQuotaSummary(ctx, info, usage)
		require.Zero(t, noCalls.WebSearchCallCount)
		items := []dto.ResponsesOutput{{ID: "a", Type: "web_search_call"}, {ID: "b", Type: "web_search_call"}, {ID: "c", Type: "web_search_call", Status: "failed"}}
		info.ObserveResponsesTool(&items[0], common.GetPointer(0))
		info.ObserveResponsesOutput(&dto.OpenAIResponsesResponse{Output: items})
		billed := calculateTextQuotaSummary(ctx, info, usage)
		require.Equal(t, 2, billed.WebSearchCallCount)
		require.Equal(t, billingexpr.QuotaRound(2*operation_setting.GetWebSearchPricePerThousand("gpt-5", "medium")/1000), billed.Quota-noCalls.Quota)
	}
}

func TestCalculateTextQuotaSummaryBillsGeminiGoogleSearch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	usage := &dto.Usage{PromptTokens: 1000, TotalTokens: 1000}
	newRelayInfo := func() *relaycommon.RelayInfo {
		return &relaycommon.RelayInfo{
			OriginModelName: "gemini-2.5-flash",
			PriceData: types.PriceData{
				TokenPrices:    &types.TokenPrices{Input: 2, Output: 2},
				GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
			},
			StartTime: time.Now(),
		}
	}

	withoutSearch := calculateTextQuotaSummary(ctx, newRelayInfo(), usage)
	ctx.Set("gemini_google_search_call", true)
	withSearch := calculateTextQuotaSummary(ctx, newRelayInfo(), usage)

	require.Equal(t, 1, withSearch.WebSearchCallCount)
	require.Equal(t, operation_setting.GetGeminiGoogleSearchPricePerThousand(), withSearch.WebSearchPrice)
	require.Equal(t, billingexpr.QuotaRound(operation_setting.GetGeminiGoogleSearchPricePerThousand()/1000), withSearch.Quota-withoutSearch.Quota)
}

func TestApplyTieredTextQuotaAppliesFastMultiplierOnceBeforeToolSurcharge(t *testing.T) {
	expr := `tier("base", p * 1) * (param("service_tier") == "fast" ? 2 : 1)`
	snapshot := &billingexpr.BillingSnapshot{
		BillingMode:   "tiered_expr",
		ModelName:     "tiered-fast-mode-test-model",
		ExprString:    expr,
		ExprHash:      billingexpr.ExprHashString(expr),
		GroupRatio:    1,
		EstimatedTier: "base",

		ExprVersion: billingexpr.ExprVersion(expr),
	}
	requestInput := &billingexpr.RequestInput{Body: []byte(`{}`)}
	relayInfo := &relaycommon.RelayInfo{
		ServiceTierBillingMultiplier: relaycommon.OpenAIFastModeBillingMultiplier,
		TieredBillingSnapshot:        snapshot,
		BillingRequestInput:          requestInput,
	}
	summary := textQuotaSummary{
		GroupRatio:         1,
		WebSearchPrice:     10,
		WebSearchCallCount: 1,
	}
	usage := &dto.Usage{
		PromptTokens: 1000,
		TotalTokens:  1000,
	}

	subscriptionRatio := 0.462
	group := types.GroupRatioInfo{GroupRatio: 0.22}.WithSubscriptionRatio(&subscriptionRatio)
	relayInfo.PriceData.GroupRatioInfo = group
	snapshot.GroupRatio = group.GroupRatio
	summary.GroupRatio = group.GroupRatio
	result := applyTieredTextQuota(relayInfo, &summary, usage)
	require.NotNil(t, result)

	expectedBeforeGroup := float64(usage.PromptTokens) / 1_000_000 * relaycommon.OpenAIFastModeBillingMultiplier
	expectedTokenQuota := billingexpr.QuotaRound(expectedBeforeGroup * 0.102)
	toolSurcharge := calculateTieredToolSurchargeQuota(summary)
	require.Equal(t, billingexpr.QuotaRound(0.01*0.102), toolSurcharge)
	require.InDelta(t, expectedBeforeGroup, result.ActualQuotaBeforeGroup, 0.000001)
	require.Equal(t, expectedTokenQuota, result.ActualQuotaAfterGroup)
	require.Equal(t, expectedTokenQuota+toolSurcharge, summary.Quota)
}

func TestCalculateTextQuotaSummaryBillsConfiguredCustomToolCalls(t *testing.T) {
	operation_setting.SetToolPriceForTest("priced_lookup", 5)
	t.Cleanup(func() {
		operation_setting.DeleteToolPriceForTest("priced_lookup")
	})

	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	usage := &dto.Usage{PromptTokens: 1000, TotalTokens: 1000}
	newRelayInfo := func(withTool bool) *relaycommon.RelayInfo {
		info := &relaycommon.RelayInfo{
			OriginModelName: "gemini-2.5-flash",
			PriceData: types.PriceData{
				TokenPrices:    &types.TokenPrices{Input: 2, Output: 2},
				GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
			},
			StartTime: time.Now(),
		}
		if withTool {
			info.ResponsesUsageInfo = &relaycommon.ResponsesUsageInfo{BuiltInTools: map[string]*relaycommon.BuildInToolInfo{
				"priced_lookup": {ToolName: "priced_lookup", CallCount: 2},
			}}
		}
		return info
	}

	withoutTool := calculateTextQuotaSummary(ctx, newRelayInfo(false), usage)
	withTool := calculateTextQuotaSummary(ctx, newRelayInfo(true), usage)

	require.Equal(t, 1, len(withTool.ToolSurchargeItems))
	require.Equal(t, "priced_lookup", withTool.ToolSurchargeItems[0].Name)
	require.Equal(t, 2, withTool.ToolSurchargeItems[0].Count)
	expectedSurcharge := billingexpr.QuotaRound(5.0 / 1000 * 2)
	require.Equal(t, expectedSurcharge, withTool.Quota-withoutTool.Quota)
}

func TestApplyTieredTextQuotaIncludesConfiguredCustomToolCalls(t *testing.T) {
	operation_setting.SetToolPriceForTest("tiered_lookup", 4)
	t.Cleanup(func() {
		operation_setting.DeleteToolPriceForTest("tiered_lookup")
	})

	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	expr := `tier("base", p * 1)`
	snapshot := &billingexpr.BillingSnapshot{
		BillingMode:   "tiered_expr",
		ModelName:     "gemini-2.5-flash",
		ExprString:    expr,
		ExprHash:      billingexpr.ExprHashString(expr),
		GroupRatio:    1,
		EstimatedTier: "base",

		ExprVersion: billingexpr.ExprVersion(expr),
	}
	relayInfo := &relaycommon.RelayInfo{
		OriginModelName:       "gemini-2.5-flash",
		TieredBillingSnapshot: snapshot,
		BillingRequestInput:   &billingexpr.RequestInput{Body: []byte(`{}`)},
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{BuiltInTools: map[string]*relaycommon.BuildInToolInfo{
			"tiered_lookup": {ToolName: "tiered_lookup", CallCount: 1},
		}},
		PriceData: types.PriceData{
			TokenPrices:    &types.TokenPrices{Input: 2, Output: 2},
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
		},
		StartTime: time.Now(),
	}
	usage := &dto.Usage{PromptTokens: 1000, TotalTokens: 1000}
	summary := calculateTextQuotaSummary(ctx, relayInfo, usage)

	result := applyTieredTextQuota(relayInfo, &summary, usage)
	require.NotNil(t, result)
	expectedTokenQuota := billingexpr.QuotaRound(float64(usage.PromptTokens) / 1_000_000)
	expectedToolQuota := billingexpr.QuotaRound(4.0 / 1000)
	require.Equal(t, expectedTokenQuota+expectedToolQuota, summary.Quota)
}

func TestSubscriptionModelRatioAdjustsGroupNotModelCost(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	usage := &dto.Usage{PromptTokens: 10000, CompletionTokens: 1000}
	ratio := 0.462
	info := &relaycommon.RelayInfo{
		OriginModelName: "test-model",
		ChannelMeta:     &relaycommon.ChannelMeta{},
		PriceData: types.PriceData{
			TokenPrices: &types.TokenPrices{Input: 4, Output: 20}, ModelPrice: -1,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 0.22}.WithSubscriptionRatio(&ratio),
		},
	}
	summary := calculateTextQuotaSummary(ctx, info, usage)
	require.Equal(t, "0.00612", summary.Quota.String())
	require.Equal(t, 4.0, info.PriceData.TokenPrices.Input)
	require.Equal(t, 0.102, summary.GroupRatio)
	info.PriceData.UsePrice = true
	info.PriceData.ModelPrice = 0.02
	summary = calculateTextQuotaSummary(ctx, info, usage)
	require.Equal(t, billingexpr.QuotaRound(0.02*0.102), summary.Quota)
	require.Equal(t, 0.02, summary.ModelPrice)
	other := GenerateTextOtherInfo(ctx, info, 0)
	require.Equal(t, 0.462, other["subscription_model_ratio"])
	require.Equal(t, 0.22, other["original_group_ratio"])
	require.Equal(t, 0.102, other["group_ratio"])
	require.Equal(t, 0.02, other["model_price"])
	info.PriceData.GroupRatioInfo = types.GroupRatioInfo{GroupRatio: 0.5}
	other = GenerateTextOtherInfo(ctx, info, 0)
	require.NotContains(t, other, "subscription_model_ratio")
	require.NotContains(t, other, "original_group_ratio")
}

func TestManagedCodexImageProducts(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 12}, PriceData: types.PriceData{TokenPrices: &types.TokenPrices{Input: 2, Output: 2}, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}}}
	var response dto.OpenAIResponsesResponse
	require.NoError(t, common.UnmarshalJsonStr(`{"output":[
 {"type":"image_generation_call","id":"1","status":"completed","result":"abc","quality":"high","size":"1024x1024"},
 {"type":"image_generation_call","id":"2","result":"def","quality":"low","size":"1024x1536"},
 {"type":"image_generation_call","id":"3","status":"failed"},
 {"type":"image_generation_call","id":"4","status":"completed"}
 ]}`, &response))
	c.Set("image_generation_call", true)
	info.ObserveResponsesOutput(&dto.OpenAIResponsesResponse{Output: response.Output[2:]})
	require.Zero(t, calculateTextQuotaSummary(c, info, &dto.Usage{}).Quota)
	info.ObserveResponsesTool(&response.Output[0], common.GetPointer(0))
	info.ObserveResponsesOutput(&response)
	require.Len(t, info.GeneratedImages, 2)
	summary := calculateTextQuotaSummary(c, info, &dto.Usage{})
	require.True(t, summary.ImageGenerationUsage.Estimated)
	require.Equal(t, 7024+158, summary.ImageGenerationUsage.ImageOutput)
	require.Equal(t, "0.21546", summary.ImageGenerationCallPrice.String())
	require.Equal(t, summary.ImageGenerationCallPrice, summary.Quota)
}

func TestResponsesImageGenerationSettlement(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	const expr = `tier("standard", p * 0.1 + c * 0.5 + cr * 0.01)`
	const image = `{"type":"image_generation_call","id":"img","status":"completed","size":"1536x1024","quality":"medium","result":"abc"}`
	for _, accountID := range []int{0, 12} {
		info := &relaycommon.RelayInfo{
			ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: accountID},
			PriceData: types.PriceData{
				TokenPrices:    &types.TokenPrices{Input: 0.1, Output: 0.5},
				GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 0.17},
			},
		}
		var response dto.OpenAIResponsesResponse
		require.NoError(t, common.UnmarshalJsonStr(`{"output":[`+image+`],"usage":{"input_tokens":3100,"output_tokens":367}}`, &response))
		info.ObserveResponsesTool(&response.Output[0], common.GetPointer(0))
		info.ObserveResponsesOutput(&response)
		usage := &dto.Usage{}
		usage.ApplyResponsesUsage(response.Usage)
		summary := calculateTextQuotaSummary(ctx, info, usage)
		require.Equal(t, 1372, summary.ImageGenerationUsage.ImageOutput)
		require.True(t, summary.ImageGenerationUsage.Estimated)
		require.Equal(t, "0.04116", summary.ImageGenerationCallPrice.String())
		require.Equal(t, "0.007081095", summary.Quota.String())
		info.TieredBillingSnapshot = &billingexpr.BillingSnapshot{
			BillingMode: "tiered_expr", ModelName: "gpt-6-luna", GroupRatio: 0.17,
			ExprString: expr, ExprHash: billingexpr.ExprHashString(expr), ExprVersion: billingexpr.ExprVersion(expr),
		}
		tiered := calculateTextQuotaSummary(ctx, info, usage)
		require.NotNil(t, applyTieredTextQuota(info, &tiered, usage))
		require.Equal(t, summary.Quota, tiered.Quota)
	}
}

func TestResponsesImageGenerationReportedUsage(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 12},
		PriceData:   types.PriceData{GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 0.17}},
	}
	var response dto.OpenAIResponsesResponse
	require.NoError(t, common.UnmarshalJsonStr(`{
		"tool_usage":{"image_gen":{
			"input_tokens":300,"input_tokens_details":{"text_tokens":100,"image_tokens":200},
			"cached_tokens":70,"cached_tokens_details":{"cached_text_tokens":20,"cached_image_tokens":50},
			"output_tokens":1460,"output_tokens_details":{"image_tokens":1450,"text_tokens":10}
		}},
		"output":[
			{"type":"image_generation_call","id":"a","result":"abc"},
			{"type":"image_generation_call","id":"b","result":"def"}
		]
	}`, &response))
	info.ObserveResponsesTool(&response.Output[0], common.GetPointer(0))
	info.ObserveResponsesOutput(&response)
	info.ObserveResponsesOutput(&response)
	summary := calculateTextQuotaSummary(ctx, info, &dto.Usage{})
	require.False(t, summary.ImageGenerationUsage.Estimated)
	require.Equal(t, 1450, summary.ImageGenerationUsage.ImageOutput)
	// (80*5 + 20*1.25 + 150*8 + 50*2 + 1450*30) / 1e6 for both images.
	require.Equal(t, "0.045225", summary.ImageGenerationCallPrice.String())
	require.Equal(t, "0.00768825", summary.Quota.String())

	// Do not carry either the images or cumulative usage to a retry.
	info.ChannelMeta = &relaycommon.ChannelMeta{OpenAIAccountID: 13}
	response.Output = nil
	info.ObserveResponsesOutput(&response)
	require.Zero(t, calculateTextQuotaSummary(ctx, info, &dto.Usage{}).Quota)
}

func TestResponsesImageGenerationPartialUsage(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 12},
		PriceData:   types.PriceData{GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
	}
	var response dto.OpenAIResponsesResponse
	require.NoError(t, common.UnmarshalJsonStr(`{
		"tools":["custom",{"type":"image_generation","model":"gpt-image-2.6-flare"}],
		"tool_usage":{"image_gen":{"input_tokens":100,"cached_tokens":20,"output_tokens":-1}},
		"output":[{"id":"a","type":"image_generation_call","quality":"medium","size":"1536x1024","result":"abc"}]
	}`, &response))
	info.ObserveResponsesOutput(&response)
	summary := calculateTextQuotaSummary(ctx, info, &dto.Usage{})
	require.True(t, summary.ImageGenerationUsage.Estimated)
	require.Equal(t, 1132, summary.ImageGenerationUsage.ImageOutput)
	require.Equal(t, "0.034385", summary.Quota.String())
}
