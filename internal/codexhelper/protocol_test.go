package codexhelper

import (
	"context"
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type memory struct {
	cfg          Settings
	grant        Grant
	denied, fail bool
}

func (m *memory) Current(context.Context) (Settings, error)                      { return m.cfg, nil }
func (m *memory) PrepareKey(context.Context, int, Settings) (GrantWriter, error) { return m, nil }
func (m *memory) Insert(_ context.Context, g Grant) error                        { m.grant = g; return nil }
func (m *memory) Lookup(_ context.Context, d string) (Grant, error) {
	if d != m.grant.Digest {
		return Grant{}, ErrInvalid
	}
	return m.grant, nil
}

func (m *memory) Bind(_ context.Context, _, b string, _ int64) error {
	m.grant.Instance = b
	return nil
}

func (m *memory) Credential(_ context.Context, u, id int, _ string, _ int64) (string, error) {
	if u != 7 || id != 11 || m.denied {
		return "", ErrDenied
	}
	return "sk-test-key", nil
}

func (m *memory) Publish(_ context.Context, _, token string) ([]byte, error) {
	if m.fail {
		return nil, ErrUnavailable
	}
	return []byte(token), nil
}

func TestGrantLifecycle(t *testing.T) {
	ctx := context.Background()
	origin := "https://example.org"
	now := time.Unix(12345, 0)
	m := &memory{cfg: Defaults(origin)}
	m.cfg.Enabled = true
	s := Service{Store: m, Publisher: m, Keys: Keyring{origin, "k1", map[string][]byte{"k1": make([]byte, 32)}}, Version: "1.0.0", Clock: func() time.Time { return now }}
	d := Download{TokenID: 11, Arch: "x64", AllowFullAccess: true, URL: m.cfg.URL}
	_, err := s.Issue(ctx, 9, d)
	require.ErrorIs(t, err, ErrDenied)
	m.fail = true
	_, err = s.Issue(ctx, 7, d)
	require.ErrorIs(t, err, ErrUnavailable)
	require.Empty(t, m.grant.Digest)
	m.fail = false
	b, err := s.Issue(ctx, 7, d)
	require.NoError(t, err)
	token := string(b)
	require.NotContains(t, token, "test-key")
	require.NotContains(t, token, origin)
	instance := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	other := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))
	check := Request{"check", s.Version, "x64"}
	apply := Request{"apply", s.Version, "x64"}
	otherSite := s
	otherSite.Keys.Origin = "https://other.example.org"
	_, err = otherSite.Redeem(ctx, check, token, instance)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = s.Redeem(ctx, apply, token, instance)
	require.ErrorIs(t, err, ErrCheck)
	for _, r := range []Request{{"check", "2", "x64"}, {"check", s.Version, "arm64"}} {
		_, err = s.Redeem(ctx, r, token, instance)
		require.ErrorIs(t, err, ErrInvalid)
	}
	_, err = s.Redeem(ctx, check, token+"a", instance)
	require.ErrorIs(t, err, ErrInvalid)
	result, err := s.Redeem(ctx, check, token, instance)
	require.NoError(t, err)
	require.IsType(t, Check{}, result)
	_, err = s.Redeem(ctx, check, token, other)
	require.ErrorIs(t, err, ErrConflict)
	_, err = s.Redeem(ctx, apply, token, other)
	require.ErrorIs(t, err, ErrConflict)
	m.cfg.FullAccess = true
	m.cfg.Remote = true
	m.cfg.Model = "updated"
	m.cfg.TTL = 5
	now = now.Add(3599 * time.Second)
	result, err = s.Redeem(ctx, apply, token, instance)
	require.NoError(t, err)
	cfg := result.(Config)
	require.False(t, cfg.FullAccess)
	require.Equal(t, "updated", cfg.Model)
	require.Equal(t, "OpenAI", cfg.ProviderName)
	require.Equal(t, "sk-test-key", cfg.APIKey)
	m.cfg.URL = "https://other.org/v1"
	_, err = s.Redeem(ctx, apply, token, instance)
	require.ErrorIs(t, err, ErrChanged)
	m.cfg.URL = d.URL
	m.denied = true
	_, err = s.Redeem(ctx, apply, token, instance)
	require.ErrorIs(t, err, ErrDenied)
	m.denied = false
	now = now.Add(time.Second)
	_, err = s.Redeem(ctx, apply, token, instance)
	require.ErrorIs(t, err, ErrExpired)
}

func TestTrustedDeployment(t *testing.T) {
	cfg := Defaults("https://example.org")
	cfg.Enabled = true
	require.NoError(t, cfg.Validate([]string{cfg.URL}))
	for _, url := range []string{"http://example.org/v1", "https://a@example.org/v1", "https://example.org/v1?q=x", "https://example.org/../v1", "https://example.org/v1#x"} {
		cfg.URL = url
		require.Error(t, cfg.Validate([]string{url}), url)
	}
	cfg.URL = "https://example.org/v1"
	cfg.ProviderID = "openai"
	require.Error(t, cfg.Validate([]string{cfg.URL}))
}

func TestHelperAPIURL(t *testing.T) {
	const site = "https://example.org"
	for _, tc := range []struct{ input, trusted, want string }{
		{site, site + "/v1", site + "/v1"},
		{site + "/", site, site + "/v1"},
		{site + "/v1", site + "/", site + "/v1"},
		{site + "/v1/", site + "/v1", site + "/v1"},
		{site + "/proxy", site + "/proxy/v1", site + "/proxy/v1"},
		{site + "/proxy/", " " + site + "/proxy ", site + "/proxy/v1"},
		{site + "/proxy/v1/", site + "/proxy", site + "/proxy/v1"},
	} {
		cfg := Defaults(site)
		cfg.Enabled, cfg.URL = true, tc.input
		require.NoError(t, cfg.Validate([]string{"https://other.org", tc.trusted}), tc.input)
		require.Equal(t, tc.want, cfg.URL)
		require.NoError(t, cfg.Validate([]string{tc.want}))
		require.Equal(t, tc.want, cfg.URL)
	}
	for _, raw := range []string{"", "http://example.org", "https://a@example.org", site + "/?", site + "#", site + "//", site + "/../", site + "/%76%31"} {
		cfg := Defaults(site)
		cfg.Enabled, cfg.URL = true, raw
		require.Error(t, cfg.Validate([]string{raw}), raw)
	}
	cfg := Defaults(site)
	cfg.Enabled, cfg.URL = true, site
	require.Error(t, cfg.Validate([]string{"https://other.org", site + "/proxy"}))
	require.Equal(t, site, cfg.URL)
}

func TestQuickSetupKeyNames(t *testing.T) {
	q := QuickSetup{Name: "My key"}
	require.Equal(t, "My key-2", q.NextKeyName([]string{"My key-3", "my key-1"}))

	// A 50-byte base needs more room when the suffix grows to two digits.
	q.Name = strings.Repeat("名", 16) + "ab"
	var used []string
	for n := 1; n <= 9; n++ {
		name := q.NextKeyName(used)
		require.Equal(t, strings.Repeat("名", 16)+"-"+strconv.Itoa(n), name)
		used = append(used, name)
	}
	require.Equal(t, strings.Repeat("名", 15)+"-10", q.NextKeyName(used))
}

func TestQuickSetupPolicy(t *testing.T) {
	ctx := context.Background()
	site := "https://example.org"
	m := &memory{cfg: Defaults(site)}
	m.cfg.Enabled, m.cfg.FullAccess = true, true
	s := Service{Store: m, Publisher: m, Keys: Keyring{site, "k1", map[string][]byte{"k1": make([]byte, 32)}}, Version: "1.0.0", Clock: time.Now}
	d := Download{QuickSetup: true, URL: m.cfg.URL, Arch: "x64"}
	for _, invalid := range []Download{
		{QuickSetup: true, Arch: d.Arch, URL: d.URL, TokenID: 11},
		{QuickSetup: true, Arch: d.Arch, URL: d.URL, AllowFullAccess: true},
		{QuickSetup: true, Arch: "invalid", URL: d.URL},
		{Arch: d.Arch, URL: d.URL},
	} {
		_, err := s.Issue(ctx, 7, invalid)
		require.ErrorIs(t, err, ErrInput)
	}
	q := m.cfg.KeyDefaults()
	require.True(t, q.Enabled)
	require.Empty(t, q.Group)
	q.Enabled = false
	m.cfg.QuickSetup = &q
	_, err := s.Issue(ctx, 7, d)
	require.ErrorIs(t, err, ErrDenied)
	q.Enabled = true
	m.fail = true
	_, err = s.Issue(ctx, 7, d)
	require.ErrorIs(t, err, ErrUnavailable)
	require.Empty(t, m.grant.Digest)
	q.LifetimeDays = -1
	require.Error(t, m.cfg.Validate([]string{d.URL}))
	q.LifetimeDays = 0
	q.Name = strings.Repeat("名", 17)
	require.Error(t, m.cfg.Validate([]string{d.URL}))
}
