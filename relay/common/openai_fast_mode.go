package common

import (
	"strings"

	rootcommon "github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/model_setting"

	"github.com/gin-gonic/gin"
)

const (
	OpenAIFastModeBillingMultiplier      = 2.5
	OpenAIUltrafastModeBillingMultiplier = 8.0
)

func SupportsOpenAIServiceTierBilling(channelType int) bool {
	return channelType == constant.ChannelTypeOpenAI || channelType == constant.ChannelTypeCodex
}

func normalizeServiceTier(tier string) string {
	return strings.ToLower(strings.TrimSpace(tier))
}

func OpenAIBillingServiceTier(tier string) string {
	switch normalizeServiceTier(tier) {
	case "fast", "priority":
		return "fast"
	case "ultrafast":
		return "ultrafast"
	default:
		return "default"
	}
}

func serviceTierFromRequest(request dto.Request) string {
	switch req := request.(type) {
	case *dto.GeneralOpenAIRequest:
		if req == nil || len(req.ServiceTier) == 0 {
			return ""
		}
		var tier string
		if err := rootcommon.Unmarshal(req.ServiceTier, &tier); err != nil {
			return ""
		}
		return normalizeServiceTier(tier)
	case *dto.OpenAIResponsesRequest:
		if req == nil {
			return ""
		}
		return normalizeServiceTier(req.ServiceTier)
	case *dto.OpenAIResponsesCompactionRequest:
		if req == nil {
			return ""
		}
		return normalizeServiceTier(req.ServiceTier)
	default:
		return ""
	}
}

// A WebSocket round has its own StartTime. Use the same instant for pricing,
// conversion and retries even when a scheduled change falls between them.
func (info *RelayInfo) channelSettingsAtStart(c *gin.Context) dto.ChannelOtherSettings {
	settings, _ := rootcommon.GetContextKeyType[dto.ChannelOtherSettings](c, constant.ContextKeyChannelOtherSetting)
	return settings.WithServiceTierAt(info.StartTime.Unix())
}

// RefreshOpenAIFastModeBilling keeps billing aligned with the request that can
// actually reach upstream. A filtered service_tier must not affect billing.
func (info *RelayInfo) RefreshOpenAIFastModeBilling(c *gin.Context) {
	if info == nil {
		return
	}

	info.ForcedServiceTier = ""
	info.ServiceTierPassthroughEnabled = false
	info.ServiceTierBillingMultiplier = 1
	if c == nil {
		return
	}

	channelSetting, _ := rootcommon.GetContextKeyType[dto.ChannelSettings](c, constant.ContextKeyChannelSetting)
	channelOtherSetting := info.channelSettingsAtStart(c)
	mode := channelOtherSetting.ResolveServiceTierMode(model_setting.GetGlobalSettings().PassThroughRequestEnabled || channelSetting.PassThroughBodyEnabled)
	info.ServiceTierPassthroughEnabled = mode == dto.ServiceTierPassthrough
	if mode.IsForced() {
		// Keep the client tier intact for a retry on a different channel.
		switch info.Request.(type) {
		case *dto.GeneralOpenAIRequest, *dto.OpenAIResponsesRequest, *dto.OpenAIResponsesCompactionRequest, *dto.ClaudeRequest:
			info.ForcedServiceTier = string(mode)
		}
		return
	}

	channelType := rootcommon.GetContextKeyInt(c, constant.ContextKeyChannelType)
	if !SupportsOpenAIServiceTierBilling(channelType) || !info.ServiceTierPassthroughEnabled {
		return
	}
	switch OpenAIBillingServiceTier(info.ServiceTier) {
	case "fast":
		info.ServiceTierBillingMultiplier = OpenAIFastModeBillingMultiplier
	case "ultrafast":
		info.ServiceTierBillingMultiplier = OpenAIUltrafastModeBillingMultiplier
	}
}

func (info *RelayInfo) GetServiceTierBillingMultiplier() float64 {
	if info == nil || info.ServiceTierBillingMultiplier <= 0 {
		return 1
	}
	return info.ServiceTierBillingMultiplier
}

func (info *RelayInfo) ShouldStripServiceTierFromBillingInput() bool {
	if info == nil {
		return false
	}
	return info.ForcedServiceTier != "" || (info.ServiceTier != "" &&
		(!info.ServiceTierPassthroughEnabled || info.GetServiceTierBillingMultiplier() > 1))
}
