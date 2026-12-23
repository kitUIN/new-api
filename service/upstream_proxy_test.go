package service

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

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
	client, err := NewProxyHttpClient(address)
	require.NoError(t, err)
	var requests []string
	httpClient = &http.Client{Transport: localOAuthRoundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected direct request")
		return nil, nil
	})}
	client.Transport = localOAuthRoundTrip(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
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
	choice := OpenAIProxyChoice{ProxyID: &p.ID}
	a, err := AuthorizeOpenAIAccount(t.Context(), 0, "Work", choice, "code", "verifier", nil)
	require.NoError(t, err)
	require.True(t, a.HasProxy)
	require.Equal(t, p.ID, a.ProxyID)
	a, err = AuthorizeOpenAIAccount(t.Context(), a.ID, "Work", OpenAIProxyChoice{}, "code2", "verifier2", nil)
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
	require.NoError(t, model.ClaimOpenAIRefresh(a))
	require.ErrorIs(t, SetOpenAIAccountProxy(a.ID, OpenAIProxyChoice{ProxyID: common.GetPointer(0)}), model.ErrAccountBusy)
	require.NoError(t, model.FinishOpenAIRefresh(a, true))
	require.Error(t, SetOpenAIAccountProxy(a.ID, OpenAIProxyChoice{ProxyID: &p.ID, Proxy: "http://localhost:3128"}))
	require.NoError(t, SetOpenAIAccountProxy(a.ID, OpenAIProxyChoice{Proxy: "http://localhost:3128"}))
	require.NoError(t, model.DeleteUpstreamProxy(p.ID))
	a, err = model.GetOpenAIAccount(a.ID)
	require.NoError(t, err)
	key, err := openCredential(a)
	require.NoError(t, err)
	require.Equal(t, "http://localhost:3128", key.Proxy)
	require.Equal(t, "fresh", key.RefreshToken)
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
