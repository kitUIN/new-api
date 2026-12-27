package helper

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func updateBillingSettingForTest(t *testing.T, modes map[string]string, exprs map[string]string) {
	t.Helper()
	cfg := config.GlobalConfig.Get("billing_setting")
	require.NotNil(t, cfg)

	modeBytes, err := common.Marshal(modes)
	require.NoError(t, err)
	exprBytes, err := common.Marshal(exprs)
	require.NoError(t, err)
	require.NoError(t, config.UpdateConfigFromMap(cfg, map[string]string{
		"billing_mode": string(modeBytes),
		"billing_expr": string(exprBytes),
	}))
}

func TestAlphaSearchPriceFollowsRoutedGroupWithoutModelCharges(t *testing.T) {
	oldRatios := ratio_setting.GroupRatio2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios)) })
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"search-a":2,"search-b":0.5}`))
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatOpenAIAlphaSearch, Request: dto.OpenAIAlphaSearchRequest{},
		OriginModelName: "gpt-4o", UserGroup: "default", UsingGroup: "search-a",
	}
	price, err := ModelPriceHelper(ctx, info, 2_000_000, &types.TokenCountMeta{MaxTokens: 100_000})
	require.NoError(t, err)
	perCall := operation_setting.GetWebSearchPricePerThousand(info.OriginModelName, "medium") / 1000
	require.Equal(t, billingexpr.QuotaRound(perCall*2), price.QuotaToPreConsume)
	require.NoError(t, RefreshPricingForSelectedGroup(ctx, info, "search-b"))
	require.Equal(t, price.QuotaToPreConsume, info.PriceData.QuotaToPreConsume)
	require.Equal(t, billingexpr.QuotaRound(perCall*0.5), info.PriceData.AlphaSearchQuota())
}

func TestModelPriceHelperTieredUsesFinalGroup(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldModes := billing_setting.GetBillingModeCopy()
	oldExprs := billing_setting.GetBillingExprCopy()
	t.Cleanup(func() {
		updateBillingSettingForTest(t, oldModes, oldExprs)
	})

	modelName := "tiered-group-test-model"
	expr := `group == "vip" ? tier("vip", p * 1) : tier("base", p * 2)`
	updateBillingSettingForTest(t, map[string]string{
		modelName: billing_setting.BillingModeTieredExpr,
	}, map[string]string{
		modelName: expr,
	})

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	body := []byte(`{"messages":[{"role":"user","content":"hi"}]}`)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", io.NopCloser(bytes.NewReader(body)))
	ctx.Set(common.KeyRequestBody, body)
	ctx.Set("auto_group", "vip")

	info := &relaycommon.RelayInfo{
		OriginModelName: modelName,
		UserGroup:       "default",
		UsingGroup:      "default",
		RequestHeaders: map[string]string{
			"Content-Type": "application/json",
		},
	}

	priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
	require.NoError(t, err)
	require.Equal(t, "vip", info.UsingGroup)
	require.NotNil(t, info.BillingRequestInput)
	require.Equal(t, "vip", info.BillingRequestInput.Group)
	require.NotNil(t, info.TieredBillingSnapshot)
	require.Equal(t, "vip", info.TieredBillingSnapshot.Group)
	require.Equal(t, "vip", info.TieredBillingSnapshot.EstimatedTier)
	require.Equal(t, priceData.QuotaToPreConsume, info.TieredBillingSnapshot.EstimatedQuotaAfterGroup)
}

func TestRefreshPricingForSelectedGroupReevaluatesTieredExpr(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldModes := billing_setting.GetBillingModeCopy()
	oldExprs := billing_setting.GetBillingExprCopy()
	oldRatios := ratio_setting.GroupRatio2JSONString()
	oldGroupRatios := ratio_setting.GroupGroupRatio2JSONString()
	t.Cleanup(func() {
		updateBillingSettingForTest(t, oldModes, oldExprs)
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(oldGroupRatios))
	})

	modelName := "tiered-group-switch-test-model"
	modelRatios := ratio_setting.GetGroupRatioSetting().SubscriptionModelRatios
	original := modelRatios.MarshalJSONString()
	t.Cleanup(func() { require.NoError(t, common.UnmarshalJsonStr(original, modelRatios)) })
	modelRatios.Set("premium", map[string]float64{modelName: 0.462})
	expr := `group == "premium" ? tier("premium", p * 2) : tier("combo", p)`
	updateBillingSettingForTest(t, map[string]string{
		modelName: billing_setting.BillingModeTieredExpr,
	}, map[string]string{
		modelName: expr,
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"combo":3,"premium":0.22}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{}`))

	body := []byte(`{"messages":[{"role":"user","content":"hi"}]}`)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", io.NopCloser(bytes.NewReader(body)))
	ctx.Set(common.KeyRequestBody, body)

	info := &relaycommon.RelayInfo{
		OriginModelName: modelName,
		UserGroup:       "default",
		UsingGroup:      "combo",
		RequestHeaders: map[string]string{
			"Content-Type": "application/json",
		},
	}
	const promptTokens = 1000
	priceData, err := ModelPriceHelper(ctx, info, promptTokens, &types.TokenCountMeta{})
	require.NoError(t, err)
	initialPreConsumedQuota := priceData.QuotaToPreConsume
	require.Equal(t, "combo", info.TieredBillingSnapshot.EstimatedTier)
	require.Equal(t, 3.0, info.TieredBillingSnapshot.GroupRatio)

	require.NoError(t, RefreshPricingForSelectedGroup(ctx, info, "premium"))
	expectedBeforeGroup := float64(promptTokens*2) / 1_000_000
	require.Equal(t, "premium", info.UsingGroup)
	require.Equal(t, "premium", info.BillingRequestInput.Group)
	require.Equal(t, "premium", info.TieredBillingSnapshot.Group)
	require.Equal(t, "premium", info.TieredBillingSnapshot.EstimatedTier)
	require.Equal(t, 0.102, info.TieredBillingSnapshot.GroupRatio)
	require.Equal(t, 0.462, *info.PriceData.GroupRatioInfo.SubscriptionModelRatio)
	require.Equal(t, 0.22, *info.PriceData.GroupRatioInfo.OriginalGroupRatio)
	require.Equal(t, 0.102, info.PriceData.GroupRatioInfo.GroupRatio)
	require.InDelta(t, expectedBeforeGroup, info.TieredBillingSnapshot.EstimatedQuotaBeforeGroup, 0.000001)
	require.Equal(t, billingexpr.QuotaRound(expectedBeforeGroup*0.102), info.TieredBillingSnapshot.EstimatedQuotaAfterGroup)
	require.Equal(t, initialPreConsumedQuota, info.PriceData.QuotaToPreConsume)
	require.NotEqual(t, initialPreConsumedQuota, info.TieredBillingSnapshot.EstimatedQuotaAfterGroup)

	// Direct admission must quote the same rate as a retry to the same member.
	priceData, err = ModelPriceHelper(ctx, info, promptTokens, &types.TokenCountMeta{})
	require.NoError(t, err)
	require.Equal(t, billingexpr.QuotaRound(expectedBeforeGroup*0.102), priceData.QuotaToPreConsume)
	require.NoError(t, RefreshPricingForSelectedGroup(ctx, info, "combo"))
	require.Equal(t, 3.0, info.TieredBillingSnapshot.GroupRatio)
	require.Nil(t, info.PriceData.GroupRatioInfo.OriginalGroupRatio)
	require.Nil(t, info.PriceData.GroupRatioInfo.SubscriptionModelRatio)
}

func TestSubscriptionGroupRatioPreConsume(t *testing.T) {
	prices := ratio_setting.ModelPrice2JSONString()
	groups := ratio_setting.GroupRatio2JSONString()
	ratios := ratio_setting.GetGroupRatioSetting().SubscriptionModelRatios
	original := ratios.MarshalJSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(prices))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(groups))
		require.NoError(t, common.UnmarshalJsonStr(original, ratios))
	})
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"fixed-price-test":0.04}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"premium":0.22}`))
	ratios.Set("premium", map[string]float64{"fixed-price-test": 0.462})
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{OriginModelName: "fixed-price-test", UsingGroup: "premium"}
	price, err := ModelPriceHelper(ctx, info, 0, &types.TokenCountMeta{})
	require.NoError(t, err)
	require.Equal(t, 0.04, price.ModelPrice)
	require.Equal(t, 0.102, price.GroupRatioInfo.GroupRatio)
	require.Equal(t, "0.00408", price.QuotaToPreConsume.String())
	perCall, err := ModelPriceHelperPerCall(ctx, info)
	require.NoError(t, err)
	require.Equal(t, price.QuotaToPreConsume, perCall.Quota)
	require.Equal(t, price.ModelPrice, perCall.ModelPrice)
}

func newOpenAIFastPricingContext(body []byte) *gin.Context {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", io.NopCloser(bytes.NewReader(body)))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set(common.KeyRequestBody, body)
	common.SetContextKey(ctx, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(ctx, constant.ContextKeyChannelSetting, dto.ChannelSettings{})
	common.SetContextKey(ctx, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{
		AllowServiceTier: true,
	})
	return ctx
}

func TestModelPriceHelperOpenAIFastModeMultipliers(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldModes := billing_setting.GetBillingModeCopy()
	oldExprs := billing_setting.GetBillingExprCopy()
	t.Cleanup(func() {
		updateBillingSettingForTest(t, oldModes, oldExprs)
	})
	updateBillingSettingForTest(t, map[string]string{}, map[string]string{})

	newRelayInfo := func(tier string) *relaycommon.RelayInfo {
		return &relaycommon.RelayInfo{
			OriginModelName: "gpt-4.1",
			UserGroup:       "default",
			UsingGroup:      "default",
			ServiceTier:     tier,
			UserSetting: dto.UserSetting{
				AcceptUnsetRatioModel: true,
			},
		}
	}

	standardInfo := newRelayInfo("default")
	standardPrice, err := ModelPriceHelper(
		newOpenAIFastPricingContext([]byte(`{"service_tier":"default"}`)),
		standardInfo,
		1000,
		&types.TokenCountMeta{},
	)
	require.NoError(t, err)
	require.Positive(t, standardPrice.QuotaToPreConsume)

	for tier, multiplier := range map[string]float64{"fast": 2.5, "ultrafast": 8} {
		t.Run(tier, func(t *testing.T) {
			body, err := common.Marshal(map[string]string{"service_tier": tier})
			require.NoError(t, err)
			info := newRelayInfo(tier)
			price, err := ModelPriceHelper(newOpenAIFastPricingContext(body), info, 1000, &types.TokenCountMeta{})
			require.NoError(t, err)
			require.Equal(t, multiplier, info.GetServiceTierBillingMultiplier())
			require.Equal(t, billingexpr.QuotaRound(standardPrice.QuotaToPreConsume.Float64()*multiplier), price.QuotaToPreConsume)
			ctx := newOpenAIFastPricingContext(body)
			common.SetContextKey(ctx, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{ServiceTierMode: dto.ServiceTierMode(tier)})
			price, err = ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
			require.NoError(t, err)
			require.Equal(t, standardPrice.QuotaToPreConsume, price.QuotaToPreConsume)
		})
	}
}

func TestModelPriceHelperTieredFastModeDoesNotStackExistingTierRule(t *testing.T) {
	gin.SetMode(gin.TestMode)

	oldModes := billing_setting.GetBillingModeCopy()
	oldExprs := billing_setting.GetBillingExprCopy()
	t.Cleanup(func() {
		updateBillingSettingForTest(t, oldModes, oldExprs)
	})

	modelName := "tiered-fast-mode-test-model"
	expr := `tier("base", p * 1) * (param("service_tier") == "ultrafast" ? 8 : (param("service_tier") == "fast" || param("service_tier") == "priority" ? 2 : 1))`
	updateBillingSettingForTest(t, map[string]string{
		modelName: billing_setting.BillingModeTieredExpr,
	}, map[string]string{
		modelName: expr,
	})

	for _, tc := range []struct {
		channelType int
		tier        string
		mode        dto.ServiceTierMode
		multiplier  float64
	}{
		{constant.ChannelTypeOpenAI, "fast", "", 2.5},
		{constant.ChannelTypeOpenAI, "ultrafast", "", 8},
		{constant.ChannelTypeCodex, "priority", dto.ServiceTierPassthrough, 2.5},
		{constant.ChannelTypeCodex, "ultrafast", dto.ServiceTierPassthrough, 8},
		{constant.ChannelTypeOpenAI, "ultrafast", dto.ServiceTierFast, 1},
		{constant.ChannelTypeCodex, "priority", dto.ServiceTierUltrafast, 1},
	} {
		t.Run(constant.GetChannelTypeName(tc.channelType)+"/"+tc.tier+"/"+string(tc.mode), func(t *testing.T) {
			body, err := common.Marshal(map[string]string{"service_tier": tc.tier})
			require.NoError(t, err)
			ctx := newOpenAIFastPricingContext(body)
			common.SetContextKey(ctx, constant.ContextKeyChannelType, tc.channelType)
			common.SetContextKey(ctx, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{ServiceTierMode: tc.mode, AllowServiceTier: true})
			info := &relaycommon.RelayInfo{
				Request:         &dto.OpenAIResponsesRequest{ServiceTier: tc.tier},
				OriginModelName: modelName,
				UserGroup:       "default",
				UsingGroup:      "default",
				ServiceTier:     tc.tier,
				RequestHeaders: map[string]string{
					"Content-Type": "application/json",
				},
			}

			const promptTokens = 1000
			priceData, err := ModelPriceHelper(
				ctx,
				info,
				promptTokens,
				&types.TokenCountMeta{},
			)
			require.NoError(t, err)
			require.NotNil(t, info.BillingRequestInput)
			require.False(t, gjson.GetBytes(info.BillingRequestInput.Body, "service_tier").Exists())
			require.NotNil(t, info.TieredBillingSnapshot)

			expectedBeforeGroup := float64(promptTokens) / 1_000_000 * tc.multiplier
			require.InDelta(t, expectedBeforeGroup, info.TieredBillingSnapshot.EstimatedQuotaBeforeGroup, 0.000001)
			require.Equal(
				t,
				billingexpr.QuotaRound(expectedBeforeGroup*info.TieredBillingSnapshot.GroupRatio),
				priceData.QuotaToPreConsume,
			)
		})
	}
}

func TestAstraAudioTieredPreconsumePreservesAudioOnGroupChange(t *testing.T) {
	const modelName = "gpt-6.3-astra"
	oldModes, oldExprs := billing_setting.GetBillingModeCopy(), billing_setting.GetBillingExprCopy()
	t.Cleanup(func() { updateBillingSettingForTest(t, oldModes, oldExprs) })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Set(common.KeyRequestBody, []byte(`{"input":"test"}`))
	for _, tc := range []struct {
		expr string
		cost float64
	}{
		{`tier("all", p + c)`, 130}, {`tier("separate", p + ai * 2 + c)`, 210},
	} {
		updateBillingSettingForTest(t, map[string]string{modelName: billing_setting.BillingModeTieredExpr}, map[string]string{modelName: tc.expr})
		info := &relaycommon.RelayInfo{OriginModelName: modelName, UserGroup: "default", UsingGroup: "default"}
		_, err := ModelPriceHelper(c, info, 120, &types.TokenCountMeta{EstimatedAudioTokens: 80, MaxTokens: 10})
		require.NoError(t, err)
		expected := tc.cost / 1_000_000
		require.InDelta(t, expected, info.TieredBillingSnapshot.EstimatedQuotaBeforeGroup, 0.00001)
		require.NoError(t, RefreshPricingForSelectedGroup(c, info, "vip"))
		require.InDelta(t, expected, info.TieredBillingSnapshot.EstimatedQuotaBeforeGroup, 0.00001)
	}
}

func TestIndependentUSDPrechargeAndSnapshot(t *testing.T) {
	original := ratio_setting.CurrentPrices()
	defer ratio_setting.PublishPrices(original)
	ratio_setting.PublishPrices(ratio_setting.PriceBook{Tokens: ratio_setting.TokenCatalog{"gpt-5.4": {Input: 0, Output: 3.75}}})
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	info := &relaycommon.RelayInfo{OriginModelName: "gpt-5.4", UserGroup: "default", UsingGroup: "default"}
	quote, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{MaxTokens: 200})
	require.NoError(t, err)
	require.False(t, quote.FreeModel)
	require.Equal(t, "0.00075", quote.QuotaToPreConsume.String())
	ratio_setting.PublishTokenPrices(ratio_setting.TokenCatalog{"gpt-5.4": {Input: 55, Output: 90}})
	require.Equal(t, 3.75, info.PriceData.TokenPrices.Output)
}
