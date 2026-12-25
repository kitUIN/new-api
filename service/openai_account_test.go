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
	t.Cleanup(resetCodexHTTPClients)
	clients, err := GetCodexAccountClients("")
	require.NoError(t, err)
	route := localOAuthRoundTrip(func(r *http.Request) (*http.Response, error) { return httpClient.Transport.RoundTrip(r) })
	clients.OAuth.Transport, clients.Management.Transport = route, route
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
	existingID := a.ID
	stale := a
	require.NoError(t, model.SaveOpenAIAccount(&a))
	require.Equal(t, existingID, a.ID)
	require.ErrorIs(t, model.SaveOpenAIAccount(&stale), model.ErrAccountBusy)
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
		if r.URL.Path == "/backend-api/settings/account_user_setting" || r.URL.Path == "/backend-api/subscriptions" || r.URL.Path == "/backend-api/accounts/check/v4-2023-04-27" {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}"))}, nil
		}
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
				status = http.StatusServiceUnavailable
				body = `{"error":"temporarily_unavailable"}`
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

func TestOpenAIAccountAuthFailureIsolation(t *testing.T) {
	setupLocalOpenAI(t)
	a := model.OpenAIAccount{}
	require.NoError(t, applyOpenAIAccountTokens(&a, mockOAuthTokens("user", "one", time.Hour), ""))
	require.NoError(t, model.SaveOpenAIAccount(&a))
	ch := &model.Channel{Type: constant.ChannelTypeCodex, OpenAIAccountID: a.ID, BaseURL: common.GetPointer("https://chatgpt.com")}
	key, _, err := OpenAIChannelKey(t.Context(), ch)
	require.NoError(t, err)
	RejectOpenAIAccountToken(a.ID, key, "expired")
	require.True(t, IsChannelBlockedForRequest(nil, ch))
	sibling := *ch
	sibling.Id = 2
	_, _, err = OpenAIChannelKey(t.Context(), &sibling)
	require.Error(t, err)
	// A fresh authorization wins over an old request returning a delayed 401.
	fresh := mockOAuthTokens("user", "two", time.Hour)
	fresh.AccessToken = "new" + fresh.AccessToken
	prior, err := model.GetOpenAIAccount(a.ID)
	require.NoError(t, err)
	a = *prior
	a.RetryAfter = 0
	require.NoError(t, applyOpenAIAccountTokens(&a, fresh, ""))
	require.NoError(t, model.SaveOpenAIAccount(&a))
	RejectOpenAIAccountToken(a.ID, key, "token_revoked")
	require.False(t, model.OpenAIAccountBlocked(a.ID))
	key, _, err = OpenAIChannelKey(t.Context(), ch)
	require.NoError(t, err)
	RejectOpenAIAccountToken(a.ID, key, "token_invalidated")
	bad, err := model.GetOpenAIAccount(a.ID)
	require.NoError(t, err)
	require.True(t, bad.ReauthRequired)
	ids, err := model.DueOpenAIAccountIDs(time.Now().Add(48 * time.Hour).Unix())
	require.NoError(t, err)
	require.Empty(t, ids)
}

func TestOpenAIAccountRefreshAfterCooldown(t *testing.T) {
	setupLocalOpenAI(t)
	a := model.OpenAIAccount{DisableTraining: true}
	require.NoError(t, applyOpenAIAccountTokens(&a, mockOAuthTokens("user", "initial", time.Hour), ""))
	require.NoError(t, model.SaveOpenAIAccount(&a))
	require.NoError(t, model.RejectOpenAICredential(&a, false))
	require.NoError(t, model.DB.Model(&a).Update("retry_after", time.Now().Unix()-1).Error)
	rotations := 0
	httpClient = &http.Client{Transport: localOAuthRoundTrip(func(r *http.Request) (*http.Response, error) {
		body := "{}"
		switch r.URL.Path {
		case "/oauth/token":
			rotations++
			body = fmt.Sprintf(`{"access_token":%q,"refresh_token":"new","expires_in":3600}`, mockOAuthTokens("user", "new", 0).AccessToken)
		case "/backend-api/accounts/check/v4-2023-04-27":
			body = `{"accounts":{"other":{"account":{"is_default":true,"plan_type":"business"},"entitlement":{"expires_at":"2099-01-02T03:04:05Z"}}}}`
		case "/backend-api/subscriptions":
			body = `{"active_until":"2027-01-02T03:04:05Z"}`
		case "/backend-api/settings/account_user_setting":
		default:
			t.Fatal("unexpected endpoint")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	refreshDueOpenAIAccounts(t.Context())
	stored, err := model.GetOpenAIAccount(a.ID)
	require.NoError(t, err)
	require.True(t, stored.Available())
	require.Zero(t, stored.RetryAfter)
	require.Equal(t, "training_off", stored.PrivacyMode)
	require.Equal(t, "2027-01-02T03:04:05Z", stored.SubscriptionExpiresAt)
	require.Equal(t, 1, rotations)
}

func TestOpenAIAccountPrivacyAutomatic(t *testing.T) {
	setupLocalOpenAI(t)
	a := model.OpenAIAccount{}
	tokens := mockOAuthTokens("user", "token", time.Hour)
	require.NoError(t, applyOpenAIAccountTokens(&a, tokens, ""))
	require.NoError(t, model.SaveOpenAIAccount(&a))
	patches := 0
	httpClient = &http.Client{Transport: localOAuthRoundTrip(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "chatgpt.com", r.URL.Host)
		require.Equal(t, "Bearer "+tokens.AccessToken, r.Header.Get("Authorization"))
		resp := &http.Response{StatusCode: 200, Body: http.NoBody}
		switch r.URL.Path {
		case "/backend-api/accounts/check/v4-2023-04-27":
			resp.Body = io.NopCloser(strings.NewReader(`{}`))
		case "/backend-api/subscriptions":
			require.Equal(t, "workspace", r.URL.Query().Get("account_id"))
			resp.Body = io.NopCloser(strings.NewReader(`{"plan_type":"plus","active_until":"2027-01-02T03:04:05Z"}`))
		case "/backend-api/settings/account_user_setting":
			require.Equal(t, http.MethodPatch, r.Method)
			require.Equal(t, "false", r.URL.Query().Get("value"))
			require.Equal(t, "training_allowed", r.URL.Query().Get("feature"))
			patches++
			if patches == 2 {
				resp.StatusCode = http.StatusForbidden
			}
		default:
			t.Fatal("unexpected endpoint")
		}
		return resp, nil
	})}
	for _, want := range []string{"training_off", "training_set_failed"} {
		syncOpenAIAccountDetails(t.Context(), &a, tokens.AccessToken, "")
		stored, err := model.GetOpenAIAccount(a.ID)
		require.NoError(t, err)
		require.True(t, stored.DisableTraining)
		require.Equal(t, "2027-01-02T03:04:05Z", stored.SubscriptionExpiresAt)
		require.Equal(t, want, stored.PrivacyMode)
		require.True(t, stored.Available())
	}
}

func TestOpenAIAccountInvalidGrant(t *testing.T) {
	setupLocalOpenAI(t)
	a := model.OpenAIAccount{}
	require.NoError(t, applyOpenAIAccountTokens(&a, mockOAuthTokens("user", "one", -time.Minute), ""))
	require.NoError(t, model.SaveOpenAIAccount(&a))
	ch := &model.Channel{Type: constant.ChannelTypeCodex, OpenAIAccountID: a.ID, BaseURL: common.GetPointer("https://chatgpt.com")}
	httpClient = &http.Client{Transport: localOAuthRoundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"error":"invalid_grant"}`)), Header: http.Header{}}, nil
	})}
	_, _, err := OpenAIChannelKey(t.Context(), ch)
	stored, dbErr := model.GetOpenAIAccount(a.ID)
	require.NoError(t, dbErr)
	require.Error(t, err)
	require.True(t, stored.RefreshFailed)
	require.True(t, stored.ReauthRequired)
	require.True(t, IsChannelBlockedForRequest(nil, ch))
	_, _, err = OpenAIChannelKey(t.Context(), ch)
	require.Error(t, err)
}

func TestOpenAIAccountDuplicateAuthorization(t *testing.T) {
	setupLocalOpenAI(t)
	a := model.OpenAIAccount{DisableTraining: true, PrivacyMode: "training_off"}
	tok := mockOAuthTokens("user", "initial", time.Hour)
	require.NoError(t, applyOpenAIAccountTokens(&a, tok, "http://localhost:3128"))
	require.NoError(t, model.SaveOpenAIAccount(&a))
	httpClient = &http.Client{Transport: localOAuthRoundTrip(func(r *http.Request) (*http.Response, error) {
		body := "{}"
		if r.URL.Path == "/oauth/token" {
			body = `{"access_token":"` + tok.AccessToken + `","refresh_token":"next","expires_in":3600}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	_, err := AuthorizeOpenAIAccount(t.Context(), 0, "", OpenAIProxyChoice{ProxyID: common.GetPointer(0)}, "code", "verifier")
	require.ErrorContains(t, err, "已添加")
	b, err := model.GetOpenAIAccount(a.ID)
	require.NoError(t, err)
	require.True(t, b.HasProxy)
	require.True(t, b.DisableTraining)
	require.Equal(t, a.Credential, b.Credential)
}
