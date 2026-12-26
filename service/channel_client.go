package service

import (
	"fmt"
	"github.com/QuantumNous/new-api/pkg/routing"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// IsClaudeCodeRequest recognizes client headers without inspecting user prompts.
func IsClaudeCodeRequest(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	for _, product := range strings.Fields(strings.ToLower(c.Request.UserAgent())) {
		name, _, _ := strings.Cut(product, "/")
		switch name {
		case "claude-cli", "claude-code", "claudecode":
			return true
		}
	}
	// Some proxies replace User-Agent but retain Claude Code's application and
	// beta headers. Neither a generic CLI marker nor an SDK header alone suffices.
	if strings.EqualFold(strings.TrimSpace(c.GetHeader("X-App")), "cli") {
		for _, value := range c.Request.Header.Values("Anthropic-Beta") {
			for _, beta := range strings.Split(value, ",") {
				if strings.HasPrefix(strings.ToLower(strings.TrimSpace(beta)), "claude-code-") {
					return true
				}
			}
		}
	}
	return false
}

// IsCodexRequest recognizes Codex products and their forwarded originator header.
func IsCodexRequest(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	isCodexProduct := func(name string) bool {
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "codex", "codex-cli", "codex_cli_rs", "codex_exec", "codex_vscode", "codex_desktop", "codex_app", "codex cli":
			return true
		}
		return false
	}
	for _, product := range strings.Fields(c.Request.UserAgent()) {
		name, _, _ := strings.Cut(product, "/")
		if isCodexProduct(name) {
			return true
		}
	}
	for _, originator := range c.Request.Header.Values("Originator") {
		if isCodexProduct(originator) {
			return true
		}
	}
	return false
}

// Exclusions survive channel-level retries, including sibling channels.
func ExcludeOpenAIAccount(c *gin.Context, id int) {
	if c != nil && id > 0 {
		c.Set(fmt.Sprintf("skip_openai_account_%d", id), true)
	}
}

func OpenAIAccountExcluded(c *gin.Context, id int) bool {
	return c != nil && id > 0 && c.GetBool(fmt.Sprintf("skip_openai_account_%d", id))
}

func IsChannelBlockedForRequest(c *gin.Context, channel *model.Channel) bool {
	if channel == nil {
		return false
	}
	blocked, _ := channelRestriction(c, channel)
	return blocked
}

func channelRestriction(c *gin.Context, channel *model.Channel) (blocked, quota bool) {
	// Eligibility checks (including preview) are read-only. GetOtherSettings
	// also repairs malformed channel records, which must not happen here.
	var settings dto.ChannelOtherSettings
	if channel.OtherSettings != "" && common.UnmarshalJsonStr(channel.OtherSettings, &settings) != nil {
		return true, false
	}
	if !channel.HasEnabledKey() || ChannelAccessDenial(c, settings) != "" || OpenAIAccountExcluded(c, channel.OpenAIAccountID) {
		return true, false
	}
	if channel.OpenAIAccountID <= 0 {
		return false, false
	}
	blocked, limit := model.OpenAIAccountRestriction(channel.OpenAIAccountID, ExistingOAuthSession(c, channel.Id))
	if limit.Until > 0 {
		recordQuotaLimit(c, limit)
	}
	return blocked, limit.Until > 0
}

// ChannelAccessDenial is shared by candidate selection and fixed routes. Only
// the authenticated user ID counts, never the optional user in a relay body.
func ChannelAccessDenial(c *gin.Context, settings dto.ChannelOtherSettings) types.ErrorCode {
	if c != nil && settings.IsUserDisabled(common.GetContextKeyInt(c, constant.ContextKeyUserId)) {
		return types.ErrorCodeUserNotAllowed
	}
	rules := settings.GetClientRestrictions()
	if rules == (dto.ChannelClientRestrictions{}) || !isClientBlocked(c, rules) {
		return ""
	}
	if settings.ClientRestrictions == nil && settings.DisableClaudeCode {
		return types.ErrorCodeClaudeCodeNotAllowed
	}
	return types.ErrorCodeClientNotAllowed
}

func isClientBlocked(c *gin.Context, rules dto.ChannelClientRestrictions) bool {
	isCodex, isClaudeCode := IsCodexRequest(c), IsClaudeCodeRequest(c)
	// A deny rule wins when a request advertises both client identities.
	if (isCodex && rules.Codex == dto.ChannelClientAccessDeny) ||
		(isClaudeCode && rules.ClaudeCode == dto.ChannelClientAccessDeny) {
		return true
	}
	onlyCodex := rules.Codex == dto.ChannelClientAccessAllowOnly
	onlyClaudeCode := rules.ClaudeCode == dto.ChannelClientAccessAllowOnly
	return (onlyCodex || onlyClaudeCode) && !(onlyCodex && isCodex || onlyClaudeCode && isClaudeCode)
}

// Access restrictions are permanent for this selection, unlike failed-channel
// exclusions, which retry logic may release after exhausting other candidates.
func getRandomChannelForRequest(c *gin.Context, group, modelName string, retry int, excludedChannelIDs []int) (*model.Channel, error) {
	channel, step, err := selectChannelForRequest(c, group, modelName, retry, excludedChannelIDs)
	if channel != nil && err == nil {
		step.Record(c)
	}
	return channel, err
}

// Overflow may inspect several candidates and then queue on the original one.
// Keep speculative draws out of the request's route trace.
func selectChannelForRequest(c *gin.Context, group, modelName string, retry int, excludedChannelIDs []int) (*model.Channel, model.ChannelRouteStep, error) {
	excluded := append([]int(nil), excludedChannelIDs...)
	for {
		channel, step, err := model.SelectChannelWithDraw(group, modelName, retry, excluded, routing.Draw(c))
		if err != nil || channel == nil {
			return channel, step, err
		}
		if !IsChannelBlockedForRequest(c, channel) {
			step.Blocked = len(excluded) - len(excludedChannelIDs)
			return channel, step, nil
		}
		excluded = append(excluded, channel.Id)
	}
}
