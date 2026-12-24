package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
)

// FetchCodexChannelModels lists models using either a standalone OAuth key or
// the encrypted credential of a linked OpenAI account channel.
func FetchCodexChannelModels(channel *model.Channel) ([]string, error) {
	if channel == nil || channel.Type != constant.ChannelTypeCodex {
		return nil, fmt.Errorf("channel type is not Codex")
	}
	if channel.ChannelInfo.IsMultiKey {
		return nil, fmt.Errorf("codex channel does not support multi-key model discovery")
	}

	setting := channel.GetSetting()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	releaseClient, err := GetHttpClientWithProxy(setting.Proxy)
	if err != nil {
		return nil, err
	}
	clientVersion, err := GetLatestCodexClientVersion(ctx, releaseClient)
	if err != nil {
		return nil, fmt.Errorf("failed to get Codex client version: %w", err)
	}
	client, err := GetHttpClientWithProxy(setting.Proxy)
	if err != nil {
		return nil, err
	}
	baseURL := channel.GetBaseURL()
	if baseURL == "" {
		baseURL = constant.ChannelBaseURLs[constant.ChannelTypeCodex]
	}

	var oauthKey *CodexOAuthKey
	if channel.OpenAIAccountID > 0 {
		account, credential, err := currentOpenAIAccount(ctx, channel.OpenAIAccountID)
		if err != nil {
			return nil, err
		}
		oauthKey = &CodexOAuthKey{AccessToken: credential.AccessToken, AccountID: account.AccountID}
	} else {
		oauthKey, err = parseCodexOAuthKey(strings.TrimSpace(channel.Key))
		if err != nil {
			return nil, err
		}
	}

	statusCode, models, err := FetchCodexModels(ctx, client, baseURL, oauthKey, clientVersion)
	if err != nil {
		return nil, err
	}
	if statusCode == http.StatusUnauthorized {
		if channel.OpenAIAccountID > 0 {
			if _, err = RefreshOpenAIAccount(ctx, channel.OpenAIAccountID); err != nil {
				return nil, fmt.Errorf("failed to refresh OpenAI account credential: %w", err)
			}
			account, credential, err := currentOpenAIAccount(ctx, channel.OpenAIAccountID)
			if err != nil {
				return nil, err
			}
			statusCode, models, err = FetchCodexModels(ctx, client, baseURL, &CodexOAuthKey{AccessToken: credential.AccessToken, AccountID: account.AccountID}, clientVersion)
		} else {
			if channel.Id <= 0 {
				return nil, fmt.Errorf("codex channel credential expired; save the channel before retrying model fetch")
			}
			refreshedKey, _, refreshErr := RefreshCodexChannelCredential(ctx, channel.Id, CodexCredentialRefreshOptions{ResetCaches: true})
			if refreshErr != nil {
				return nil, fmt.Errorf("failed to refresh Codex channel credential: %w", refreshErr)
			}
			statusCode, models, err = FetchCodexModels(ctx, client, baseURL, &CodexOAuthKey{AccessToken: refreshedKey.AccessToken, AccountID: refreshedKey.AccountID}, clientVersion)
		}
		if err != nil {
			return nil, err
		}
	}
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("upstream status: %d", statusCode)
	}
	return models, nil
}
