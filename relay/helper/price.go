package helper

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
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

// https://docs.claude.com/en/docs/build-with-claude/prompt-caching#1-hour-cache-duration
const claudeCacheCreation1hMultiplier = 6 / 3.75

// HandleGroupRatio checks for "auto_group" in the context and updates the group ratio and relayInfo.UsingGroup if present
func HandleGroupRatio(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) types.GroupRatioInfo {

	// check auto group
	autoGroup, exists := ctx.Get("auto_group")
	if exists {
		logger.LogDebug(ctx, fmt.Sprintf("final group: %s", autoGroup))
		relayInfo.UsingGroup = autoGroup.(string)
	}

	group := ratio_setting.ResolveGroupRatioAt(relayInfo.UserGroup, relayInfo.UsingGroup, time.Now())
	return group.WithSubscriptionRatio(ratio_setting.SubscriptionModelRatio(relayInfo.UsingGroup, relayInfo.OriginModelName))
}

// Truncate only after decimal multiplication: int(20000 * float64(0.102))
// can otherwise lose one quota unit at an exact integer boundary.
func preConsumeQuota(units, price, groupRatio float64) int {
	return int(decimal.NewFromFloat(units).Mul(decimal.NewFromFloat(price)).Mul(decimal.NewFromFloat(groupRatio)).IntPart())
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
		info.PriceData.QuotaToPreConsume = info.PriceData.AlphaSearchQuota(common.QuotaPerUnit)
		info.PriceData.FreeModel = info.PriceData.QuotaToPreConsume == 0 && !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume
		return info.PriceData, nil
	}
	info.RefreshOpenAIFastModeBilling(c)
	modelPrice, usePrice := ratio_setting.GetModelPrice(info.OriginModelName, false)

	groupRatioInfo := HandleGroupRatio(c, info)

	if billing_setting.GetBillingMode(info.OriginModelName) == billing_setting.BillingModeTieredExpr {
		return modelPriceHelperTiered(c, info, promptTokens, meta, groupRatioInfo)
	}

	billingRatio := groupRatioInfo.GroupRatio
	var preConsumedQuota int
	var modelRatio float64
	var completionRatio float64
	var cacheRatio float64
	var imageRatio float64
	var cacheCreationRatio float64
	var cacheCreationRatio5m float64
	var cacheCreationRatio1h float64
	var audioRatio float64
	var audioCompletionRatio float64
	var freeModel bool
	if !usePrice {
		var success bool
		var matchName string
		modelRatio, success, matchName = ratio_setting.GetModelRatio(info.OriginModelName)
		if !success {
			acceptUnsetRatio := false
			if info.UserSetting.AcceptUnsetRatioModel {
				acceptUnsetRatio = true
			}
			if !acceptUnsetRatio {
				return types.PriceData{}, modelPriceNotConfiguredError(matchName, info.UserId)
			}
		}
		completionRatio = ratio_setting.GetCompletionRatio(info.OriginModelName)
		cacheRatio, _ = ratio_setting.GetCacheRatio(info.OriginModelName)
		cacheCreationRatio, _ = ratio_setting.GetCreateCacheRatio(info.OriginModelName)
		cacheCreationRatio5m = cacheCreationRatio
		// 固定1h和5min缓存写入价格的比例
		cacheCreationRatio1h = cacheCreationRatio * claudeCacheCreation1hMultiplier
		imageRatio, _ = ratio_setting.GetImageRatio(info.OriginModelName)
		audioRatio = ratio_setting.GetAudioRatio(info.OriginModelName)
		audioCompletionRatio = ratio_setting.GetAudioCompletionRatio(info.OriginModelName)
		if meta.EstimatedAudioTokens > 0 && audioRatio != 1 {
			// The prompt estimate already includes the audio portion once.
			weighted := decimal.NewFromInt(int64(promptTokens - meta.EstimatedAudioTokens)).Add(
				decimal.NewFromInt(int64(meta.EstimatedAudioTokens)).Mul(decimal.NewFromFloat(audioRatio)))
			promptTokens = int(weighted.Ceil().IntPart())
		}
		preConsumedTokens := max(promptTokens, common.PreConsumedQuota) + meta.MaxTokens
		preConsumedQuota = preConsumeQuota(float64(preConsumedTokens), modelRatio, billingRatio)
	} else {
		if meta.ImagePriceRatio != 0 {
			modelPrice = modelPrice * meta.ImagePriceRatio
		}
		preConsumedQuota = preConsumeQuota(common.QuotaPerUnit, modelPrice, billingRatio)
	}
	preConsumedQuota = int(float64(preConsumedQuota) * info.GetServiceTierBillingMultiplier())

	// check if free model pre-consume is disabled
	if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
		// if model price or ratio is 0, do not pre-consume quota
		if billingRatio == 0 {
			preConsumedQuota = 0
			freeModel = true
		} else if usePrice {
			if modelPrice == 0 {
				preConsumedQuota = 0
				freeModel = true
			}
		} else {
			if modelRatio == 0 {
				preConsumedQuota = 0
				freeModel = true
			}
		}
	}

	priceData := types.PriceData{
		FreeModel:            freeModel,
		ModelPrice:           modelPrice,
		ModelRatio:           modelRatio,
		CompletionRatio:      completionRatio,
		GroupRatioInfo:       groupRatioInfo,
		UsePrice:             usePrice,
		CacheRatio:           cacheRatio,
		ImageRatio:           imageRatio,
		AudioRatio:           audioRatio,
		AudioCompletionRatio: audioCompletionRatio,
		CacheCreationRatio:   cacheCreationRatio,
		CacheCreation5mRatio: cacheCreationRatio5m,
		CacheCreation1hRatio: cacheCreationRatio1h,
		QuotaToPreConsume:    preConsumedQuota,
	}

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

	modelPrice, success := ratio_setting.GetModelPrice(info.OriginModelName, true)
	usePrice := success
	var modelRatio float64

	if !success {
		defaultPrice, ok := ratio_setting.GetDefaultModelPriceMap()[info.OriginModelName]
		if ok {
			modelPrice = defaultPrice
			usePrice = true
		} else {
			var ratioSuccess bool
			var matchName string
			modelRatio, ratioSuccess, matchName = ratio_setting.GetModelRatio(info.OriginModelName)
			acceptUnsetRatio := false
			if info.UserSetting.AcceptUnsetRatioModel {
				acceptUnsetRatio = true
			}
			if !ratioSuccess && !acceptUnsetRatio {
				return types.PriceData{}, modelPriceNotConfiguredError(matchName, info.UserId)
			}
		}
	}

	var quota int
	freeModel := false

	if usePrice {
		quota = preConsumeQuota(common.QuotaPerUnit, modelPrice, billingRatio)
		if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
			if billingRatio == 0 || modelPrice == 0 {
				quota = 0
				freeModel = true
			}
		}
	} else {
		// 按量计费：以模型倍率的一半作为预扣额度
		quota = preConsumeQuota(common.QuotaPerUnit, modelRatio/2, billingRatio)
		modelPrice = -1
		if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
			if billingRatio == 0 || modelRatio == 0 {
				quota = 0
				freeModel = true
			}
		}
	}

	priceData := types.PriceData{
		FreeModel:      freeModel,
		ModelPrice:     modelPrice,
		ModelRatio:     modelRatio,
		UsePrice:       usePrice,
		Quota:          quota,
		GroupRatioInfo: groupRatioInfo,
	}
	return priceData, nil
}

func ContainPriceOrRatio(modelName string) bool {
	_, ok := ratio_setting.GetModelPrice(modelName, false)
	if ok {
		return true
	}
	_, ok, _ = ratio_setting.GetModelRatio(modelName)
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

	quotaBeforeGroup := rawCost / 1_000_000 * common.QuotaPerUnit * info.GetServiceTierBillingMultiplier()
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
		QuotaPerUnit:              common.QuotaPerUnit,
		ExprVersion:               billingexpr.ExprVersion(exprStr),
		Group:                     info.UsingGroup,
	}
	info.TieredBillingSnapshot = snapshot
	info.BillingRequestInput = &requestInput

	priceData := types.PriceData{
		FreeModel:         freeModel,
		GroupRatioInfo:    groupRatioInfo,
		QuotaToPreConsume: preConsumedQuota,
	}

	logger.LogDebug(c, "model_price_helper_tiered result: model=%s preConsume=%d quotaBeforeGroup=%.2f groupRatio=%g tier=%s group=%s", info.OriginModelName, preConsumedQuota, quotaBeforeGroup, groupRatioInfo.GroupRatio, trace.MatchedTier, info.UsingGroup)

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

	quotaBeforeGroup := rawCost / 1_000_000 * snapshot.QuotaPerUnit * info.GetServiceTierBillingMultiplier()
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
