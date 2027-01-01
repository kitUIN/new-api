package codexhelper

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/pkg/money"
)

const OptionKey = "CodexHelper"
const ResourceID = 501
const ResourceSize = 4096
const ResourceVersion = 3
const Magic = "NEWAPI-CODEX-3\n"
const maxKeyNameBytes = 50

type Settings struct {
	Revision     int64       `json:"config_revision"`
	Enabled      bool        `json:"enabled"`
	TTL          int64       `json:"grant_ttl_seconds"`
	URL          string      `json:"url"`
	ProviderID   string      `json:"provider_id"`
	ProviderName string      `json:"provider_name"`
	WebSockets   bool        `json:"supports_websockets"`
	Remote       bool        `json:"remote_compaction"`
	Model        string      `json:"model"`
	Effort       string      `json:"reasoning_effort"`
	FullAccess   bool        `json:"full_access"`
	WireAPI      string      `json:"wire_api"`
	QuickSetup   *QuickSetup `json:"quick_setup,omitempty"`
}

type QuickSetup struct {
	Enabled      bool       `json:"enabled"`
	Name         string     `json:"name"`
	Group        string     `json:"group"`
	LifetimeDays int64      `json:"lifetime_days"`
	QuotaUSD     *money.USD `json:"quota_usd"`
}

// NextKeyName uses the first available number across the user's groups.
func (q QuickSetup) NextKeyName(existing []string) string {
	used := make(map[string]bool, len(existing))
	for _, name := range existing {
		used[strings.ToLower(strings.TrimSpace(name))] = true
	}
	base := strings.TrimSpace(q.Name)
	for n := 1; ; n++ {
		suffix := "-" + strconv.Itoa(n)
		// Leave room for the suffix without splitting a UTF-8 character.
		for len(base)+len(suffix) > maxKeyNameBytes {
			_, size := utf8.DecodeLastRuneInString(base)
			base = base[:len(base)-size]
		}
		name := base + suffix
		if !used[strings.ToLower(name)] {
			return name
		}
	}
}

// Existing deployments inherit the Windows download switch and account group.
func (s Settings) KeyDefaults() QuickSetup {
	if s.QuickSetup == nil {
		return QuickSetup{Enabled: true, Name: "Codex Helper"}
	}
	return *s.QuickSetup
}

func Defaults(origin string) Settings {
	s := Settings{
		TTL: 3600, ProviderID: "custom", ProviderName: "new-api",
		Model: "gpt-6.3-astra", Effort: "high", WireAPI: "responses", WebSockets: true,
	}
	if origin != "" {
		s.URL = origin + "/v1"
	}
	return s
}

var identifier = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
var modelName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/-]{0,127}$`)
var safePath = regexp.MustCompile(`^(/[A-Za-z0-9_-]+)*/v1$`)

func OriginOK(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && raw == "https://"+u.Host && !strings.ContainsAny(u.Host, "\\%")
}

// NormalizeAPIURL returns an empty string for an invalid inference endpoint.
func NormalizeAPIURL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || !OriginOK("https://"+u.Host) || raw != "https://"+u.Host+u.Path {
		return ""
	}
	path := strings.TrimSuffix(u.Path, "/")
	if !strings.HasSuffix(path, "/v1") {
		path += "/v1"
	}
	if !safePath.MatchString(path) {
		return ""
	}
	return "https://" + u.Host + path
}

// Validate sets URL to the trusted, canonical API endpoint on success.
func (s *Settings) Validate(trusted []string) error {
	q := s.KeyDefaults()
	if strings.TrimSpace(q.Name) == "" || len(q.Name) > maxKeyNameBytes || strings.ContainsAny(q.Name, "\r\n\x00") ||
		q.Group != strings.TrimSpace(q.Group) || len(q.Group) > 255 || strings.ContainsAny(q.Group, "\r\n\x00") ||
		q.LifetimeDays < 0 || q.LifetimeDays > 36500 ||
		(q.QuotaUSD != nil && (*q.QuotaUSD <= 0 || *q.QuotaUSD > 1_000_000_000*money.Dollar)) {
		return errors.New("invalid ChatGPT helper key defaults")
	}
	if s.TTL <= 0 || s.TTL > 9223372036 {
		return errors.New("invalid grant_ttl_seconds")
	}
	if !identifier.MatchString(s.ProviderID) || slices.Contains([]string{"openai", "openai-chatgpt", "ollama", "lmstudio", "azure", "amazon-bedrock", "bedrock", "ollama-chat"}, strings.ToLower(s.ProviderID)) || strings.TrimSpace(s.ProviderName) == "" || len(s.ProviderName) > 128 || strings.ContainsAny(s.ProviderName, "\r\n\x00") {
		return errors.New("invalid provider")
	}
	if !modelName.MatchString(s.Model) || s.WireAPI != "responses" || !slices.Contains([]string{"none", "minimal", "low", "medium", "high", "xhigh"}, s.Effort) {
		return errors.New("invalid model, reasoning effort or wire API")
	}
	if !s.Enabled && s.URL == "" {
		return nil
	}
	apiURL := NormalizeAPIURL(s.URL)
	if apiURL == "" || (s.Enabled && !slices.ContainsFunc(trusted, func(raw string) bool {
		return NormalizeAPIURL(raw) == apiURL
	})) {
		return errors.New("untrusted ChatGPT helper API URL")
	}
	s.URL = apiURL
	return nil
}

type Grant struct {
	Digest          string `gorm:"primaryKey;size:64"`
	UserID          int    `gorm:"index"`
	TokenID         int
	URL             string `gorm:"type:text"`
	AllowFullAccess bool
	IssuedAt        int64
	ExpiresAt       int64  `gorm:"index"`
	Instance        string `gorm:"size:64;not null;default:''"`
	Revoked         bool
}

func (Grant) TableName() string { return "codex_helper_grants" }

type Keyring struct {
	Origin, Active string
	Keys           map[string][]byte
}

func (k Keyring) aead(id string) (cipher.AEAD, error) {
	key := k.Keys[id]
	if !identifier.MatchString(id) || len(key) != 32 || !OriginOK(k.Origin) {
		return nil, ErrUnavailable
	}
	b, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCMWithRandomNonce(b)
}

func (k Keyring) aad(id, ver, arch string) []byte {
	return []byte(strings.Join([]string{"new-api/codex-helper/1", id, k.Origin, ver, arch}, "\x00"))
}

func Digest(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }

func (k Keyring) issue(ver, arch string) (string, string, error) {
	a, e := k.aead(k.Active)
	if e != nil {
		return "", "", e
	}
	id := make([]byte, 32)
	rand.Read(id)
	sealed := a.Seal(nil, nil, id, k.aad(k.Active, ver, arch))
	return "v1." + k.Active + "." + base64.RawURLEncoding.EncodeToString(sealed), Digest(id), nil
}

func (k Keyring) open(token, ver, arch string) (string, error) {
	if len(token) > 200 {
		return "", ErrInvalid
	}
	p := strings.Split(token, ".")
	if len(p) != 3 || p[0] != "v1" {
		return "", ErrInvalid
	}
	a, e := k.aead(p[1])
	if e != nil {
		return "", ErrInvalid
	}
	b, e := base64.RawURLEncoding.Strict().DecodeString(p[2])
	if e != nil || len(b) != 32+a.Overhead() {
		return "", ErrInvalid
	}
	id, e := a.Open(nil, nil, b, k.aad(p[1], ver, arch))
	if e != nil {
		return "", ErrInvalid
	}
	return Digest(id), nil
}

var (
	ErrInvalid     = errors.New("invalid_grant")
	ErrDenied      = errors.New("access_denied")
	ErrConflict    = errors.New("instance_conflict")
	ErrCheck       = errors.New("check_required")
	ErrExpired     = errors.New("expired")
	ErrChanged     = errors.New("target_changed")
	ErrUnavailable = errors.New("helper_unavailable")
	ErrInput       = errors.New("invalid_request")
	ErrKeyLimit    = errors.New("key_limit_reached")
)

type Download struct {
	TokenID         int    `json:"token_id"`
	Arch            string `json:"arch"`
	AllowFullAccess bool   `json:"allow_full_access"`
	URL             string `json:"url"`
	QuickSetup      bool   `json:"quick_setup"`
}

type Request struct {
	Phase   string `json:"phase"`
	Version string `json:"client_version"`
	Arch    string `json:"arch"`
}

type Check struct {
	Expires     time.Time `json:"expires_at"`
	Now         time.Time `json:"server_time"`
	ExpiresUnix int64     `json:"expires_unix"`
	ServerUnix  int64     `json:"server_unix"`
}

type Config struct {
	Settings
	Expires time.Time `json:"expires_at"`
	APIKey  string    `json:"apikey"`
}

type GrantWriter interface {
	Insert(context.Context, Grant) error
}

type Store interface {
	GrantWriter
	Current(context.Context) (Settings, error)
	PrepareKey(context.Context, int, Settings) (GrantWriter, error)
	Lookup(context.Context, string) (Grant, error)
	Bind(context.Context, string, string, int64) error
	Credential(context.Context, int, int, string, int64) (string, error)
}

type Publisher interface {
	Publish(context.Context, string, string) ([]byte, error)
}

type Service struct {
	Store     Store
	Publisher Publisher
	Keys      Keyring
	Version   string
	Clock     func() time.Time
}

func validArch(arch string) bool { return arch == "x64" || arch == "arm64" }

func (s Service) Issue(ctx context.Context, user int, d Download) ([]byte, error) {
	if user <= 0 || !validArch(d.Arch) || (!d.QuickSetup && d.TokenID <= 0) ||
		(d.QuickSetup && (d.TokenID != 0 || d.AllowFullAccess)) {
		return nil, ErrInput
	}
	cfg, err := s.Store.Current(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, ErrDenied
	}
	if target := NormalizeAPIURL(d.URL); target == "" || target != cfg.URL {
		return nil, ErrChanged
	}
	var writer GrantWriter = s.Store
	if d.QuickSetup {
		if !cfg.KeyDefaults().Enabled {
			return nil, ErrDenied
		}
		writer, err = s.Store.PrepareKey(ctx, user, cfg)
	} else {
		_, err = s.Store.Credential(ctx, user, d.TokenID, cfg.Model, s.Clock().Unix())
	}
	if err != nil {
		return nil, err
	}
	token, id, err := s.Keys.issue(s.Version, d.Arch)
	if err != nil {
		return nil, err
	}
	now := s.Clock().Unix()
	grant := Grant{Digest: id, UserID: user, TokenID: d.TokenID, URL: cfg.URL, AllowFullAccess: cfg.FullAccess && d.AllowFullAccess, IssuedAt: now, ExpiresAt: now + cfg.TTL}
	exe, err := s.Publisher.Publish(ctx, d.Arch, token)
	if err != nil {
		return nil, err
	}
	// A signing failure must never leave a redeemable grant.
	latest, err := s.Store.Current(ctx)
	if err != nil {
		return nil, err
	}
	if !latest.Enabled || cfg.URL != latest.URL || cfg.Revision != latest.Revision {
		return nil, ErrChanged
	}
	if s.Clock().Unix() >= grant.ExpiresAt {
		return nil, ErrExpired
	}
	if err = writer.Insert(ctx, grant); err != nil {
		return nil, err
	}
	return exe, nil
}

func (s Service) Redeem(ctx context.Context, r Request, token, instance string) (any, error) {
	if !validArch(r.Arch) || len(r.Version) > 64 || r.Version == "" || (r.Phase != "check" && r.Phase != "apply") {
		return nil, ErrInput
	}
	cred, err := base64.RawURLEncoding.Strict().DecodeString(instance)
	if err != nil || len(cred) != 32 {
		return nil, ErrInvalid
	}
	digest, err := s.Keys.open(token, r.Version, r.Arch)
	if err != nil {
		return nil, err
	}
	g, err := s.Store.Lookup(ctx, digest)
	if err != nil {
		return nil, err
	}
	now := s.Clock().UTC()
	if now.Unix() >= g.ExpiresAt {
		return nil, ErrExpired
	}
	if g.Revoked {
		return nil, ErrDenied
	}
	binding := Digest(cred)
	if g.Instance != "" && g.Instance != binding {
		return nil, ErrConflict
	}
	if r.Phase == "apply" && g.Instance == "" {
		return nil, ErrCheck
	}
	cfg, err := s.Store.Current(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, ErrDenied
	}
	if cfg.URL != g.URL {
		return nil, ErrChanged
	}
	key, err := s.Store.Credential(ctx, g.UserID, g.TokenID, cfg.Model, now.Unix())
	if err != nil {
		return nil, err
	}
	expires := time.Unix(g.ExpiresAt, 0).UTC()
	now = s.Clock().UTC()
	if !now.Before(expires) {
		return nil, ErrExpired
	}
	if r.Phase == "check" {
		if g.Instance == "" {
			if err = s.Store.Bind(ctx, digest, binding, now.Unix()); err != nil {
				return nil, err
			}
		}
		return Check{expires, now, g.ExpiresAt, now.Unix()}, nil
	}
	if cfg.Remote {
		cfg.ProviderName = "OpenAI"
	}
	cfg.FullAccess = cfg.FullAccess && g.AllowFullAccess
	cfg.QuickSetup = nil
	return Config{cfg, expires, "sk-" + strings.TrimPrefix(key, "sk-")}, nil
}
