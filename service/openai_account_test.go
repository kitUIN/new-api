package service

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type localOAuthRoundTrip func(*http.Request) (*http.Response, error)

func (f localOAuthRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func setupLocalOpenAI(t *testing.T) {
	t.Helper()
	setupUpstreamUsageDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.OpenAIAccount{}, &model.Channel{}, &model.ChannelProvider{}))
	secret, client := common.CryptoSecret, httpClient
	common.CryptoSecret = "test-local-account"
	t.Cleanup(func() { common.CryptoSecret, httpClient = secret, client })
}

func mockOAuthTokens(user, refresh string, remaining time.Duration) *CodexOAuthTokenResult {
	payload := fmt.Sprintf(`{"https://api.openai.com/auth":{"chatgpt_account_id":"workspace","chatgpt_user_id":"%s"},"https://api.openai.com/profile":{"email":"user@example.org"}}`, user)
	access := "access." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".test"
	return &CodexOAuthTokenResult{AccessToken: access, RefreshToken: refresh, ExpiresAt: time.Now().Add(remaining)}
}

func TestOpenAIAccountPersistence(t *testing.T) {
	setupLocalOpenAI(t)
	save := func(user string) model.OpenAIAccount {
		a := model.OpenAIAccount{}
		require.NoError(t, applyOpenAIAccountTokens(&a, mockOAuthTokens(user, "sensitive", time.Hour), "http://proxy-secret@localhost:3128"))
		require.NoError(t, model.SaveOpenAIAccount(&a))
		return a
	}
	a := save("u1")
	other := save("u2")
	require.NotEqual(t, a.ID, other.ID)
	require.Equal(t, a.ID, save("u1").ID)
	require.Equal(t, "user@example.org", a.Name)
	require.NotContains(t, a.Credential, "sensitive")
	require.NotContains(t, a.Credential, "proxy-secret")
	copied := other
	copied.Credential = a.Credential
	_, err := openCredential(&copied)
	require.Error(t, err)
	require.Error(t, applyOpenAIAccountTokens(&other, mockOAuthTokens("u1", "other", time.Hour), ""))
	ch := model.Channel{Type: constant.ChannelTypeCodex, OpenAIAccountID: a.ID, BaseURL: common.GetPointer("https://untrusted.invalid")}
	_, _, err = OpenAIChannelKey(t.Context(), &ch)
	require.Error(t, err)
	require.Error(t, model.BatchInsertChannels([]model.Channel{ch}))
	ch.BaseURL = common.GetPointer("https://chatgpt.com")
	relayKey, proxy, err := OpenAIChannelKey(t.Context(), &ch)
	require.NoError(t, err)
	require.Contains(t, proxy, "proxy-secret")
	require.NotContains(t, relayKey, "sensitive")
	require.NotContains(t, relayKey, "proxy-secret")
	common.CryptoSecret = "wrong-secret"
	_, _, err = OpenAIChannelKey(t.Context(), &ch)
	require.Error(t, err)
}

func TestOpenAIAccountRotatingRefresh(t *testing.T) {
	setupLocalOpenAI(t)
	a := model.OpenAIAccount{}
	require.NoError(t, applyOpenAIAccountTokens(&a, mockOAuthTokens("u", "initial", -time.Minute), ""))
	require.NoError(t, model.SaveOpenAIAccount(&a))
	ch := &model.Channel{Type: constant.ChannelTypeCodex, OpenAIAccountID: a.ID, BaseURL: common.GetPointer("https://chatgpt.com")}
	var count atomic.Int32
	httpClient = &http.Client{Transport: localOAuthRoundTrip(func(r *http.Request) (*http.Response, error) {
		n := count.Add(1)
		assert.NoError(t, r.ParseForm())
		assert.Equal(t, "refresh_token", r.Form.Get("grant_type"))
		status := http.StatusOK
		body := fmt.Sprintf(`{"access_token":"%s","refresh_token":"next","expires_in":3600}`, mockOAuthTokens("u", "next", time.Hour).AccessToken)
		if n == 1 {
			assert.Equal(t, "initial", r.Form.Get("refresh_token"))
			time.Sleep(30 * time.Millisecond)
		} else {
			assert.Equal(t, "next", r.Form.Get("refresh_token"))
			if n == 2 {
				status = http.StatusBadRequest
				body = `{"error":"invalid_grant"}`
			}
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := OpenAIChannelKey(ctx, ch)
			assert.NoError(t, err)
		}()
	}
	wg.Wait()
	require.Equal(t, int32(1), count.Load())
	refreshDueOpenAIAccounts(ctx)
	require.Equal(t, int32(1), count.Load(), "fresh account must not rotate")
	require.NoError(t, model.DB.Model(&a).Update("expires_at", time.Now().Add(time.Minute).Unix()).Error)
	refreshDueOpenAIAccounts(ctx)
	failed, err := model.GetOpenAIAccount(a.ID)
	require.NoError(t, err)
	require.True(t, failed.RefreshFailed)
	require.Zero(t, failed.RefreshUntil)
	key, err := openCredential(failed)
	require.NoError(t, err)
	require.Equal(t, "next", key.RefreshToken)
	refreshDueOpenAIAccounts(ctx)
	renewed, err := model.GetOpenAIAccount(a.ID)
	require.NoError(t, err)
	require.False(t, renewed.RefreshFailed)
	require.Greater(t, renewed.ExpiresAt, time.Now().Add(30*time.Minute).Unix())
	require.ErrorIs(t, model.ClaimOpenAIRefresh(failed), model.ErrAccountBusy)
	require.Equal(t, int32(3), count.Load())
}
