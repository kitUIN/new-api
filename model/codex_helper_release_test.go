package model

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	h "github.com/QuantumNous/new-api/internal/codexhelper"
	"github.com/QuantumNous/new-api/pkg/helperrelease"
	"github.com/stretchr/testify/require"
)

type helperReleaseTransport func(*http.Request) (*http.Response, error)

func (f helperReleaseTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Exercise the full draft -> release lookup -> activation -> cached download
// path against the same optional Windows fixtures as pkg/helperrelease.
func TestCodexHelperReleaseFromSettings(t *testing.T) {
	dir := os.Getenv("CODEX_HELPER_TEST_RELEASE")
	if dir == "" {
		t.Skip("requires CI template fixtures")
	}
	dir, err := filepath.Abs(dir)
	require.NoError(t, err)
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	require.NoError(t, err)
	var m helperrelease.Manifest
	require.NoError(t, common.Unmarshal(raw, &m))
	db := setupInvitationTestDB(t)
	require.NoError(t, db.AutoMigrate(&Option{}))
	helperTestSecrets(t)
	t.Chdir(t.TempDir())
	input := struct {
		HelperSettings
		helperrelease.Credentials
	}{}
	input.Settings = h.Defaults("https://example.org")
	input.Deployment = helperrelease.Deployment{Origin: "https://example.org", Repository: "tests/helper"}
	input.SigningSeed = os.Getenv("CODEX_HELPER_TEST_SIGNING_SEED")
	if input.SigningSeed == "" {
		input.SigningSeed = base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	}
	require.NoError(t, UpdateOption(h.OptionKey, helperJSON(input)))
	var cfg HelperSettings
	require.NoError(t, common.UnmarshalJsonStr(common.OptionMap[h.OptionKey], &cfg))
	require.Equal(t, m.PublicKey, cfg.PublicKey)
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	calls := 0
	http.DefaultTransport = helperReleaseTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host == "api.github.com" {
			require.Equal(t, "/repos/tests/helper/releases/latest", req.URL.Path)
			data := `{"tag_name":"v` + m.Version + `","assets":[{"name":"manifest.json","digest":"sha256:` + h.Digest(raw) + `"}]}`
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
		}
		require.Equal(t, "github.com", req.URL.Host)
		require.True(t, strings.HasPrefix(req.URL.Path, "/tests/helper/releases/download/v"+m.Version+"/"))
		b, err := os.ReadFile(filepath.Join(dir, filepath.Base(req.URL.Path)))
		require.NoError(t, err)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(b))}, nil
	})
	cfg.Enabled = true
	cfg.ResolvedVersion = "9.9.9"
	require.NoError(t, UpdateOption(h.OptionKey, helperJSON(cfg)))
	require.Equal(t, 4, calls)
	require.NoError(t, common.UnmarshalJsonStr(common.OptionMap[h.OptionKey], &cfg))
	require.Empty(t, cfg.Deployment.Version)
	require.Equal(t, m.Version, cfg.ResolvedVersion)
	require.NotContains(t, common.OptionMap[h.OptionKey], "manifest_sha256")
	r, revision, err := HelperRelease(context.Background())
	require.NoError(t, err)
	require.Equal(t, cfg.Revision, revision)
	require.Equal(t, h.Digest(raw), r.Pin)
	for _, arch := range []string{"x64", "arm64"} {
		exe, err := r.Publish(context.Background(), arch, "v1.test."+strings.Repeat("a", 80))
		require.NoError(t, err)
		require.Len(t, exe, m.Assets[arch].Size)
	}
	require.Equal(t, 4, calls)
	prior := common.OptionMap[h.OptionKey]
	http.DefaultTransport = helperReleaseTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 404, Body: http.NoBody}, nil
	})
	require.Error(t, UpdateOption(h.OptionKey, helperJSON(cfg)))
	require.Equal(t, prior, common.OptionMap[h.OptionKey])
	_, stillActive, err := HelperRelease(context.Background())
	require.NoError(t, err)
	require.Equal(t, revision, stillActive)
}
