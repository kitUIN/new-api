package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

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
