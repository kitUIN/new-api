package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/codex"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// Keep account authorization separate from channel editing and key generation.
const accountOAuthFlow = -1

func StartOpenAIAccountOAuth(c *gin.Context) {
	startCodexOAuthWithChannelID(c, accountOAuthFlow)
}

func consumeAccountOAuth(c *gin.Context, callback string) (string, string, error) {
	code, state, err := parseCodexAuthorizationInput(callback)
	if err != nil || code == "" || state == "" {
		return "", "", errors.New("请粘贴包含 code 和 state 的完整回调地址")
	}
	session := sessions.Default(c)
	key := func(field string) string { return codexOAuthSessionKey(accountOAuthFlow, field) }
	expected, _ := session.Get(key("state")).(string)
	verifier, _ := session.Get(key("verifier")).(string)
	created, _ := session.Get(key("created_at")).(int64)
	if expected != state || verifier == "" || time.Since(time.Unix(created, 0)) > 30*time.Minute {
		return "", "", errors.New("授权会话已过期或不匹配，请重新发起授权")
	}
	for _, field := range []string{"state", "verifier", "created_at"} {
		session.Delete(key(field))
	}
	if err = session.Save(); err != nil {
		return "", "", errors.New("无法保存授权会话")
	}
	return code, verifier, nil
}

func CompleteOpenAIAccountOAuth(c *gin.Context) {
	var req struct {
		Input string `json:"input"`
		Name  string `json:"name"`
		service.OpenAIProxyChoice
		AccountID int `json:"id"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if c.ShouldBindJSON(&req) != nil {
		common.ApiErrorMsg(c, "无效的授权请求")
		return
	}
	if utf8.RuneCountInString(req.Name) > 128 || req.AccountID < 0 {
		common.ApiErrorMsg(c, "请检查账号名称和 ID")
		return
	}
	code, verifier, err := consumeAccountOAuth(c, req.Input)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	a, err := service.AuthorizeOpenAIAccount(service.CodexRequestContext(c.Request), req.AccountID, req.Name, req.OpenAIProxyChoice, code, verifier)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"id": a.ID})
}

func ListOpenAIAccounts(c *gin.Context) {
	accounts, err := service.ListOpenAIAccounts(c.Request.Context(), c.Query("include_stats") != "false")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"accounts": accounts, "codex_models": codex.ModelList})
}

func GetOpenAIAccountWindowStats(c *gin.Context) {
	stats, err := service.OpenAIAccountWindowStats(c.Request.Context())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, stats)
}

func localAccountID(c *gin.Context) int {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "无效的账号 ID")
		return 0
	}
	return id
}

func DeleteOpenAIAccount(c *gin.Context) {
	if id := localAccountID(c); id > 0 {
		if err := model.DeleteOpenAIAccount(id); err != nil {
			common.ApiError(c, err)
			return
		}
		common.ApiSuccess(c, nil)
	}
}

func RefreshOpenAIAccount(c *gin.Context) {
	if id := localAccountID(c); id > 0 {
		if _, err := service.RefreshOpenAIAccount(service.CodexRequestContext(c.Request), id); err != nil {
			common.ApiError(c, err)
			return
		}
		common.ApiSuccess(c, nil)
	}
}

func GetOpenAIAccountUsage(c *gin.Context) {
	if id := localAccountID(c); id > 0 {
		openAIUsage(c, id)
	}
}

func GetOpenAIAccountModels(c *gin.Context) {
	id := localAccountID(c)
	if id == 0 {
		return
	}
	models, err := service.FetchCodexChannelModelsWithContext(service.CodexRequestContext(c.Request), &model.Channel{
		Type:            constant.ChannelTypeCodex,
		OpenAIAccountID: id,
	})
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": fmt.Sprintf("获取 Codex 模型失败: %s", err.Error()),
		})
		return
	}
	common.ApiSuccess(c, models)
}

func openAIUsage(c *gin.Context, id int) {
	status, body, err := service.OpenAIAccountUsage(service.CodexRequestContext(c.Request), id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var data map[string]any
	if status/100 != 2 || common.Unmarshal(body, &data) != nil || data == nil {
		common.ApiErrorMsg(c, "获取账号用量失败，OpenAI HTTP "+strconv.Itoa(status))
		return
	}
	usage := gin.H{}
	quota := service.OpenAIAccountQuota(c.Request.Context(), id, body)
	usage["rate_limit_reset_credits"] = quota.Cards
	usage["balance"] = quota.Balance
	for _, field := range []string{"account_id", "email", "user_id", "plan_type", "rate_limit", "additional_rate_limits"} {
		if value, ok := data[field]; ok {
			usage[field] = value
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "upstream_status": status, "data": usage})
}

func CreateOpenAIAccountChannel(c *gin.Context) {
	id := localAccountID(c)
	if id == 0 {
		return
	}
	var req struct {
		Name                       string   `json:"name"`
		Models                     []string `json:"models"`
		ConcurrencyLimit           *int     `json:"concurrency_limit"`
		SupportsResponsesWebSocket *bool    `json:"supports_responses_websocket"`
		UseResponsesWebSocket      *bool    `json:"use_responses_websocket"`
		ReuseResponsesWebSocket    *bool    `json:"reuse_responses_websocket"`
	}
	if c.ShouldBindJSON(&req) != nil || strings.TrimSpace(req.Name) == "" || utf8.RuneCountInString(req.Name) > 128 || len(req.Models) == 0 || len(req.Models) > 500 {
		common.ApiErrorMsg(c, "请填写渠道名称和模型")
		return
	}
	models := make([]string, 0, len(req.Models))
	seen := map[string]bool{}
	for _, name := range req.Models {
		name = strings.TrimSpace(name)
		if name == "" || len(name) > 255 || strings.ContainsAny(name, ",\n\r") {
			common.ApiErrorMsg(c, "模型名称无效")
			return
		}
		if !seen[name] {
			models = append(models, name)
			seen[name] = true
		}
	}
	channels := []model.Channel{{
		Name: strings.TrimSpace(req.Name), Type: constant.ChannelTypeCodex, OpenAIAccountID: id,
		Models: strings.Join(models, ","), CreatedTime: common.GetTimestamp(), ConcurrencyLimit: req.ConcurrencyLimit,
	}}
	channels[0].SetSetting(dto.ChannelSettings{RequestBodyCompression: "zstd"})
	channels[0].SetOtherSettings(dto.ChannelOtherSettings{
		AllowServiceTier:           true,
		SupportsResponsesWebSocket: req.SupportsResponsesWebSocket,
		UseResponsesWebSocket:      req.UseResponsesWebSocket != nil && *req.UseResponsesWebSocket,
		ReuseResponsesWebSocket:    req.ReuseResponsesWebSocket,
	})
	if err := validateChannel(&channels[0], false); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.BatchInsertChannels(channels); err != nil {
		common.ApiError(c, err)
		return
	}
	model.InitChannelCache()
	common.ApiSuccess(c, gin.H{"id": channels[0].Id})
}

func ConfigureOpenAIQuota(c *gin.Context) {
	id := localAccountID(c)
	if id == 0 {
		return
	}
	var input struct {
		Limit       *int `json:"quota_percent"`
		NewSessions *int `json:"new_session_percent"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if common.DecodeJson(c.Request.Body, &input) != nil || input.Limit == nil || input.NewSessions == nil {
		common.ApiErrorMsg(c, "请提交完整的账号用量限制")
		return
	}
	if err := model.ConfigureOpenAIQuota(id, *input.Limit, *input.NewSessions); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func SetOpenAIAccountConcurrency(c *gin.Context) {
	id := localAccountID(c)
	if id == 0 {
		return
	}
	var input struct {
		Limit *int `json:"concurrency_limit"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if c.ShouldBindJSON(&input) != nil || input.Limit == nil || *input.Limit < -1 || *input.Limit > 100000000 {
		common.ApiErrorMsg(c, "无效的账号并发上限")
		return
	}
	if err := model.SetOpenAIConcurrency(id, *input.Limit); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func ConfigureOpenAIReset(c *gin.Context) {
	id := localAccountID(c)
	if id == 0 {
		return
	}
	var input struct {
		Version     *int64   `json:"version"`
		FiveHour    *float64 `json:"five_hour"`
		SevenDay    *float64 `json:"seven_day"`
		ScheduledAt *int64   `json:"scheduled_at"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if c.ShouldBindJSON(&input) != nil || input.Version == nil || input.FiveHour == nil || input.SevenDay == nil || input.ScheduledAt == nil {
		common.ApiErrorMsg(c, "请提交完整的重置卡设置")
		return
	}
	if err := service.ConfigureOpenAIReset(id, model.OpenAIReset{
		Version: *input.Version, FiveHour: *input.FiveHour, SevenDay: *input.SevenDay, ScheduledAt: *input.ScheduledAt,
	}); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func UseOpenAIResetCard(c *gin.Context) {
	id := localAccountID(c)
	if id == 0 {
		return
	}
	var input struct {
		Version *int64 `json:"version"`
		Confirm bool   `json:"confirm"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if c.ShouldBindJSON(&input) != nil || input.Version == nil || !input.Confirm {
		common.ApiErrorMsg(c, "请确认使用一张重置卡")
		return
	}
	result, err := service.UseOpenAIResetCard(c.Request.Context(), id, *input.Version)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, result)
}

func SetOpenAIUsageGroups(c *gin.Context) {
	id := localAccountID(c)
	if id == 0 {
		return
	}
	var input struct {
		Groups []string `json:"groups"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	if c.ShouldBindJSON(&input) != nil || input.Groups == nil {
		common.ApiErrorMsg(c, "无效的分组")
		return
	}
	if err := service.SetUpstreamAccountGroups(0, id, input.Groups); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
