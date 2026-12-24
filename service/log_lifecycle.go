package service

import (
	"net/http"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

func BeginRelayLog(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	other := make(map[string]interface{})
	appendRequestPath(c, info, other)
	AppendRelayTransportInfo(info, other)
	admin := make(map[string]interface{})
	AppendChannelAffinitySessionKeyAdminInfo(c, admin)
	other["admin_info"] = admin
	return model.BeginRequestLog(c, info, other)
}

// BeginRoutedRelay owns reservation -> binding -> durable session claim ->
// admission. Transport-specific channel binding stays in middleware.
func BeginRoutedRelay(c *gin.Context, info *relaycommon.RelayInfo, bind func(*gin.Context, *model.Channel, string) *types.NewAPIError) *types.NewAPIError {
	channel, err := ReserveGroupRoute(c, info)
	if err != nil {
		return err
	}
	if channel != nil {
		if err := bind(c, channel, info.OriginModelName); err != nil {
			return err
		}
	}
	if !info.IsCountTokens {
		if err := ClaimRelaySessionRoute(c); err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeGetChannelFailed, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
		}
	}
	return BeginRelayLog(c, info)
}

// FinishRelay is the common terminal path for HTTP, tasks and WS rounds.
// A settled session ignores Refund. An interrupted billable round must post
// its actual usage before reaching this fallback.
func FinishRelay(c *gin.Context, info *relaycommon.RelayInfo, apiErr *types.NewAPIError, refund bool) {
	defer model.FinishRequestLog(c, info, apiErr)
	if refund && info != nil && info.Billing != nil {
		info.Billing.Refund(c)
	}
}

func FinishHTTPRelay(c *gin.Context, info *relaycommon.RelayInfo, apiErr *types.NewAPIError, attempted bool) *types.NewAPIError {
	if !attempted || apiErr == nil {
		FinishRelay(c, info, apiErr, false)
		return apiErr
	}
	apiErr = NormalizeViolationFeeError(apiErr)
	defer model.FinishRequestLog(c, info, apiErr)
	if info.ChannelMeta != nil && info.CodexInterruptedUsage != nil {
		PostTextConsumeQuota(c, info, info.CodexInterruptedUsage, []string{"OpenAI 中断回合，按上游用量结算"})
	} else if info.Billing != nil {
		info.Billing.Refund(c)
	}
	ChargeViolationFeeIfNeeded(c, info, apiErr)
	return apiErr
}
