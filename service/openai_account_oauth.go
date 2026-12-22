package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/model"
)

func AuthorizeOpenAIAccount(ctx context.Context, id int, name string, choice OpenAIProxyChoice, code, verifier string, disableTraining *bool) (*model.OpenAIAccount, error) {
	a := &model.OpenAIAccount{}
	if id > 0 {
		existing, err := model.GetOpenAIAccount(id)
		if err != nil {
			return nil, err
		}
		a = existing
	}
	proxy, err := choice.resolve(a)
	if err != nil {
		return nil, err
	}
	result, err := ExchangeCodexAuthorizationCodeWithProxy(ctx, code, verifier, proxy)
	if err != nil {
		return nil, errors.New("OpenAI 授权码交换失败，请检查网络并重新授权")
	}
	if err = applyOpenAIAccountTokens(a, result, proxy); err != nil {
		return nil, err
	}
	a.Name = strings.TrimSpace(name)
	a.RefreshFailed = false
	a.RefreshUntil = 0
	a.ReauthRequired, a.RetryAfter = false, 0
	if disableTraining != nil {
		a.DisableTraining = *disableTraining
	}
	a.PrivacyMode = ""
	if err = model.SaveOpenAIAccount(a); err != nil {
		return nil, err
	}
	syncOpenAIAccountDetails(ctx, a, result.AccessToken, proxy)
	return a, nil
}

// Only consume metadata from token responses fetched directly from OpenAI.
// The ID token and access token may contain different subsets of the claims.
func applyOpenAIAccountTokens(a *model.OpenAIAccount, result *CodexOAuthTokenResult, proxy string) error {
	var accountID, userID, email, plan, subscriptionExpiry string
	for _, token := range []string{result.AccessToken, result.IDToken} {
		claims, ok := decodeJWTClaims(token)
		if !ok {
			continue
		}
		auth, _ := claims[codexJWTClaimPath].(map[string]any)
		profile, _ := claims["https://api.openai.com/profile"].(map[string]any)
		get := func(m map[string]any, field string) string {
			s, _ := m[field].(string)
			return strings.TrimSpace(s)
		}
		if id := get(auth, "chatgpt_account_id"); id != "" {
			if accountID != "" && id != accountID {
				return errors.New("OpenAI 返回了不一致的账号 ID")
			}
			accountID = id
		}
		if id := get(auth, "chatgpt_user_id"); id != "" {
			userID = id
		}
		if userID == "" {
			userID = get(auth, "user_id")
		}
		if value := get(profile, "email"); value != "" {
			email = value
		}
		if value := get(claims, "email"); value != "" {
			email = value
		}
		if value := get(auth, "chatgpt_plan_type"); value != "" {
			plan = value
		}
		if value := get(auth, "chatgpt_subscription_active_until"); value != "" {
			subscriptionExpiry = value
		}
	}
	if accountID == "" || len(accountID) > 255 || len(userID) > 255 || len(email) > 320 || len(plan) > 128 || len(subscriptionExpiry) > 64 {
		return errors.New("无法识别 OpenAI 账号")
	}
	if a.ID != 0 && (a.AccountID != accountID || (a.UserID != "" && userID != "" && userID != a.UserID) || ((a.UserID == "" || userID == "") && a.Email != "" && email != "" && !strings.EqualFold(a.Email, email))) {
		return errors.New("请使用原 OpenAI 账号重新授权")
	}
	a.AccountID = accountID
	if userID != "" {
		a.UserID = userID
	}
	if email != "" {
		a.Email = email
	}
	if plan != "" {
		a.PlanType = plan
	}
	if subscriptionExpiry != "" {
		a.SubscriptionExpiresAt = subscriptionExpiry
	}
	if a.Identity == "" {
		// A workspace ID alone does not distinguish its members.
		member := a.UserID
		if member == "" {
			member = strings.ToLower(a.Email)
		}
		a.Identity = fmt.Sprintf("%x", sha256.Sum256([]byte(accountID+"\x00"+member)))
	}
	a.HasProxy = proxy != ""
	a.ExpiresAt = result.ExpiresAt.Unix()
	return sealOpenAICredential(a, &openAICredential{AccessToken: result.AccessToken, RefreshToken: result.RefreshToken, Proxy: proxy})
}
