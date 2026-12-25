package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/tidwall/gjson"
)

func isRevokedOpenAIToken(code string) bool {
	return code == "token_revoked" || code == "token_invalidated"
}

// Only the access token actually rejected by the upstream may put an account
// on hold. A request can finish after another worker has already refreshed it.
func RejectOpenAIAccountToken(id int, relayKey, code string) {
	if id <= 0 {
		return
	}
	rejected, err := parseCodexOAuthKey(relayKey)
	if err != nil {
		return
	}
	a, err := model.GetOpenAIAccount(id)
	if err != nil || a.ReauthRequired || a.AccountID != rejected.AccountID {
		return
	}
	current, err := decryptOpenAICredential(a)
	if err != nil || current.AccessToken != rejected.AccessToken {
		return
	}
	revoked := isRevokedOpenAIToken(code)
	if !revoked && a.RetryAfter > time.Now().Unix() {
		return
	}
	if model.RejectOpenAICredential(a, revoked) != nil {
		common.SysError("保存 OpenAI 账号授权状态失败")
	}
}

// Persist a rotating token before these optional network operations. A slow
// metadata endpoint must never keep a refresh lease or overwrite newer data.
func syncOpenAIAccountDetails(ctx context.Context, a *model.OpenAIAccount, access, proxy string) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	client, err := getCodexOAuthHTTPClient(proxy)
	if err != nil {
		return
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	request := func(method, path string, result any) bool {
		call, stop := context.WithTimeout(ctx, 4*time.Second)
		defer stop()
		req, err := http.NewRequestWithContext(call, method, constant.ChannelBaseURLs[constant.ChannelTypeCodex]+"/backend-api/"+path, nil)
		if err != nil {
			return false
		}
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set("ChatGPT-Account-Id", a.AccountID)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Origin", "https://chatgpt.com")
		req.Header.Set("Referer", "https://chatgpt.com/")
		if method == http.MethodPatch {
			req.Header.Set("Sec-Fetch-Mode", "cors")
			req.Header.Set("Sec-Fetch-Site", "same-origin")
			req.Header.Set("Sec-Fetch-Dest", "empty")
		}
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			return false
		}
		if result == nil {
			return true
		}
		return common.DecodeJson(io.LimitReader(resp.Body, 1<<20), result) == nil
	}
	var check struct {
		Accounts map[string]json.RawMessage `json:"accounts"`
	}
	updated := request(http.MethodGet, "accounts/check/v4-2023-04-27", &check) && applyCodexEntitlement(a, check.Accounts)
	var sub struct {
		Plan      string `json:"plan_type"`
		Until     string `json:"active_until"`
		AccountID string `json:"account_id"`
	}
	if !updated && request(http.MethodGet, "subscriptions?account_id="+url.QueryEscape(a.AccountID), &sub) && (sub.AccountID == "" || sub.AccountID == a.AccountID) {
		if _, err := time.Parse(time.RFC3339, sub.Until); err == nil && len(sub.Until) <= 64 && (sub.Plan == "" || a.PlanType == "" || strings.EqualFold(a.PlanType, sub.Plan)) {
			a.SubscriptionExpiresAt = sub.Until
			if a.PlanType == "" && len(sub.Plan) <= 128 {
				a.PlanType = sub.Plan
			}
		}
	}
	if a.DisableTraining {
		a.PrivacyMode = "training_set_failed"
		if request(http.MethodPatch, "settings/account_user_setting?feature=training_allowed&value=false", nil) {
			a.PrivacyMode = "training_off"
		}
	}
	if model.UpdateOpenAIAccountDetails(a) != nil {
		common.SysError("更新 OpenAI 账号订阅及隐私状态失败")
	}
}

// accounts/check may contain both personal and team workspaces. Never take
// another workspace's expiry, even if that workspace is marked as default.
func applyCodexEntitlement(a *model.OpenAIAccount, accounts map[string]json.RawMessage) bool {
	for id, raw := range accounts {
		entry := gjson.ParseBytes(raw)
		account := entry.Get("account")
		if explicit := account.Get("account_id").Str; explicit != "" {
			id = explicit
		}
		if id != a.AccountID || id == "" || inactiveCodexWorkspace(entry) || inactiveCodexWorkspace(account) {
			continue
		}
		plan := account.Get("plan_type").Str
		if plan == "" {
			plan = entry.Get("entitlement.subscription_plan").Str
		}
		until := entry.Get("entitlement.expires_at").Str
		expires, err := time.Parse(time.RFC3339, until)
		if err != nil || !expires.After(time.Now()) || len(until) > 64 || len(plan) > 128 ||
			(a.PlanType != "" && plan != "" && !strings.EqualFold(a.PlanType, plan)) {
			continue
		}
		if a.PlanType == "" {
			a.PlanType = plan
		}
		a.SubscriptionExpiresAt = until
		return true
	}
	return false
}

func inactiveCodexWorkspace(node gjson.Result) bool {
	for _, field := range []string{"disabled", "is_disabled", "deactivated", "is_deactivated"} {
		if node.Get(field).Bool() {
			return true
		}
	}
	for _, field := range []string{"disabled_at", "deleted_at", "deactivated_at"} {
		if node.Get(field).Str != "" {
			return true
		}
	}
	for _, field := range []string{"status", "state"} {
		switch strings.ToLower(node.Get(field).Str) {
		case "disabled", "deleted", "deactivated", "inactive", "suspended":
			return true
		}
	}
	return false
}
