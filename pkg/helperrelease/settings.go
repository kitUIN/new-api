package helperrelease

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	h "github.com/QuantumNous/new-api/internal/codexhelper"
)

// Deployment is visible to root administrators only. It is intentionally
// separate from the settings embedded in the helper's redemption response.
type Deployment struct {
	Origin     string `json:"origin"`
	APIURLs    string `json:"api_urls"`
	Repository string `json:"repository"`
	Version    string `json:"version"`
	Cache      string `json:"cache"`
	Signer     string `json:"signer"`
}

type Credentials struct {
	SigningSeed string `json:"signing_seed"`
	Keys        string `json:"keys"`
}

// Empty inputs preserve existing keys. Generate independent keys on first save.
func (c *Credentials) Merge(input Credentials) {
	if seed := strings.TrimSpace(input.SigningSeed); seed != "" {
		c.SigningSeed = seed
	}
	if keys := strings.TrimSpace(input.Keys); keys != "" {
		c.Keys = keys
	}
	if c.SigningSeed == "" {
		c.SigningSeed = randomKey()
	}
	if c.Keys == "" {
		c.Keys = "k1:" + randomKey()
	}
}

func randomKey() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.StdEncoding.EncodeToString(b[:])
}

func (d Deployment) TrustedURLs() []string {
	if d.APIURLs == "" {
		return []string{d.Origin}
	}
	return strings.Split(d.APIURLs, ",")
}

var fileName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,126}$`)

// Disabled drafts may omit release metadata while the operator builds templates.
func (d *Deployment) Validate(enabled bool) error {
	d.Origin = strings.TrimSpace(d.Origin)
	d.Repository = strings.TrimSpace(d.Repository)
	d.Version = strings.TrimSpace(d.Version)
	if len(d.Version) > 1 {
		d.Version = strings.TrimPrefix(d.Version, "v")
	}
	d.APIURLs = strings.TrimSpace(d.APIURLs)
	d.Cache = strings.TrimSpace(d.Cache)
	d.Signer = strings.TrimSpace(d.Signer)
	if (enabled || d.Origin != "") && !validConfigOrigin(d.Origin) {
		return errors.New("invalid ChatGPT helper HTTPS origin")
	}
	if (enabled || d.Repository != "") && (!repoPattern.MatchString(d.Repository) || len(d.Repository) > 160) {
		return errors.New("invalid ChatGPT helper GitHub repository")
	}
	if d.Version != "" && (!versionPattern.MatchString(d.Version) || len(d.Version) > 64) {
		return errors.New("invalid ChatGPT helper release version")
	}
	if d.APIURLs != "" {
		urls := strings.Split(d.APIURLs, ",")
		for i, raw := range urls {
			urls[i] = h.NormalizeAPIURL(raw)
			if urls[i] == "" {
				return errors.New("invalid ChatGPT helper API allowlist")
			}
		}
		d.APIURLs = strings.Join(urls, ",")
	}
	if d.Cache == "" {
		d.Cache = "data/codex-helper"
	}
	if name, ok := strings.CutPrefix(d.Cache, "data/"); !ok || !validName(name) {
		return errors.New("invalid ChatGPT helper cache directory (use data/<name>)")
	}
	if d.Signer != "" && !validName(d.Signer) {
		return errors.New("ChatGPT helper signer must be a file name in codex-helper-signers")
	}
	return nil
}

func validName(name string) bool {
	return fileName.MatchString(name) && !strings.HasSuffix(name, ".") && filepath.IsLocal(name)
}

// A web setting may select only an adapter installed by the server operator.
// Never pass an arbitrary path or command from a settings request to exec.
func signerPath(name string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(filepath.Dir(exe), "codex-helper-signers")
	path := filepath.Join(dir, name)
	f, err := os.Lstat(path)
	if err != nil || !f.Mode().IsRegular() {
		return "", errors.New("ChatGPT helper signing adapter is not installed")
	}
	return path, nil
}

func Load(d Deployment, c Credentials, enabled bool) (Release, error) {
	if err := d.Validate(enabled); err != nil {
		return Release{}, err
	}
	r := Release{Repo: d.Repository, Version: d.Version, Dir: filepath.FromSlash(d.Cache)}
	r.Keys = h.Keyring{Origin: d.Origin, Keys: make(map[string][]byte)}
	seed, err := base64.StdEncoding.Strict().DecodeString(c.SigningSeed)
	if err != nil || len(seed) != ed25519.SeedSize || bytes.Equal(seed, make([]byte, ed25519.SeedSize)) {
		return r, errors.New("invalid ChatGPT helper signing seed")
	}
	for _, pair := range strings.Split(c.Keys, ",") {
		id, encoded, ok := strings.Cut(strings.TrimSpace(pair), ":")
		key, err := base64.StdEncoding.Strict().DecodeString(encoded)
		if !ok || err != nil || len(key) != 32 || !keyIDPattern.MatchString(id) || r.Keys.Keys[id] != nil {
			return r, errors.New("invalid ChatGPT helper keyring")
		}
		if bytes.Equal(key, seed) {
			return r, errors.New("ChatGPT helper signing and grant keys must be independent")
		}
		if r.Keys.Active == "" {
			r.Keys.Active = id
		}
		r.Keys.Keys[id] = key
	}
	r.signingKey = ed25519.NewKeyFromSeed(seed)
	if enabled && d.Signer != "" {
		r.Signer, err = signerPath(d.Signer)
	}
	return r, err
}

func (r Release) PublicKey() string {
	return base64.StdEncoding.EncodeToString(r.signingKey.Public().(ed25519.PublicKey))
}
