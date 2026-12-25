package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestUpstreamProxyEnabledMigration(t *testing.T) {
	setupUpstreamUsageDB(t)
	type legacyProxy struct {
		ID            int
		Name          string `gorm:"size:128;not null"`
		Endpoint      string `gorm:"size:512;not null"`
		Authenticated bool
		Secret        string `gorm:"type:text;not null"`
	}
	legacy := legacyProxy{Name: "Office", Endpoint: "http://localhost:8080", Secret: "sealed"}
	require.NoError(t, model.DB.Table("upstream_proxies").AutoMigrate(&legacyProxy{}))
	require.NoError(t, model.DB.Table("upstream_proxies").Create(&legacy).Error)
	require.NoError(t, model.DB.AutoMigrate(&model.UpstreamProxy{}))
	p, err := model.GetUpstreamProxy(legacy.ID)
	require.NoError(t, err)
	require.True(t, p.Enabled)
	require.Equal(t, legacy.Secret, p.Secret)

	require.NoError(t, model.SetUpstreamProxyEnabled(p.ID, false))
	require.NoError(t, model.DB.AutoMigrate(&model.UpstreamProxy{}))
	p, err = model.GetUpstreamProxy(legacy.ID)
	require.NoError(t, err)
	require.False(t, p.Enabled)
}

func TestOpenAIAccountProxyLifecycle(t *testing.T) {
	setupLocalOpenAI(t)
	require.NoError(t, model.DB.AutoMigrate(&model.UpstreamProxy{}))
	t.Cleanup(ResetProxyClientCache)
	const address = "socks5h://proxy-user:private@localhost:1080"
	require.NoError(t, AddUpstreamProxies([]UpstreamProxyInput{{Name: "Office", URL: address}}))
	p, err := model.GetUpstreamProxy(1)
	require.NoError(t, err)
	require.NotContains(t, p.Secret, "private")
	require.Equal(t, "socks5h://localhost:1080", p.Endpoint)
	clients, err := GetCodexAccountClients(address)
	require.NoError(t, err)
	var requests []string
	httpClient = &http.Client{Transport: localOAuthRoundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected direct request")
		return nil, nil
	})}
	clients.OAuth.Transport = localOAuthRoundTrip(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
		case "/backend-api/accounts/check/v4-2023-04-27", "/backend-api/settings/account_user_setting":
			body = `{}`
		case "/backend-api/subscriptions":
			body = `{"plan_type":"plus","active_until":"2027-02-01T00:00:00Z"}`
		case "/oauth/token":
			require.NoError(t, req.ParseForm())
			requests = append(requests, req.Form.Get("grant_type"))
			body = fmt.Sprintf(`{"access_token":%q,"refresh_token":"fresh","expires_in":3600}`, mockOAuthTokens("u", "", 0).AccessToken)
		case "/backend-api/wham/usage":
			requests = append(requests, "usage")
			body = `{"plan_type":"plus"}`
		case "/backend-api/wham/rate-limit-reset-credits":
			requests = append(requests, "cards")
			body = `{"available_count":0}`
		default:
			t.Fatalf("unexpected path %s", req.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	clients.Management.Transport = clients.OAuth.Transport
	choice := OpenAIProxyChoice{ProxyID: &p.ID}
	a, err := AuthorizeOpenAIAccount(t.Context(), 0, "Work", choice, "code", "verifier")
	require.NoError(t, err)
	require.True(t, a.HasProxy)
	require.Equal(t, p.ID, a.ProxyID)
	a, err = AuthorizeOpenAIAccount(t.Context(), a.ID, "Work", OpenAIProxyChoice{}, "code2", "verifier2")
	require.NoError(t, err)
	a, err = RefreshOpenAIAccount(t.Context(), a.ID)
	require.NoError(t, err)
	_, raw, err := OpenAIAccountUsage(t.Context(), a.ID)
	require.NoError(t, err)
	require.NotNil(t, OpenAIAccountQuota(t.Context(), a.ID, raw).Cards)
	require.Equal(t, []string{"authorization_code", "authorization_code", "refresh_token", "usage", "cards"}, requests)
	stored, err := decryptOpenAICredential(a)
	require.NoError(t, err)
	require.Empty(t, stored.Proxy, "managed addresses must not be copied into the account")
	require.NoError(t, model.SetUpstreamProxyEnabled(p.ID, false))
	_, err = openCredential(a)
	require.ErrorIs(t, err, model.ErrUpstreamProxyDisabled)
	_, err = RefreshOpenAIAccount(t.Context(), a.ID)
	require.ErrorIs(t, err, model.ErrUpstreamProxyDisabled)
	_, err = AuthorizeOpenAIAccount(t.Context(), 0, "Other", choice, "code", "verifier")
	require.ErrorIs(t, err, model.ErrUpstreamProxyDisabled)
	require.Len(t, requests, 5)
	require.ErrorIs(t, model.SetOpenAIAccountProxy(a), model.ErrUpstreamProxyDisabled)
	require.Error(t, model.DeleteUpstreamProxy(p.ID))
	require.NoError(t, model.SetUpstreamProxyEnabled(p.ID, true))
	resumed, err := openCredential(a)
	require.NoError(t, err)
	require.Equal(t, address, resumed.Proxy)
	require.NoError(t, model.ClaimOpenAIRefresh(a))
	require.ErrorIs(t, SetOpenAIAccountProxy(a.ID, OpenAIProxyChoice{ProxyID: common.GetPointer(0)}), model.ErrAccountBusy)
	require.NoError(t, model.FinishOpenAIRefresh(a, true))
	require.Error(t, SetOpenAIAccountProxy(a.ID, OpenAIProxyChoice{ProxyID: &p.ID, Proxy: "http://localhost:3128"}))
	require.NoError(t, model.SetUpstreamProxyEnabled(p.ID, false))
	require.NoError(t, SetOpenAIAccountProxy(a.ID, OpenAIProxyChoice{Proxy: "http://localhost:3128"}))
	require.NoError(t, model.DeleteUpstreamProxy(p.ID))
	a, err = model.GetOpenAIAccount(a.ID)
	require.NoError(t, err)
	key, err := openCredential(a)
	require.NoError(t, err)
	require.Equal(t, "http://localhost:3128", key.Proxy)
	require.Equal(t, "fresh", key.RefreshToken)
}

func TestUpstreamProxyProbe(t *testing.T) {
	for _, tc := range []struct {
		kind string
		code int
		ok   bool
	}{
		{"latency", 204, true}, {"latency", 200, false}, {"latency", 302, false},
		{"gpt", 200, true}, {"gpt", 401, true}, {"gpt", 302, false},
		{"gpt", 403, false}, {"gpt", 429, false}, {"gpt", 502, false},
	} {
		t.Run(fmt.Sprintf("%s-%d", tc.kind, tc.code), func(t *testing.T) {
			transport := localOAuthRoundTrip(func(r *http.Request) (*http.Response, error) {
				require.Equal(t, http.MethodGet, r.Method)
				require.Empty(t, r.Header.Get("Authorization"))
				require.Empty(t, r.Header.Get("ChatGPT-Account-ID"))
				deadline, ok := r.Context().Deadline()
				require.True(t, ok)
				require.LessOrEqual(t, time.Until(deadline), 10*time.Second)
				if tc.kind == "latency" {
					require.Equal(t, "https://www.gstatic.com/generate_204", r.URL.String())
				} else {
					require.Equal(t, "https://chatgpt.com/backend-api/wham/usage", r.URL.String())
				}
				return &http.Response{StatusCode: tc.code, Body: http.NoBody}, nil
			})
			result, err := runUpstreamProxyProbe(t.Context(), transport, tc.kind)
			require.NoError(t, err)
			require.Equal(t, tc.ok, result.OK)
			require.Equal(t, tc.code, result.StatusCode)
			require.GreaterOrEqual(t, result.LatencyMS, int64(0))
		})
	}
	for _, failure := range []error{context.DeadlineExceeded, errors.New("proxy-user:private@localhost")} {
		transport := localOAuthRoundTrip(func(*http.Request) (*http.Response, error) { return nil, failure })
		result, err := runUpstreamProxyProbe(t.Context(), transport, "gpt")
		require.NoError(t, err)
		require.False(t, result.OK)
		require.Equal(t, failure == context.DeadlineExceeded, result.Timeout)
		raw, err := common.Marshal(result)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "private")
	}
}

func TestUpstreamProxyValidation(t *testing.T) {
	for _, raw := range []string{"", "https://:8080", "socks5://host", "socks5h://host:65536", "http://localhost:0", "ftp://host", "https://user:private@host/path", "http://host/?token=private", "http://user:p%zz@host"} {
		_, err := parseProxyURL(raw)
		require.ErrorIs(t, err, invalidProxy)
	}
	for _, raw := range []string{"http://localhost", "https://user:p%40ss@localhost:443", "socks5://[::1]:1080", "socks5h://localhost:1080/"} {
		_, err := parseProxyURL(raw)
		require.NoError(t, err)
	}
}
