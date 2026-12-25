package upstream

import "fmt"

type Tokens struct{ AccessToken, RefreshToken string }

func RecoverCredentials(settings Settings, refresh, login func() (Tokens, error), retry func(Tokens) ([]byte, error), unauthorized func(error) bool) ([]byte, Settings, error) {
	setTokens := func(t Tokens) {
		settings.BalanceQuery.AccessToken, settings.BalanceQuery.RefreshToken = t.AccessToken, t.RefreshToken
		settings.GroupQuery.AccessToken, settings.GroupQuery.RefreshToken = t.AccessToken, t.RefreshToken
	}
	tokens, refreshErr := refresh()
	if refreshErr == nil {
		setTokens(tokens)
		body, err := retry(tokens)
		if !unauthorized(err) {
			return body, settings, err
		}
		if !settings.Sub2APIAutoLoginEnabled {
			return body, settings, err
		}
	} else if !settings.Sub2APIAutoLoginEnabled || !unauthorized(refreshErr) {
		return nil, settings, fmt.Errorf("401 后刷新 token 失败: %w", refreshErr)
	}

	tokens, loginErr := login()
	if loginErr != nil {
		return nil, settings, fmt.Errorf("刷新 token 后仍为 401，sub2api 登录失败: %w", loginErr)
	}
	setTokens(tokens)
	body, err := retry(tokens)
	if unauthorized(err) {
		return nil, settings, fmt.Errorf("sub2api 登录后查询仍返回 401: %w", err)
	}
	return body, settings, err
}
