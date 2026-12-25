package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/imroc/req/v3"
	"github.com/stretchr/testify/require"
)

func TestCodexVersionResolution(t *testing.T) {
	for _, invalid := range []string{"0.143.9", "0.180", "0.180.0-alpha.1", "0.180.0\r\nX-Fake: a", "rust-v0.180.0"} {
		require.False(t, validCodexVersion(invalid))
	}
	var cache codexClientVersionCache
	reply := `{"tag_name":"rust-v0.180.1","name":"release title"}`
	client := &http.Client{Transport: localOAuthRoundTrip(func(r *http.Request) (*http.Response, error) {
		require.Empty(t, r.Header.Get("Authorization"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}
	now := time.Now()
	for _, next := range []string{`{"tag_name":"rust-v0.180.2","prerelease":true}`, `{"tag_name":"other-v0.181.0"}`, `{"name":"bad"}`, ""} {
		got, err := cache.get(t.Context(), client, codexLatestReleaseURL, now)
		require.NoError(t, err)
		require.Equal(t, "0.180.1", got)
		now = now.Add(2 * time.Hour)
		reply = next
	}
	t.Setenv("CODEX_CLIENT_VERSION", "0.181.2")
	headers := http.Header{}
	ApplyCodexClientHeaders(headers, nil)
	require.Equal(t, "0.181.2", headers.Get("Version"))
	require.Equal(t, "codex_cli_rs/0.181.2 (Windows 10.0.26100; x86_64) Windows Terminal", headers.Get("User-Agent"))
	require.Equal(t, "codex_cli_rs", headers.Get("Originator"))
}

func TestCodexPlatformSelection(t *testing.T) {
	t.Setenv("CODEX_CLIENT_VERSION", "0.180.0")
	for _, tc := range []struct{ ua, platform, want string }{
		{"", "", "Windows"}, {"unknown", "", "Windows"}, {"Mozilla/5.0 (Windows NT 10.0; Win64; x64)", "", "Windows"},
		{"codex_cli_rs/0.101.0 (Ubuntu 22.4.0; x86_64) custom-ext", "", "Ubuntu"},
		{"Mozilla/5.0 (X11; Linux x86_64)", "", "Ubuntu"},
		{"codex_cli_rs/0.180.0 (Mac OS 15.5; arm64) custom-ext", "", "Mac OS"},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", "", "Mac OS"},
		{"Darwin/25", "", "Mac OS"}, {"Android Linux", "", "Windows"},
		{"Windows", `"macOS"`, "Mac OS"},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("User-Agent", tc.ua)
		r.Header.Set("Sec-CH-UA-Platform", tc.platform)
		h := http.Header{}
		ApplyCodexClientHeaders(h, r.Header)
		require.Contains(t, h.Get("User-Agent"), "codex_cli_rs/0.180.0 ("+tc.want)
		require.NotContains(t, h.Get("User-Agent"), "custom-ext")
		auth := http.Header{}
		setCodexAuthHeaders(auth, "0.180.0", codexContextSystem(CodexRequestContext(r)))
		require.Equal(t, h.Get("User-Agent"), auth.Get("User-Agent"))
		require.Empty(t, auth.Get("Version"))
	}
}

func TestCodexDirectManagement(t *testing.T) {
	t.Cleanup(resetCodexHTTPClients)
	clients, err := GetCodexAccountClients("")
	require.NoError(t, err)
	require.Nil(t, clients.OAuth.Transport.(*http.Transport).Proxy)
	require.Nil(t, clients.Management.Transport.(*req.Transport).Proxy)
	require.Nil(t, clients.Management.Jar)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.UserAgent(), "Firefox/") && r.Header.Get("Originator") == "Codex Desktop" && r.Header.Get("Sec-Fetch-Site") == "none" {
			w.Header().Set("Location", "/unexpected")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	status, _, err := fetchCodexWhamUsage(t.Context(), clients.Management, server.URL, "local-token", "local-id", true)
	require.NoError(t, err)
	require.Equal(t, http.StatusFound, status)
	other, err := GetCodexAccountClients("http://localhost:1080")
	require.NoError(t, err)
	require.NotSame(t, clients.Management, other.Management)
	_, err = GetCodexAccountClients("invalid://localhost")
	require.Error(t, err)
}

func TestCodexHTTPPoolIsolation(t *testing.T) {
	resetCodexHTTPClients()
	t.Cleanup(ResetProxyClientCache)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test-Connection", r.RemoteAddr)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	get := func(account int, proxy string) *http.Client {
		c, err := GetCodexHTTPClient(account, proxy)
		require.NoError(t, err)
		return c
	}
	connection := func(client *http.Client) string {
		resp, err := client.Get(server.URL)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		return resp.Header.Get("X-Test-Connection")
	}
	a := get(1, "")
	transport := a.Transport.(*http.Transport)
	require.Nil(t, transport.Proxy)
	require.Equal(t, 15*time.Second, transport.HTTP2.SendPingTimeout)
	require.Equal(t, 15*time.Second, transport.HTTP2.PingTimeout)
	first := connection(a)
	require.NotEmpty(t, first)
	require.Equal(t, first, connection(get(1, "")))
	require.NotEqual(t, first, connection(get(2, "")))
	for _, proxy := range []string{"http://localhost:3128", "https://localhost:3129", "socks5h://localhost:1080"} {
		client := get(1, proxy)
		require.Same(t, client, get(1, proxy))
		require.NotSame(t, client, get(2, proxy))
		require.NotSame(t, client, a)
	}
	_, err := GetCodexHTTPClient(1, "unsupported://localhost:3128")
	require.Error(t, err)
	ResetProxyClientCache()
	require.NotSame(t, a, get(1, ""))
}

func TestCodexHTTP2ProxyFallback(t *testing.T) {
	t.Cleanup(ResetProxyClientCache)
	const proxy = "http://localhost:3128"
	key := sha256.Sum256([]byte(proxy))
	require.False(t, codexHTTP2ProtocolError(context.DeadlineExceeded))
	require.False(t, codexHTTP2ProtocolError(errors.New("connection refused")))
	require.True(t, codexHTTP2ProtocolError(errors.New("http2: received GOAWAY")))
	now := time.Now()
	original, err := GetCodexHTTPClient(1, proxy)
	require.NoError(t, err)
	recordCodexProxyResult(key, false, now.Add(-2*time.Minute))
	recordCodexProxyResult(key, false, now)
	stillH2, err := GetCodexHTTPClient(1, proxy)
	require.NoError(t, err)
	require.Same(t, original, stillH2)
	recordCodexProxyResult(key, false, now)
	for _, id := range []int{1, 2} {
		client, err := GetCodexHTTPClient(id, proxy)
		require.NoError(t, err)
		h1 := client.Transport.(*http.Transport)
		require.True(t, h1.Protocols.HTTP1())
		require.False(t, h1.Protocols.HTTP2())
		require.NotNil(t, h1.Proxy)
	}
	recordCodexProxyResult(key, true, now.Add(11*time.Minute))
	recovered, err := GetCodexHTTPClient(1, proxy)
	require.NoError(t, err)
	require.Same(t, original, recovered)
}
