package service

import (
	"encoding/base64"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func appendRequestPath(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, other map[string]interface{}) {
	if other == nil {
		return
	}
	if ctx != nil && ctx.Request != nil && ctx.Request.URL != nil {
		if path := ctx.Request.URL.Path; path != "" {
			other["request_path"] = path
			return
		}
	}
	if relayInfo != nil && relayInfo.RequestURLPath != "" {
		path := relayInfo.RequestURLPath
		if idx := strings.Index(path, "?"); idx != -1 {
			path = path[:idx]
		}
		other["request_path"] = path
	}
}

func formatRelayTiming(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339Nano)
}

func addRelayTimingMs(other map[string]interface{}, key string, start time.Time, end time.Time) {
	if other == nil || start.IsZero() || end.IsZero() || end.Before(start) {
		return
	}
	other[key] = end.Sub(start).Milliseconds()
}

func AppendRelayTimingInfo(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, other map[string]interface{}) {
	if relayInfo == nil || other == nil {
		return
	}
	requestStart := relayInfo.StartTime
	bodyReceived := relayInfo.RequestBodyReceivedTime
	if bodyReceived.IsZero() && ctx != nil {
		bodyReceived = common.GetContextKeyTime(ctx, constant.ContextKeyRequestBodyReceivedTime)
	}
	upstreamStart, upstreamHeader, upstreamFirstByte, upstreamEnd := relayInfo.UpstreamTiming()
	other["relay_timing_version"] = 2
	preparationStages := relayInfo.PreparationTimingMs()
	if len(preparationStages) > 0 {
		other["prepare_stages_ms"] = preparationStages
	}

	if !requestStart.IsZero() {
		other["request_start_at"] = formatRelayTiming(requestStart)
	}
	if !upstreamStart.IsZero() {
		other["upstream_request_start_at"] = formatRelayTiming(upstreamStart)
	}
	if !upstreamHeader.IsZero() {
		other["upstream_response_header_at"] = formatRelayTiming(upstreamHeader)
	}
	if !upstreamEnd.IsZero() {
		other["upstream_request_end_at"] = formatRelayTiming(upstreamEnd)
	}
	if !upstreamFirstByte.IsZero() {
		other["upstream_first_byte_at"] = formatRelayTiming(upstreamFirstByte)
	}

	if !bodyReceived.IsZero() {
		other["request_body_received_at"] = formatRelayTiming(bodyReceived)
	}
	addRelayTimingMs(other, "request_body_receive_ms", requestStart, bodyReceived)
	addRelayTimingMs(other, "upstream_prepare_ms", bodyReceived, upstreamStart)
	addRelayTimingMs(other, "pre_upstream_ms", requestStart, upstreamStart)
	addRelayTimingMs(other, "upstream_header_ms", upstreamStart, upstreamHeader)
	addRelayTimingMs(other, "upstream_first_byte_ms", upstreamStart, upstreamFirstByte)
	addRelayTimingMs(other, "upstream_total_ms", upstreamStart, upstreamEnd)
	if relayInfo.HasFirstResponseTime() {
		addRelayTimingMs(other, "first_response_ms", requestStart, relayInfo.FirstResponseTime)
		addRelayTimingMs(other, "upstream_to_first_response_ms", upstreamStart, relayInfo.FirstResponseTime)
	}
	if !requestStart.IsZero() {
		addRelayTimingMs(other, "total_ms", requestStart, time.Now())
	}

	requestID := ""
	if ctx != nil {
		requestID = ctx.GetString(common.RequestIdKey)
		stagesJSON, _ := common.Marshal(preparationStages)
		logger.LogInfo(ctx, "relay timing: request_id="+requestID+
			" request_start_at="+formatRelayTiming(requestStart)+
			" upstream_request_start_at="+formatRelayTiming(upstreamStart)+
			" upstream_response_header_at="+formatRelayTiming(upstreamHeader)+
			" prepare_stages_ms="+string(stagesJSON))
	}
}

func GenerateTextOtherInfo(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, modelRatio, groupRatio, completionRatio float64,
	cacheTokens int, cacheRatio float64, modelPrice float64, userGroupRatio float64) map[string]interface{} {
	other := make(map[string]interface{})
	other["model_ratio"] = modelRatio
	other["group_ratio"] = groupRatio
	appendGroupPricingSnapshot(other, relayInfo.PriceData.GroupRatioInfo)
	other["completion_ratio"] = completionRatio
	other["cache_tokens"] = cacheTokens
	other["cache_ratio"] = cacheRatio
	other["model_price"] = modelPrice
	other["user_group_ratio"] = userGroupRatio
	if relayInfo.HasFirstResponseTime() {
		other["frt"] = float64(relayInfo.FirstResponseTime.UnixMilli() - relayInfo.StartTime.UnixMilli())
	}
	if relayInfo.ReasoningEffort != "" {
		other["reasoning_effort"] = relayInfo.ReasoningEffort
		if relayInfo.ReasoningEffortAuto {
			other["reasoning_effort_auto"] = true
		}
	}
	if relayInfo.IsModelMapped {
		other["is_model_mapped"] = true
		other["upstream_model_name"] = relayInfo.UpstreamModelName
	}

	isSystemPromptOverwritten := common.GetContextKeyBool(ctx, constant.ContextKeySystemPromptOverride)
	if isSystemPromptOverwritten {
		other["is_system_prompt_overwritten"] = true
	}

	adminInfo := make(map[string]interface{})
	adminInfo["use_channel"] = ctx.GetStringSlice("use_channel")
	isMultiKey := common.GetContextKeyBool(ctx, constant.ContextKeyChannelIsMultiKey)
	if isMultiKey {
		adminInfo["is_multi_key"] = true
		adminInfo["multi_key_index"] = common.GetContextKeyInt(ctx, constant.ContextKeyChannelMultiKeyIndex)
	}

	isLocalCountTokens := common.GetContextKeyBool(ctx, constant.ContextKeyLocalCountTokens)
	if isLocalCountTokens {
		adminInfo["local_count_tokens"] = isLocalCountTokens
	}

	AppendChannelAffinitySessionKeyAdminInfo(ctx, adminInfo)
	AppendChannelAffinityAdminInfo(ctx, adminInfo)
	AppendSessionGroupFailoverAdminInfo(ctx, adminInfo)
	AppendRuleAutoGroupAdminInfo(ctx, adminInfo)

	other["admin_info"] = adminInfo
	appendRequestPath(ctx, relayInfo, other)
	appendRequestConversionChain(relayInfo, other)
	appendFinalRequestFormat(relayInfo, other)
	AppendRelayTransportInfo(relayInfo, other)
	appendBillingInfo(relayInfo, other)
	appendParamOverrideInfo(relayInfo, other)
	appendStreamStatus(relayInfo, other)
	AppendRelayTimingInfo(ctx, relayInfo, other)
	return other
}

func AppendRelayTransportInfo(relayInfo *relaycommon.RelayInfo, other map[string]interface{}) {
	if relayInfo == nil || other == nil {
		return
	}
	// Responses WebSocket rounds stream implicitly, without a stream field.
	if usage := relayInfo.ResponsesUsageInfo; usage != nil && usage.HasCompactionTrigger &&
		(relayInfo.IsStream || relayInfo.Transport == types.RelayTransportWebSocket) {
		other["native_compaction_v2"] = true
	}
	if relayInfo.Transport == types.RelayTransportWebSocket {
		other["ws"] = true
		if relayInfo.ResponsesWebSocketWarmup {
			other["ws_warmup"] = true
		}
	}
	if relayInfo.UpstreamTransport == types.RelayTransportWebSocket {
		other["upstream_ws"] = true
	}
}

func appendParamOverrideInfo(relayInfo *relaycommon.RelayInfo, other map[string]interface{}) {
	if relayInfo == nil || other == nil || len(relayInfo.ParamOverrideAudit) == 0 {
		return
	}
	other["po"] = relayInfo.ParamOverrideAudit
}

func appendStreamStatus(relayInfo *relaycommon.RelayInfo, other map[string]interface{}) {
	if relayInfo == nil || other == nil || !relayInfo.IsStream || relayInfo.StreamStatus == nil {
		return
	}
	ss := relayInfo.StreamStatus
	status := "ok"
	if !ss.IsNormalEnd() || ss.HasErrors() {
		status = "error"
	}
	streamInfo := map[string]interface{}{
		"status":     status,
		"end_reason": string(ss.EndReason),
	}
	if ss.EndError != nil {
		streamInfo["end_error"] = ss.EndError.Error()
	}
	if ss.ErrorCount > 0 {
		streamInfo["error_count"] = ss.ErrorCount
		messages := make([]string, 0, len(ss.Errors))
		for _, e := range ss.Errors {
			messages = append(messages, e.Message)
		}
		streamInfo["errors"] = messages
	}
	other["stream_status"] = streamInfo
}

func appendBillingInfo(relayInfo *relaycommon.RelayInfo, other map[string]interface{}) {
	if relayInfo == nil || other == nil {
		return
	}
	if snap := relayInfo.TieredBillingSnapshot; snap != nil && snap.BillingMode == "tiered_expr" {
		other["billing_mode"] = "tiered_expr"
		other["expr_b64"] = base64.StdEncoding.EncodeToString([]byte(snap.ExprString))
		other["billing_expr_hash"] = snap.ExprHash
		other["estimated_tier"] = snap.EstimatedTier
		other["estimated_quota_before_group"] = snap.EstimatedQuotaBeforeGroup
		other["estimated_quota_after_group"] = snap.EstimatedQuotaAfterGroup
		if snap.Group != "" {
			other["billing_group"] = snap.Group
		}
		if snap.EstimatedTier != "" {
			other["matched_tier"] = snap.EstimatedTier
		}
	}
	if relayInfo.ChannelMeta != nil && relayInfo.ChannelMeta.ChannelType == constant.ChannelTypeOpenAI {
		multiplier := relayInfo.GetServiceTierBillingMultiplier()
		serviceTier := "default"
		if multiplier > 1 {
			serviceTier = relaycommon.OpenAIBillingServiceTier(relayInfo.ServiceTier)
		}
		other["service_tier"] = serviceTier
		other["service_tier_multiplier"] = multiplier
	}
	// billing_source: "wallet" or "subscription"
	if relayInfo.BillingSource != "" {
		other["billing_source"] = relayInfo.BillingSource
	}
	if relayInfo.UserSetting.BillingPreference != "" {
		other["billing_preference"] = relayInfo.UserSetting.BillingPreference
	}
	if relayInfo.BillingSource == "subscription" {
		if relayInfo.SubscriptionId != 0 {
			other["subscription_id"] = relayInfo.SubscriptionId
		}
		if relayInfo.SubscriptionPreConsumed > 0 {
			other["subscription_pre_consumed"] = relayInfo.SubscriptionPreConsumed
		}
		// post_delta: settlement delta applied after actual usage is known (can be negative for refund)
		if relayInfo.SubscriptionPostDelta != 0 {
			other["subscription_post_delta"] = relayInfo.SubscriptionPostDelta
		}
		if relayInfo.SubscriptionPlanId != 0 {
			other["subscription_plan_id"] = relayInfo.SubscriptionPlanId
		}
		if relayInfo.SubscriptionPlanTitle != "" {
			other["subscription_plan_title"] = relayInfo.SubscriptionPlanTitle
		}
		// Compute "this request" subscription consumed + remaining
		consumed := relayInfo.SubscriptionPreConsumed + relayInfo.SubscriptionPostDelta
		usedFinal := relayInfo.SubscriptionAmountUsedAfterPreConsume + relayInfo.SubscriptionPostDelta
		if consumed < 0 {
			consumed = 0
		}
		if usedFinal < 0 {
			usedFinal = 0
		}
		if relayInfo.SubscriptionAmountTotal > 0 {
			remain := relayInfo.SubscriptionAmountTotal - usedFinal
			if remain < 0 {
				remain = 0
			}
			other["subscription_total"] = relayInfo.SubscriptionAmountTotal
			other["subscription_used"] = usedFinal
			other["subscription_remain"] = remain
		}
		if consumed > 0 {
			other["subscription_consumed"] = consumed
		}
		// Wallet quota is not deducted when billed from subscription.
		other["wallet_quota_deducted"] = 0
	}
}

func appendRequestConversionChain(relayInfo *relaycommon.RelayInfo, other map[string]interface{}) {
	if relayInfo == nil || other == nil {
		return
	}
	if len(relayInfo.RequestConversionChain) == 0 {
		return
	}
	chain := make([]string, 0, len(relayInfo.RequestConversionChain))
	for _, f := range relayInfo.RequestConversionChain {
		switch f {
		case types.RelayFormatOpenAI:
			chain = append(chain, "OpenAI Compatible")
		case types.RelayFormatClaude:
			chain = append(chain, "Claude Messages")
		case types.RelayFormatGemini:
			chain = append(chain, "Google Gemini")
		case types.RelayFormatOpenAIResponses:
			chain = append(chain, "OpenAI Responses")
		default:
			chain = append(chain, string(f))
		}
	}
	if len(chain) == 0 {
		return
	}
	other["request_conversion"] = chain
}

func appendFinalRequestFormat(relayInfo *relaycommon.RelayInfo, other map[string]interface{}) {
	if relayInfo == nil || other == nil {
		return
	}
	if relayInfo.GetFinalRequestRelayFormat() == types.RelayFormatClaude {
		// claude indicates the final upstream request format is Claude Messages.
		// Frontend log rendering uses this to keep the original Claude input display.
		other["claude"] = true
	}
}

func GenerateWssOtherInfo(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, usage *dto.RealtimeUsage, modelRatio, groupRatio, completionRatio, audioRatio, audioCompletionRatio, modelPrice, userGroupRatio float64) map[string]interface{} {
	info := GenerateTextOtherInfo(ctx, relayInfo, modelRatio, groupRatio, completionRatio, 0, 0.0, modelPrice, userGroupRatio)
	info["audio_input"] = usage.InputTokenDetails.AudioTokens
	info["audio_output"] = usage.OutputTokenDetails.AudioTokens
	info["text_input"] = usage.InputTokenDetails.TextTokens
	info["text_output"] = usage.OutputTokenDetails.TextTokens
	info["audio_ratio"] = audioRatio
	info["audio_completion_ratio"] = audioCompletionRatio
	return info
}

func GenerateAudioOtherInfo(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, usage *dto.Usage, modelRatio, groupRatio, completionRatio, audioRatio, audioCompletionRatio, modelPrice, userGroupRatio float64) map[string]interface{} {
	info := GenerateTextOtherInfo(ctx, relayInfo, modelRatio, groupRatio, completionRatio, 0, 0.0, modelPrice, userGroupRatio)
	info["audio"] = true
	info["audio_input"] = usage.PromptTokensDetails.AudioTokens
	info["audio_output"] = usage.CompletionTokenDetails.AudioTokens
	info["text_input"] = usage.PromptTokensDetails.TextTokens
	info["text_output"] = usage.CompletionTokenDetails.TextTokens
	info["audio_ratio"] = audioRatio
	info["audio_completion_ratio"] = audioCompletionRatio
	return info
}

func GenerateClaudeOtherInfo(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, modelRatio, groupRatio, completionRatio float64,
	cacheTokens int, cacheRatio float64,
	cacheCreationTokens int, cacheCreationRatio float64,
	cacheCreationTokens5m int, cacheCreationRatio5m float64,
	cacheCreationTokens1h int, cacheCreationRatio1h float64,
	modelPrice float64, userGroupRatio float64) map[string]interface{} {
	info := GenerateTextOtherInfo(ctx, relayInfo, modelRatio, groupRatio, completionRatio, cacheTokens, cacheRatio, modelPrice, userGroupRatio)
	info["claude"] = true
	info["cache_creation_tokens"] = cacheCreationTokens
	info["cache_creation_ratio"] = cacheCreationRatio
	if cacheCreationTokens5m != 0 {
		info["cache_creation_tokens_5m"] = cacheCreationTokens5m
		info["cache_creation_ratio_5m"] = cacheCreationRatio5m
	}
	if cacheCreationTokens1h != 0 {
		info["cache_creation_tokens_1h"] = cacheCreationTokens1h
		info["cache_creation_ratio_1h"] = cacheCreationRatio1h
	}
	return info
}

func GenerateMjOtherInfo(relayInfo *relaycommon.RelayInfo, priceData types.PriceData) map[string]interface{} {
	other := make(map[string]interface{})
	if relayInfo.TrafficFee != nil {
		other["traffic_fee"] = relayInfo.TrafficFee
	}
	other["model_price"] = priceData.ModelPrice
	other["group_ratio"] = priceData.GroupRatioInfo.GroupRatio
	appendGroupPricingSnapshot(other, priceData.GroupRatioInfo)
	if priceData.GroupRatioInfo.HasSpecialRatio {
		other["user_group_ratio"] = priceData.GroupRatioInfo.GroupSpecialRatio
	}
	appendRequestPath(nil, relayInfo, other)
	AppendRelayTimingInfo(nil, relayInfo, other)
	return other
}

// Preserve the price inputs alongside the billed group_ratio, even for zero rates.
func appendGroupPricingSnapshot(other map[string]interface{}, group types.GroupRatioInfo) {
	if group.OriginalGroupRatio != nil {
		other["original_group_ratio"] = *group.OriginalGroupRatio
	}
	if group.SubscriptionModelRatio != nil && *group.SubscriptionModelRatio != 1 {
		other["subscription_model_ratio"] = *group.SubscriptionModelRatio
	}
	if group.TimedRatio != nil {
		other["timed_group_ratio"] = group.TimedRatio
	}
}
