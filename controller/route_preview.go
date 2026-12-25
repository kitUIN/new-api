package controller

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/routing"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

func GetRoutingStats(c *gin.Context) { common.ApiSuccess(c, routing.Stats()) }

// PreviewRoute samples a single authorized draw, without key rotation, session
// writes, admission, billing or an upstream connection. No arbitrary request
// headers, prompts or bearer tokens are accepted by this administrative API.
func PreviewRoute(c *gin.Context) {
	var input struct {
		TokenID   int    `json:"token_id"`
		Model     string `json:"model"`
		SessionID string `json:"session_id"`
		Client    string `json:"client"`
	}
	if err := common.DecodeJson(c.Request.Body, &input); err != nil || input.TokenID <= 0 || strings.TrimSpace(input.Model) == "" || len(input.Model) > 255 || len(input.SessionID) > 64 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请提供有效的令牌编号和模型名"})
		return
	}
	token, userGroup, err := model.GetRoutePreviewInputs(input.TokenID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	group, err := service.TokenRouteEntry(token, userGroup, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if token.ModelLimitsEnabled && !token.GetModelLimitsMap()[ratio_setting.FormatMatchingModelName(input.Model)] {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "令牌未允许该模型"})
		return
	}
	req, _ := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, "/v1/responses", http.NoBody)
	switch input.Client {
	case "", "default":
	case "codex":
		req.Header.Set("User-Agent", "codex-cli")
	case "claude_code":
		req.Header.Set("User-Agent", "claude-code")
	default:
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "不支持的客户端类型"})
		return
	}
	sim := &gin.Context{Request: req}
	defer common.CleanupBodyStorage(sim)
	common.SetContextKey(sim, constant.ContextKeyUserGroup, userGroup)
	common.SetContextKey(sim, constant.ContextKeyUsingGroup, group)
	if err := middleware.SetupContextForToken(sim, token); err != nil {
		common.ApiError(c, err)
		return
	}
	route := routing.Begin(sim, userGroup, group, input.Model)
	route.Preview = true
	override, err := service.PreviewSessionRoute(sim, input.SessionID, input.Model, token)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	channel, _, err := service.PlanInitialRoute(sim, input.Model, override)
	if err == nil && channel != nil {
		if service.IsChannelBlockedForRequest(sim, channel) {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "固定渠道不可用"})
			return
		}
		info := &relaycommon.RelayInfo{OriginModelName: input.Model, TokenGroup: route.Decision.Selector, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: input.Model}}
		sim.Set("model_mapping", channel.GetModelMapping())
		if err = helper.ModelMappedHelper(sim, info, nil); err == nil {
			if setting.ModelRequestRateLimitEnabled && setting.HasGroupRateLimits() {
				route.Decision.RateLimitGroup = service.RouteRateLimitGroup(route.Decision)
			}
			service.NewRelayAttempts(sim, info)
		}
	}
	groups, channels := model.AdminRouteTrace(sim)
	result := gin.H{"route": route, "group_route": groups, "channel_route": channels}
	if err != nil || channel == nil {
		message := "没有可用渠道"
		if err != nil {
			message = err.Error()
		}
		c.JSON(http.StatusOK, gin.H{"success": false, "message": message, "data": result})
		return
	}
	result["ratio"] = ratio_setting.ResolveGroupRatioAt(userGroup, route.Decision.ActualGroup, routing.Now(sim))
	common.ApiSuccess(c, result)
}
