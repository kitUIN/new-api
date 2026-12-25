package service

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestFetchCodexModelsUsesAccountProxyAfterRefresh(t *testing.T) {
	setupLocalOpenAI(t)
	t.Cleanup(ResetProxyClientCache)
	const proxy = "http://localhost:3128"
	account := model.OpenAIAccount{}
	require.NoError(t, applyOpenAIAccountTokens(&account, mockOAuthTokens("user", "first", time.Hour), proxy))
	require.NoError(t, model.SaveOpenAIAccount(&account))
	httpClient = &http.Client{Transport: localOAuthRoundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("unexpected direct request to %s", r.URL.Host)
		return nil, nil
	})}
	clients, err := GetCodexAccountClients(proxy)
	require.NoError(t, err)
	modelClient, err := GetCodexHTTPClient(account.ID, proxy)
	require.NoError(t, err)
	t.Setenv("CODEX_CLIENT_VERSION", "0.178.0")
	modelCalls, refreshes := 0, 0
	clients.OAuth.Transport = localOAuthRoundTrip(func(r *http.Request) (*http.Response, error) {
		status, body := http.StatusOK, "{}"
		switch r.URL.Path {
		case "/oauth/token":
			refreshes++
			body = fmt.Sprintf(`{"access_token":%q,"refresh_token":"new","expires_in":3600}`, mockOAuthTokens("user", "new", time.Hour).AccessToken)
		case "/backend-api/settings/account_user_setting", "/backend-api/subscriptions", "/backend-api/accounts/check/v4-2023-04-27":
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	clients.Management.Transport = clients.OAuth.Transport
	modelClient.Transport = localOAuthRoundTrip(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "/backend-api/codex/models", r.URL.Path)
		require.Equal(t, "workspace", r.Header.Get("ChatGPT-Account-Id"))
		require.Equal(t, "0.178.0", r.URL.Query().Get("client_version"))
		require.Equal(t, "0.178.0", r.Header.Get("Version"))
		require.Contains(t, r.UserAgent(), "(Ubuntu ")
		require.Equal(t, "codex_cli_rs", r.Header.Get("Originator"))
		require.Contains(t, r.UserAgent(), "codex_cli_rs/0.178.0 ")
		modelCalls++
		status := http.StatusOK
		if modelCalls == 1 {
			status = http.StatusUnauthorized
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"models":[{"slug":"gpt-test"}]}`))}, nil
	})
	ch := &model.Channel{Type: constant.ChannelTypeCodex, OpenAIAccountID: account.ID}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Ubuntu; Linux x86_64)")
	models, err := FetchCodexChannelModelsWithContext(CodexRequestContext(req), ch)
	require.NoError(t, err)
	require.Equal(t, []string{"gpt-test"}, models)
	require.Equal(t, 2, modelCalls)
	require.Equal(t, 1, refreshes)
}

func TestFetchCodexModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/backend-api/codex/models", r.URL.Path)
		require.Equal(t, "0.178.0", r.URL.Query().Get("client_version"))
		require.Equal(t, "Bearer access", r.Header.Get("Authorization"))
		require.Equal(t, "account", r.Header.Get("ChatGPT-Account-Id"))
		require.Equal(t, "codex-cli/0.178.0", r.Header.Get("User-Agent"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"slug":"gpt-5"},{"slug":" gpt-5 "},{"slug":"gpt-5.1"}]}`))
	}))
	defer server.Close()

	status, models, err := FetchCodexModels(t.Context(), server.Client(), server.URL, &CodexOAuthKey{
		AccessToken: "access",
		AccountID:   "account",
	}, "0.178.0")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, []string{"gpt-5", "gpt-5.1"}, models)
}
