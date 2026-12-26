package helperrelease

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	h "github.com/QuantumNous/new-api/internal/codexhelper"
	"github.com/stretchr/testify/require"
)

func TestResolveGitHubRelease(t *testing.T) {
	original := client.Transport
	t.Cleanup(func() { client.Transport = original })
	const manifest = `{"version":"1.2.3"}`
	pin := h.Digest([]byte(manifest))
	metadata := `{"tag_name":"v1.2.3","assets":[{"name":"manifest.json","digest":"sha256:` + pin + `"}]}`
	for _, tc := range []struct {
		version, endpoint, body string
		valid                   bool
	}{
		{"", "latest", metadata, true},
		{"1.2.3", "tags/v1.2.3", metadata, true},
		{"", "latest", strings.Replace(metadata, "sha256:"+pin, "", 1), true},
		{"1.2.4", "tags/v1.2.4", metadata, false},
		{"", "latest", strings.Replace(metadata, "v1.2.3", "v1.2.3/other", 1), false},
		{"", "latest", strings.Replace(metadata, "manifest.json", "other", 1), false},
		{"", "latest", strings.Replace(metadata, pin, "bad", 1), false},
		{"", "latest", strings.Replace(metadata, "sha256:", "sha1:", 1), false},
		{"", "latest", `{"draft":true,` + metadata[1:], false},
		{"", "latest", `{"prerelease":true,` + metadata[1:], false},
	} {
		r := Release{Repo: "org/helper", Version: tc.version, Dir: t.TempDir()}
		downloads := 0
		client.Transport = transport(func(req *http.Request) (*http.Response, error) {
			body := tc.body
			if req.URL.Host == "github.com" {
				downloads++
				require.Equal(t, "/org/helper/releases/download/v1.2.3/manifest.json", req.URL.Path)
				body = manifest
			} else {
				require.Equal(t, "https://api.github.com/repos/org/helper/releases/"+tc.endpoint, req.URL.String())
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		err := r.Resolve(context.Background())
		if !tc.valid {
			require.Error(t, err, tc.body)
			require.Empty(t, r.Pin)
			require.Equal(t, tc.version, r.Version)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, "1.2.3", r.Version)
		require.Equal(t, pin, r.Pin)
		_, err = r.fetch(context.Background(), "manifest.json", r.Pin, 16384)
		require.NoError(t, err)
		require.Equal(t, 1, downloads)
	}
}
