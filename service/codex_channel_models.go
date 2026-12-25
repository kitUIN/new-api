package service

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
)

// FetchCodexChannelModels lists models using either a standalone OAuth key or
// the encrypted credential of a linked OpenAI account channel.
func FetchCodexChannelModels(channel *model.Channel) ([]string, error) {
	return FetchCodexChannelModelsWithContext(context.Background(), channel)
}

func FetchCodexChannelModelsWithContext(ctx context.Context, channel *model.Channel) ([]string, error) {
	if channel == nil || channel.Type != constant.ChannelTypeCodex {
		return nil, fmt.Errorf("channel type is not Codex")
	}
	if channel.ChannelInfo.IsMultiKey {
		return nil, fmt.Errorf("codex channel does not support multi-key model discovery")
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	baseURL := channel.GetBaseURL()
	if channel.OpenAIAccountID > 0 || baseURL == "" {
		baseURL = constant.ChannelBaseURLs[constant.ChannelTypeCodex]
	}

	for attempt := 0; ; attempt++ {
		key, proxy, err := codexModelCredentials(ctx, channel, attempt > 0)
		if err != nil {
			return nil, err
		}
		client, err := GetCodexHTTPClient(channel.OpenAIAccountID, proxy)
		if err != nil {
			return nil, fmt.Errorf("failed to initialize Codex proxy")
		}
		managed := channel.OpenAIAccountID > 0
		version := codexClientVersion()
		if !managed {
			version, err = GetLatestCodexClientVersion(ctx, client)
			if err != nil {
				return nil, fmt.Errorf("failed to get Codex client version: %w", err)
			}
		}
		status, models, err := fetchCodexModels(ctx, client, baseURL, key, version, managed)
		if err != nil {
			return nil, err
		}
		if status == http.StatusUnauthorized && attempt == 0 {
			continue
		}
		if status < http.StatusOK || status >= http.StatusMultipleChoices {
			return nil, fmt.Errorf("upstream status: %d", status)
		}
		return models, nil
	}
}

// Resolve the proxy together with the credential, including after a 401.
func codexModelCredentials(ctx context.Context, channel *model.Channel, refresh bool) (*CodexOAuthKey, string, error) {
	if channel.OpenAIAccountID > 0 {
		if refresh {
			if _, err := RefreshOpenAIAccount(ctx, channel.OpenAIAccountID); err != nil {
				return nil, "", fmt.Errorf("failed to refresh OpenAI account credential: %w", err)
			}
		}
		account, credential, err := currentOpenAIAccount(ctx, channel.OpenAIAccountID)
		if err != nil {
			return nil, "", err
		}
		return &CodexOAuthKey{AccessToken: credential.AccessToken, AccountID: account.AccountID}, credential.Proxy, nil
	}
	if !refresh {
		key, err := parseCodexOAuthKey(channel.Key)
		return key, channel.GetSetting().Proxy, err
	}
	if channel.Id <= 0 {
		return nil, "", fmt.Errorf("codex channel credential expired; save the channel before retrying model fetch")
	}
	key, updated, err := RefreshCodexChannelCredential(ctx, channel.Id, CodexCredentialRefreshOptions{ResetCaches: true})
	if err != nil {
		return nil, "", fmt.Errorf("failed to refresh Codex channel credential: %w", err)
	}
	return key, updated.GetSetting().Proxy, nil
}
