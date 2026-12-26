package helperrelease

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	h "github.com/QuantumNous/new-api/internal/codexhelper"
	"github.com/stretchr/testify/require"
)

type transport func(*http.Request) (*http.Response, error)

// Matched by the Rust bootstrap verification tests.
var testKey = ed25519.NewKeyFromSeed([]byte("0123456789abcdef0123456789abcdef"))

func TestLoadSigningConfig(t *testing.T) {
	seed := base64.StdEncoding.EncodeToString(testKey.Seed())
	grantKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	d := Deployment{Origin: "https://example.org", Repository: "org/helper", Version: "1.0.0"}
	c := Credentials{Keys: "k1:" + grantKey}
	for _, invalid := range []string{"", "invalid", "YWJj", base64.StdEncoding.EncodeToString(make([]byte, 32)), grantKey} {
		c.SigningSeed = invalid
		_, err := Load(d, c, true)
		require.Error(t, err)
	}
	c.SigningSeed = seed
	r, err := Load(d, c, true)
	require.NoError(t, err)
	require.Empty(t, r.Signer)
	require.Equal(t, testKey, r.signingKey)
	require.Equal(t, filepath.Join("data", "codex-helper"), r.Dir)
	for _, path := range []string{"../bad", "data/../bad", filepath.Join(t.TempDir(), "signer"), "cmd /c"} {
		d.Signer = path
		require.Error(t, d.Validate(false))
		d.Signer = ""
		d.Cache = path
		require.Error(t, d.Validate(false))
		d.Cache = ""
	}
	d.Signer = "sign.ps1"
	require.NoError(t, d.Validate(false))
	d.Signer = ""
	d.APIURLs = "https://other.org/, https://example.org/proxy"
	require.NoError(t, d.Validate(true))
	require.Equal(t, []string{"https://other.org/v1", "https://example.org/proxy/v1"}, d.TrustedURLs())
	d.APIURLs = "http://example.org"
	require.Error(t, d.Validate(false))
}

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestReleaseIntegrity(t *testing.T) {
	ctx := context.Background()
	r := Release{Repo: "org/helper", Version: "1.0.0", Dir: t.TempDir()}
	content := []byte("template")
	pin := h.Digest(content)
	old := client.Transport
	t.Cleanup(func() { client.Transport = old })
	calls := 0
	client.Transport = transport(func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "https://github.com/org/helper/releases/download/v1.0.0/ChatGPTHelper-x64.exe", req.URL.String())
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(content))}, nil
	})
	get := func() ([]byte, error) { return r.fetch(ctx, "ChatGPTHelper-x64.exe", pin, 64) }
	file, err := get()
	require.NoError(t, err)
	file[0] = '!'
	second, err := get()
	require.NoError(t, err)
	require.Equal(t, content, second)
	require.Equal(t, 1, calls)
	require.NoError(t, os.WriteFile(filepath.Join(r.Dir, pin), []byte("corrupt"), 0600))
	_, err = get()
	require.NoError(t, err)
	require.Equal(t, 2, calls)
	pin = h.Digest([]byte("other"))
	_, err = get()
	require.Error(t, err)
}

func TestTemplateNamesAreBoundToArchitecture(t *testing.T) {
	old := client.Transport
	t.Cleanup(func() { client.Transport = old })
	for _, tc := range []struct {
		name, expected  string
		resourceVersion int
	}{
		{"ChatGPTHelper-x64.exe", "ChatGPTHelper-x64.exe", h.ResourceVersion},
		{"ChatGPTHelper-x64.exe", "", 0},
		{"ChatGPTHelper-x64.exe", "", 1},
		{"ChatGPTHelper-x64.exe", "", 2},
		{"", "", h.ResourceVersion},
		{"ChatGPTHelper-arm64.exe", "", h.ResourceVersion},
		{"../other.exe", "", h.ResourceVersion},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Manifest{
				ResourceVersion: tc.resourceVersion, Version: "1.0.0",
				PublicKey: base64.StdEncoding.EncodeToString(testKey.Public().(ed25519.PublicKey)),
				ID:        h.ResourceID, Capacity: h.ResourceSize,
				Assets: map[string]Asset{"x64": {Name: tc.name, SHA: h.Digest(nil)}},
			}
			raw, err := common.Marshal(m)
			require.NoError(t, err)
			r := Release{Repo: "org/helper", Version: m.Version, Pin: h.Digest(raw), Dir: t.TempDir(), signingKey: testKey}
			require.NoError(t, os.WriteFile(filepath.Join(r.Dir, r.Pin), raw, 0600))
			var requested string
			client.Transport = transport(func(req *http.Request) (*http.Response, error) {
				requested = filepath.Base(req.URL.Path)
				return nil, http.ErrNotSupported
			})
			_, _, err = r.template(context.Background(), "x64")
			require.Error(t, err)
			require.Equal(t, tc.expected, requested)
		})
	}
}

func TestSignedResourceMatchesRustVectors(t *testing.T) {
	grant := "v1.test." + strings.Repeat("a", 80)
	for _, tc := range []struct{ signer, mode, signature string }{
		{"", "ed25519", "V7ap8cJxARVS449ZqmwjSfq7xiJ7HdIjO_l8_SDR6Xt_5IXA8sF5_5RuSzvwRwG1TktFXbrfDBp7Sud9HwSHDA"},
		{"signer", "ed25519+authenticode", "k2q9RtFqPDNVxFKHGPeutYkUbfVRo-sAFgnJZRTDDi0mQHCn5zb2FsRxEr1KTj19ddlCoUTp4AASXVJqcqLJAA"},
	} {
		r := Release{Keys: h.Keyring{Origin: "https://example.org"}, Version: "1.0.0", signingKey: testKey, Signer: tc.signer}
		block := make([]byte, h.ResourceSize)
		copy(block, h.Magic)
		require.NoError(t, r.writeResource(block, "x64", grant))
		expected := make([]byte, 4096)
		copy(expected, "NEWAPI-CODEX-3\n1.0.0\nx64\n"+tc.mode+"\nhttps://example.org\n"+grant+"\n"+tc.signature)
		require.Equal(t, expected, block)
	}
	for _, origin := range []string{"https://config.example.org:8443", "https://127.0.0.1", "https://[::1]"} {
		r := Release{Keys: h.Keyring{Origin: origin}, Version: "1.0.0", signingKey: testKey}
		block := make([]byte, h.ResourceSize)
		copy(block, h.Magic)
		require.NoError(t, r.writeResource(block, "arm64", grant))
	}
}

// Signatures from codex-helper's src/secure.rs, using the same test key.
func TestCodexHelperV3Resource(t *testing.T) {
	grant := "v1.test." + strings.Repeat("a", 80)
	for _, tc := range []struct{ signer, mode, signature string }{
		{"", "ed25519", "ubQSpu-vbVRkvbcKwxrh6Au6hfz-30ruwPkw4jTHWggUYw4uxd9-l-IKIG1kWWL2ygKLkIgoHUzRabgFLpyyBw"},
		{"signer", "ed25519+authenticode", "4gBcGi54KaaWYuW94XsJx0xBTis5I5mCo4RTZOQ6ZncKKJUd6sXrWRp1WGGhH5N4CnbmLTipO-b4vaNq3ia6Aw"},
	} {
		r := Release{Keys: h.Keyring{Origin: "https://example.org"}, Version: "1.0.0", signingKey: testKey, Signer: tc.signer}
		block := make([]byte, h.ResourceSize)
		copy(block, "CODEX-HELPER-3\n")
		require.NoError(t, r.writeResource(block, "x64", grant))
		expected := make([]byte, h.ResourceSize)
		copy(expected, "CODEX-HELPER-3\n1.0.0\nx64\n"+tc.mode+"\nhttps://example.org\n"+grant+"\n"+tc.signature)
		require.Equal(t, expected, block)
		require.Empty(t, blankResourceMagic(block))
	}
	for _, invalid := range []string{"", "CODEX-HELPER-2\n", "CODEX-HELPER-3\n\x00!"} {
		block := make([]byte, h.ResourceSize)
		copy(block, invalid)
		require.Empty(t, blankResourceMagic(block))
	}
}

func TestResourceRejectsInvalidInputBeforeWriting(t *testing.T) {
	grant := "v1.test." + strings.Repeat("a", 80)
	check := func(origin, grant string, size int) {
		t.Helper()
		r := Release{Keys: h.Keyring{Origin: origin}, Version: "1.0.0", signingKey: testKey}
		block := make([]byte, size)
		copy(block, h.Magic)
		original := bytes.Clone(block)
		require.ErrorIs(t, r.writeResource(block, "x64", grant), h.ErrInput)
		require.Equal(t, original, block)
	}
	for _, origin := range []string{
		"", "http://example.org", "https://example.org/", "https://alice@example.org",
		"https://example.org:443", "https://example.org:65536", "https://example.org:080",
		"https://EXAMPLE.org", "https://127.1", "https://0x7f000001", "https://example.org/v1",
		"https://example.org?q", "https://example.org#fragment", "https://example.org\nother",
		"https://example.org\x00", "https://" + strings.Repeat("a", 4096),
	} {
		check(origin, grant, h.ResourceSize)
	}
	for _, bad := range []string{"", "sk-private-key", grant + "\n", grant + "\x00more", "v1.test.short", strings.Repeat("a", 4096)} {
		check("https://example.org", bad, h.ResourceSize)
	}
	check("https://example.org", grant, h.ResourceSize-1)
}

func TestSignatureDoesNotChangeImage(t *testing.T) {
	exe := make([]byte, 1024)
	binary.LittleEndian.PutUint32(exe[60:], 128)
	signed := make([]byte, 1040)
	copy(signed, exe)
	cert := 128 + 24 + 144
	binary.LittleEndian.PutUint32(signed[cert:], 1024)
	binary.LittleEndian.PutUint32(signed[cert+4:], 16)
	require.True(t, sameImage(exe, signed))
	signed[600] = 1
	require.False(t, sameImage(exe, signed))
	require.False(t, sameImage(exe, exe))
}

func TestWindowsTemplate(t *testing.T) {
	path := os.Getenv("CODEX_HELPER_TEST_TEMPLATE")
	if path == "" {
		t.Skip("set CODEX_HELPER_TEST_TEMPLATE to the x64 CI template")
	}
	exe, err := os.ReadFile(path)
	require.NoError(t, err)
	offset := -1
	for _, magic := range []string{codexHelperMagic, h.Magic} {
		blank := make([]byte, h.ResourceSize)
		copy(blank, magic)
		if offset = bytes.Index(exe, blank); offset >= 0 {
			break
		}
	}
	require.Positive(t, offset)
	asset := Asset{Size: len(exe), Offset: offset}
	require.NoError(t, validate(exe, asset, "x64"))
	require.Error(t, validate(exe, asset, "arm64"))
	exe[offset+h.ResourceSize-1] = '!'
	require.Error(t, validate(exe, asset, "x64"))
}

func TestReleaseManifestAndBothArchitectures(t *testing.T) {
	dir := os.Getenv("CODEX_HELPER_TEST_RELEASE")
	if dir == "" {
		t.Skip("set CODEX_HELPER_TEST_RELEASE to the CI dist directory")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	require.NoError(t, err)
	var m Manifest
	require.NoError(t, common.Unmarshal(raw, &m))
	r := Release{Repo: "tests/helper", Version: m.Version, Pin: h.Digest(raw), Dir: t.TempDir()}
	r.signingKey = testKey
	if encoded := os.Getenv("CODEX_HELPER_TEST_SIGNING_SEED"); encoded != "" {
		seed, err := base64.StdEncoding.DecodeString(encoded)
		require.NoError(t, err)
		require.Len(t, seed, ed25519.SeedSize)
		r.signingKey = ed25519.NewKeyFromSeed(seed)
	}
	require.NotContains(t, string(raw), `"origin"`)
	r.Keys.Origin = "https://site.example.org"
	original := client.Transport
	t.Cleanup(func() { client.Transport = original })
	client.Transport = transport(func(req *http.Request) (*http.Response, error) {
		data, err := os.Open(filepath.Join(dir, filepath.Base(req.URL.Path)))
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, Body: data}, nil
	})
	ctx := context.Background()
	require.NoError(t, r.Prepare(ctx))
	wrong := r
	wrong.signingKey = ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	require.ErrorContains(t, wrong.Prepare(ctx), "public key")
	for _, arch := range []string{"x64", "arm64"} {
		asset := m.Assets[arch]
		grant := "v1.test." + strings.Repeat("a", 80)
		exe, err := r.Publish(ctx, arch, grant)
		require.NoError(t, err)
		require.Len(t, exe, asset.Size)
		block := bytes.TrimRight(exe[asset.Offset:asset.Offset+h.ResourceSize], "\x00")
		i := bytes.LastIndexByte(block, '\n')
		require.Positive(t, i)
		sig, err := base64.RawURLEncoding.Strict().DecodeString(string(block[i+1:]))
		require.NoError(t, err)
		require.True(t, ed25519.Verify(r.signingKey.Public().(ed25519.PublicKey), block[:i], sig))
		blank, err := os.ReadFile(filepath.Join(dir, asset.Name))
		require.NoError(t, err)
		magic := blankResourceMagic(blank[asset.Offset : asset.Offset+h.ResourceSize])
		require.NotEmpty(t, magic)
		require.Equal(t, magic+r.Version+"\n"+arch+"\ned25519\n"+r.Keys.Origin+"\n"+grant, string(block[:i]))
		require.NotEqual(t, asset.SHA, h.Digest(exe))
		reloaded, _, err := r.template(context.Background(), arch)
		require.NoError(t, err)
		require.Equal(t, asset.SHA, h.Digest(reloaded))
		other := r
		other.Keys.Origin = "https://other.example.org"
		require.NoError(t, other.writeResource(reloaded[asset.Offset:asset.Offset+h.ResourceSize], arch, grant))
		require.NotEqual(t, h.Digest(exe), h.Digest(reloaded))
		require.True(t, bytes.Equal(exe[:asset.Offset], reloaded[:asset.Offset]))
		require.True(t, bytes.Equal(exe[asset.Offset+h.ResourceSize:], reloaded[asset.Offset+h.ResourceSize:]))
		other.Signer = filepath.Join(t.TempDir(), "missing-signer")
		require.Error(t, other.Prepare(ctx))
		failed, err := other.Publish(ctx, arch, grant)
		require.Error(t, err)
		require.Nil(t, failed)
	}
}
