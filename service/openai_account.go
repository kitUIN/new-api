package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
)

func openAICipher() (cipher.AEAD, error) {
	if common.CryptoSecret == "" {
		return nil, errors.New("未初始化账号加密密钥")
	}
	key := sha256.Sum256([]byte("openai-account:v1\x00" + common.CryptoSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func sealOpenAICredential(a *model.OpenAIAccount, key *openAICredential) error {
	c, err := openAICipher()
	if err != nil {
		return err
	}
	stored := *key
	if a.ProxyID > 0 {
		// A shared proxy is resolved on every new request, never copied into the account.
		stored.Proxy = ""
	}
	raw, err := common.Marshal(stored)
	if err != nil {
		return err
	}
	a.Credential = base64.StdEncoding.EncodeToString(c.Seal(nil, nil, raw, []byte(a.Identity)))
	return nil
}

func openCredential(a *model.OpenAIAccount) (*openAICredential, error) {
	key, err := decryptOpenAICredential(a)
	if err != nil {
		return nil, err
	}
	if a.ProxyID > 0 {
		key.Proxy, err = upstreamProxyURL(a.ProxyID)
		if err != nil {
			return nil, err
		}
	}
	return key, nil
}

func decryptOpenAICredential(a *model.OpenAIAccount) (*openAICredential, error) {
	c, err := openAICipher()
	if err != nil {
		return nil, err
	}
	invalid := errors.New("无法读取账号凭证，请检查 CRYPTO_SECRET")
	sealed, err := base64.StdEncoding.DecodeString(a.Credential)
	if err != nil {
		return nil, invalid
	}
	raw, err := c.Open(nil, nil, sealed, []byte(a.Identity))
	var key openAICredential
	if err != nil || common.Unmarshal(raw, &key) != nil {
		return nil, invalid
	}
	return &key, nil
}

type openAICredential struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	Proxy        string `json:"proxy,omitempty"`
}

func refreshOpenAIAccount(ctx context.Context, a *model.OpenAIAccount, key *openAICredential) error {
	if err := model.ClaimOpenAIRefresh(a); err != nil {
		return err
	}
	result, err := refreshCodexToken(ctx, key.RefreshToken, key.Proxy, true)
	if errors.Is(err, errOpenAIReauth) {
		a.ReauthRequired = true
	} else if err != nil {
		err = errors.New("OpenAI 续期失败，请检查网络或重新授权")
	} else {
		err = applyOpenAIAccountTokens(a, result, key.Proxy)
	}
	if saveErr := model.FinishOpenAIRefresh(a, err == nil); saveErr != nil {
		return saveErr
	}
	if err == nil {
		syncOpenAIAccountDetails(ctx, a, result.AccessToken, key.Proxy)
	}
	return err
}

func RefreshOpenAIAccount(ctx context.Context, id int) (*model.OpenAIAccount, error) {
	a, err := model.GetOpenAIAccount(id)
	if err != nil {
		return nil, err
	}
	if a.ReauthRequired {
		return nil, errors.New("OpenAI 账号需要重新授权")
	}
	key, err := openCredential(a)
	if err != nil {
		return nil, err
	}
	if err = refreshOpenAIAccount(ctx, a, key); err != nil {
		return nil, err
	}
	return a, nil
}

func refreshDueOpenAIAccounts(ctx context.Context) {
	before := time.Now().Add(30 * time.Minute).Unix()
	ids, err := model.DueOpenAIAccountIDs(before)
	if err != nil {
		common.SysError("查询待续期 OpenAI 账号失败")
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		a, err := model.GetOpenAIAccount(id)
		if err != nil || a.ReauthRequired || a.RetryAfter > time.Now().Unix() || (a.RetryAfter == 0 && a.ExpiresAt > before) {
			continue
		}
		key, err := openCredential(a)
		if err == nil {
			err = refreshOpenAIAccount(ctx, a, key)
		}
		if err != nil && !errors.Is(err, model.ErrAccountBusy) && !errors.Is(err, model.ErrUpstreamProxyDisabled) {
			common.SysLog(fmt.Sprintf("OpenAI 账号 #%d 续期失败", id))
		}
	}
}

// If a different node is already rotating an expired credential, wait for
// its result instead of reusing the old refresh_token.
func currentOpenAIAccount(ctx context.Context, id int) (*model.OpenAIAccount, *openAICredential, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	for {
		a, err := model.GetOpenAIAccount(id)
		if err != nil {
			return nil, nil, err
		}
		if a.ReauthRequired || a.RetryAfter > time.Now().Unix() {
			return nil, nil, errors.New("OpenAI 账号暂不可用，请稍后重试或重新授权")
		}
		key, err := openCredential(a)
		if err != nil {
			return nil, nil, err
		}
		if a.Available() {
			return a, key, nil
		}
		if a.RefreshFailed && time.Now().Unix()-a.UpdatedAt < 60 {
			return nil, nil, errors.New("账号续期失败，请稍后重试")
		}
		if a.RefreshUntil <= time.Now().Unix() {
			err = refreshOpenAIAccount(ctx, a, key)
			if err == nil {
				continue
			}
			if !errors.Is(err, model.ErrAccountBusy) {
				return nil, nil, err
			}
		}
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// Never send the refresh token to the relay or cache it on a channel.
func OpenAIChannelKey(ctx context.Context, ch *model.Channel) (string, string, error) {
	return OpenAIChannelKeyForSession(ctx, ch, false)
}

func OpenAIChannelKeyForSession(ctx context.Context, ch *model.Channel, existing bool) (string, string, error) {
	if !ch.ValidOpenAIAccountChannel() {
		return "", "", errors.New("OpenAI 渠道与账号不匹配")
	}
	a, key, err := currentOpenAIAccount(ctx, ch.OpenAIAccountID)
	if err != nil {
		return "", "", err
	}
	now := time.Now().Unix()
	if limit := a.QuotaLimit(now, existing); limit.Until > 0 {
		return "", "", &OAuthQuotaError{Limit: limit}
	}
	if a.LimitedUntil > now {
		return "", "", errors.New("OpenAI 账号暂时限流")
	}
	data, err := common.Marshal(CodexOAuthKey{AccessToken: key.AccessToken, AccountID: a.AccountID, Type: "codex"})
	return string(data), key.Proxy, err
}

func OpenAIAccountUsage(ctx context.Context, id int) (int, []byte, error) {
	return openAIAccountUsage(ctx, id, false)
}

func openAIAccountUsage(ctx context.Context, id int, afterReset bool) (int, []byte, error) {
	for attempt := 0; ; attempt++ {
		a, key, err := currentOpenAIAccount(ctx, id)
		if err != nil {
			return 0, nil, err
		}
		clients, err := GetCodexAccountClients(key.Proxy)
		if err != nil {
			return 0, nil, errors.New("无法初始化代理")
		}
		status, body, err := fetchCodexWhamUsage(ctx, clients.Management, constant.ChannelBaseURLs[constant.ChannelTypeCodex], key.AccessToken, a.AccountID, true)
		if err != nil {
			return 0, nil, errors.New("获取 OpenAI 用量失败")
		}
		if status == http.StatusOK {
			source := codexObservation{version: &a.Reset.Version, afterReset: afterReset, previous: a}
			saveCodexWindows(id, time.Now().Unix(), source, parseCodexWindows(body, false)...)
		}
		if status == http.StatusUnauthorized {
			var detail struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			_ = common.Unmarshal(body, &detail)
			if attempt > 0 || isRevokedOpenAIToken(detail.Error.Code) {
				if model.RejectOpenAICredential(a, isRevokedOpenAIToken(detail.Error.Code)) != nil {
					common.SysError("保存 OpenAI 账号授权状态失败")
				}
				return status, body, nil
			}
		}
		if attempt > 0 || (status != http.StatusUnauthorized && status != http.StatusForbidden) {
			return status, body, nil
		}
		if err = refreshOpenAIAccount(ctx, a, key); err != nil {
			return 0, nil, err
		}
	}
}
