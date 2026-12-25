package helper

import (
	"errors"
	"fmt"
	"github.com/QuantumNous/new-api/pkg/money"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/routing"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func modelPriceNotConfiguredError(modelName string, userId int) error {
	if model.IsAdmin(userId) {
		return fmt.Errorf(
			"模型 %s 的价格未配置。请前往「系统设置 → 运营设置」开启自用模式，或在「系统设置 → 分组与模型定价设置」中为该模型配置价格；"+
				"Model %s price not configured. Go to System Settings → Operation Settings to enable self-use mode, or configure the model price in System Settings → Group & Model Pricing.",
			modelName, modelName,
		)
	}
	return fmt.Errorf(
		"模型 %s 的价格尚未由管理员配置，暂时无法使用，请联系站点管理员开启该模型；"+
			"Model %s has not been priced by the administrator yet. Please contact the site administrator to enable this model.",
		modelName, modelName,
	)
}

// Use the current concrete member, including a capacity or retry switch.
func HandleGroupRatio(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) types.GroupRatioInfo {
	relayInfo.UsingGroup = routing.ActualGroup(ctx, relayInfo.UsingGroup)
	group := ratio_setting.ResolveGroupRatioAt(relayInfo.UserGroup, relayInfo.UsingGroup, time.Now())
	return group.WithSubscriptionRatio(ratio_setting.SubscriptionModelRatio(relayInfo.UsingGroup, relayInfo.OriginModelName))
}

func ModelPriceHelper(c *gin.Context, info *relaycommon.RelayInfo, promptTokens int, meta *types.TokenCountMeta) (types.PriceData, error) {
	if info.RelayFormat == types.RelayFormatOpenAIAlphaSearch {
		search, ok := info.Request.(dto.OpenAIAlphaSearchRequest)
		if !ok {
			return types.PriceData{}, errors.New("invalid alpha/search request")
		}
		size := gjson.GetBytes(search["settings"], "search_context_size").String()
		info.PriceData = types.PriceData{
			ModelPrice:     -1,
			GroupRatioInfo: HandleGroupRatio(c, info),
			WebSearchPrice: operation_setting.GetWebSearchPricePerThousand(info.OriginModelName, size),
		}
		info.PriceData.QuotaToPreConsume = info.PriceData.AlphaSearchQuota()
		info.PriceData.FreeModel = info.PriceData.QuotaToPreConsume == 0 && !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume
		return info.PriceData, nil
	}
	info.RefreshOpenAIFastModeBilling(c)
	book := ratio_setting.CurrentPrices()
	modelPrice, usePrice := book.FixedPrice(info.OriginModelName)

	groupRatioInfo := HandleGroupRatio(c, info)

	if billing_setting.GetBillingMode(info.OriginModelName) == billing_setting.BillingModeTieredExpr {
		return modelPriceHelperTiered(c, info, promptTokens, meta, groupRatioInfo)
	}

	priceData := types.PriceData{ModelPrice: modelPrice, UsePrice: usePrice, GroupRatioInfo: groupRatioInfo}
	var amount decimal.Decimal
	free := false
	if usePrice {
		if meta.ImagePriceRatio != 0 {
			priceData.ModelPrice *= meta.ImagePriceRatio
		}
		amount = decimal.NewFromFloat(priceData.ModelPrice)
		free = amount.IsZero()
	} else {
		prices, ok := book.TokenPrice(info.OriginModelName)
		if !ok && !info.UserSetting.AcceptUnsetRatioModel {
			return types.PriceData{}, modelPriceNotConfiguredError(info.OriginModelName, info.UserId)
		}
		priceData.TokenPrices = &prices
		audio := min(promptTokens, meta.EstimatedAudioTokens)
		amount = prices.CostUSD(types.TokenUsage{Input: max(promptTokens, common.PreConsumedQuota) - audio, AudioInput: audio, Output: meta.MaxTokens})
		free = prices.IsFree()
	}
	amount = amount.Mul(decimal.NewFromFloat(groupRatioInfo.GroupRatio)).Mul(decimal.NewFromFloat(info.GetServiceTierBillingMultiplier()))
	estimated, err := money.FromDecimal(amount)
	if err != nil {
		return types.PriceData{}, err
	}
	priceData.QuotaToPreConsume = estimated
	priceData.FreeModel = !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume && (free || groupRatioInfo.GroupRatio == 0)

	if common.DebugEnabled {
		println(fmt.Sprintf("model_price_helper result: %s", priceData.ToSetting()))
	}
	info.PriceData = priceData
	return priceData, nil
}

// ModelPriceHelperPerCall 按次/按量计费的 PriceHelper (MJ、Task)
func ModelPriceHelperPerCall(c *gin.Context, info *relaycommon.RelayInfo) (types.PriceData, error) {
	groupRatioInfo := HandleGroupRatio(c, info)
	billingRatio := groupRatioInfo.GroupRatio

	book := ratio_setting.CurrentPrices()
	modelPrice, usePrice := book.FixedPrice(info.OriginModelName)
	prices, found := book.TokenPrice(info.OriginModelName)
	priceData := types.PriceData{GroupRatioInfo: groupRatioInfo, UsePrice: usePrice, ModelPrice: modelPrice}
	estimate := decimal.NewFromFloat(modelPrice)
	if !usePrice {
		if !found && !info.UserSetting.AcceptUnsetRatioModel {
			return types.PriceData{}, modelPriceNotConfiguredError(info.OriginModelName, info.UserId)
		}
		priceData.TokenPrices = &prices
		// Preserve the task reservation of 250k input tokens.
		estimate = prices.CostUSD(types.TokenUsage{Input: 250000})
	}
	amount, err := money.FromDecimal(estimate.Mul(decimal.NewFromFloat(billingRatio)))
	if err != nil {
		return types.PriceData{}, err
	}
	priceData.Quota = amount
	priceData.FreeModel = !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume && (billingRatio == 0 || (usePrice && modelPrice == 0) || (!usePrice && prices.IsFree()))
	return priceData, nil
}

func ContainPriceOrRatio(modelName string) bool {
	book := ratio_setting.CurrentPrices()
	_, ok := book.FixedPrice(modelName)
	if ok {
		return true
	}
	_, ok = book.TokenPrice(modelName)
	if ok {
		return true
	}
	if billing_setting.GetBillingMode(modelName) != billing_setting.BillingModeTieredExpr {
		return false
	}
	expr, ok := billing_setting.GetBillingExpr(modelName)
	return ok && strings.TrimSpace(expr) != ""
}

func estimatedTieredParams(expr string, prompt, completion, audio int) billingexpr.TokenParams {
	params := billingexpr.TokenParams{P: float64(prompt), C: float64(completion), Len: float64(prompt)}
	if audio > 0 && billingexpr.UsedVars(expr)["ai"] {
		params.AI = float64(audio)
		params.P -= params.AI
	}
	return params
}

func modelPriceHelperTiered(c *gin.Context, info *relaycommon.RelayInfo, promptTokens int, meta *types.TokenCountMeta, groupRatioInfo types.GroupRatioInfo) (types.PriceData, error) {
	exprStr, ok := billing_setting.GetBillingExpr(info.OriginModelName)
	if !ok {
		return types.PriceData{}, fmt.Errorf("model %s is configured as tiered_expr but has no billing expression", info.OriginModelName)
	}

	estimatedCompletionTokens := 0
	if meta.MaxTokens != 0 {
		estimatedCompletionTokens = meta.MaxTokens
	}

	requestInput, err := ResolveIncomingBillingExprRequestInput(c, info)
	if err != nil {
		return types.PriceData{}, err
	}
	requestInput.Group = info.UsingGroup
	if info.ShouldStripServiceTierFromBillingInput() {
		requestInput, err = RemoveServiceTierFromBillingExprRequestInput(requestInput)
		if err != nil {
			return types.PriceData{}, fmt.Errorf("remove service_tier from model %s billing input: %w", info.OriginModelName, err)
		}
	}

	params := estimatedTieredParams(exprStr, promptTokens, estimatedCompletionTokens, meta.EstimatedAudioTokens)
	rawCost, trace, err := billingexpr.RunExprWithRequest(exprStr, params, requestInput)
	if err != nil {
		return types.PriceData{}, fmt.Errorf("model %s tiered expr run failed: %w", info.OriginModelName, err)
	}

	quotaBeforeGroup := rawCost / 1_000_000 * info.GetServiceTierBillingMultiplier()
	preConsumedQuota := billingexpr.QuotaRound(quotaBeforeGroup * groupRatioInfo.GroupRatio)

	freeModel := false
	if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
		if groupRatioInfo.GroupRatio == 0 {
			preConsumedQuota = 0
			freeModel = true
		}
	}

	exprHash := billingexpr.ExprHashString(exprStr)
	snapshot := &billingexpr.BillingSnapshot{
		BillingMode:               billing_setting.BillingModeTieredExpr,
		ModelName:                 info.OriginModelName,
		ExprString:                exprStr,
		ExprHash:                  exprHash,
		GroupRatio:                groupRatioInfo.GroupRatio,
		EstimatedPromptTokens:     promptTokens,
		EstimatedAudioTokens:      meta.EstimatedAudioTokens,
		EstimatedCompletionTokens: estimatedCompletionTokens,
		EstimatedQuotaBeforeGroup: quotaBeforeGroup,
		EstimatedQuotaAfterGroup:  preConsumedQuota,
		EstimatedTier:             trace.MatchedTier,

		ExprVersion: billingexpr.ExprVersion(exprStr),
		Group:       info.UsingGroup,
	}
	info.TieredBillingSnapshot = snapshot
	info.BillingRequestInput = &requestInput

	priceData := types.PriceData{
		FreeModel:         freeModel,
		GroupRatioInfo:    groupRatioInfo,
		QuotaToPreConsume: preConsumedQuota,
	}

	logger.LogDebug(c, "model_price_helper_tiered result: model=%s preConsume=$%s quotaBeforeGroup=$%.9f groupRatio=%g tier=%s group=%s", info.OriginModelName, preConsumedQuota, quotaBeforeGroup, groupRatioInfo.GroupRatio, trace.MatchedTier, info.UsingGroup)

	info.PriceData = priceData
	return priceData, nil
}

// RefreshPricingForSelectedGroup updates group-dependent pricing state after a
// combination route resolves to a concrete member. It intentionally leaves the
// already pre-consumed quota unchanged; BillingSession settles the final delta.
func RefreshPricingForSelectedGroup(c *gin.Context, info *relaycommon.RelayInfo, selectedGroup string) error {
	if info == nil {
		return errors.New("relay info is nil")
	}
	if selectedGroup != "" {
		info.UsingGroup = selectedGroup
	}
	groupRatioInfo := HandleGroupRatio(c, info)

	snapshot := info.TieredBillingSnapshot
	if snapshot == nil || snapshot.BillingMode != billing_setting.BillingModeTieredExpr {
		info.PriceData.GroupRatioInfo = groupRatioInfo
		return nil
	}
	if info.BillingRequestInput == nil {
		return fmt.Errorf("model %s tiered billing request input is missing", info.OriginModelName)
	}

	requestInput := *info.BillingRequestInput
	requestInput.Group = info.UsingGroup
	params := estimatedTieredParams(snapshot.ExprString, snapshot.EstimatedPromptTokens, snapshot.EstimatedCompletionTokens, snapshot.EstimatedAudioTokens)
	rawCost, trace, err := billingexpr.RunExprWithRequest(snapshot.ExprString, params, requestInput)
	if err != nil {
		return fmt.Errorf("model %s tiered expr refresh for group %s failed: %w", info.OriginModelName, info.UsingGroup, err)
	}

	quotaBeforeGroup := rawCost / 1_000_000 * info.GetServiceTierBillingMultiplier()
	estimatedQuotaAfterGroup := billingexpr.QuotaRound(quotaBeforeGroup * groupRatioInfo.GroupRatio)

	info.BillingRequestInput = &requestInput
	info.PriceData.GroupRatioInfo = groupRatioInfo
	snapshot.Group = info.UsingGroup
	snapshot.GroupRatio = groupRatioInfo.GroupRatio
	snapshot.EstimatedQuotaBeforeGroup = quotaBeforeGroup
	snapshot.EstimatedQuotaAfterGroup = estimatedQuotaAfterGroup
	snapshot.EstimatedTier = trace.MatchedTier
	return nil
}
