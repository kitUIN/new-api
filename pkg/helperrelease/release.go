package helperrelease

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"debug/pe"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	h "github.com/QuantumNous/new-api/internal/codexhelper"
)

const maxSize = 64 << 20

var (
	repoPattern    = regexp.MustCompile(`^[a-zA-Z0-9_-]+/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$`)
	versionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	keyIDPattern   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
	grantPattern   = regexp.MustCompile(`^v1\.[A-Za-z][A-Za-z0-9_-]{0,63}\.[A-Za-z0-9_-]{80}$`)
	hostLabel      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	numericLabel   = regexp.MustCompile(`^([0-9]+|0x[0-9a-f]*)$`)
	downloadLock   sync.Mutex
	slots          = make(chan struct{}, 2)
)

type Asset struct {
	Name   string `json:"name"`
	SHA    string `json:"sha256"`
	Offset int    `json:"offset"`
	Size   int    `json:"size"`
}

type Manifest struct {
	Version         string           `json:"version"`
	PublicKey       string           `json:"ed25519_public_key"`
	ResourceVersion int              `json:"resource_version"`
	ID              int              `json:"resource_id"`
	Capacity        int              `json:"capacity"`
	Assets          map[string]Asset `json:"assets"`
}

type Release struct {
	Keys                            h.Keyring
	Repo, Version, Pin, Dir, Signer string
	signingKey                      ed25519.PrivateKey
}

func env(name string) string { return strings.TrimSpace(os.Getenv("CODEX_HELPER_" + name)) }
func Origin() string         { return env("ORIGIN") }
func TrustedURLs() []string {
	if env("API_URLS") == "" {
		return []string{Origin() + "/v1"}
	}
	return strings.Split(env("API_URLS"), ",")
}

func validSHA(pin string) bool { v, err := hex.DecodeString(pin); return err == nil && len(v) == 32 }

// Match the helper's canonical HTTPS origin check before signing a download.
func validConfigOrigin(origin string) bool {
	if !h.OriginOK(origin) {
		return false
	}
	u, _ := url.Parse(origin)
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || n == 443 || port[0] == '0' {
			return false
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return false
	}
	host := u.Hostname()
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.String() == host && addr.Is6() == strings.HasPrefix(u.Host, "[") && !addr.Is4In6()
	}
	if len(host) > 253 || strings.HasPrefix(u.Host, "[") {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	// Numeric final labels may be interpreted as non-canonical IPv4 addresses.
	return !numericLabel.MatchString(labels[len(labels)-1])
}

func Load() (Release, error) {
	r := Release{Repo: env("REPOSITORY"), Version: env("VERSION"), Pin: strings.ToLower(env("MANIFEST_SHA256")), Dir: env("CACHE"), Signer: env("SIGNER")}
	if r.Dir == "" {
		r.Dir = filepath.Join("data", "codex-helper")
	}
	r.Keys = h.Keyring{Origin: Origin(), Keys: make(map[string][]byte)}
	if !validConfigOrigin(r.Keys.Origin) || !repoPattern.MatchString(r.Repo) || !versionPattern.MatchString(r.Version) || len(r.Version) > 64 || !validSHA(r.Pin) || (r.Signer != "" && !filepath.IsAbs(r.Signer)) {
		return r, errors.New("invalid ChatGPT helper release, origin, manifest pin or signing adapter")
	}
	seed, err := base64.StdEncoding.Strict().DecodeString(env("SIGNING_SEED"))
	if err != nil || len(seed) != ed25519.SeedSize || bytes.Equal(seed, make([]byte, ed25519.SeedSize)) {
		return r, errors.New("invalid or missing CODEX_HELPER_SIGNING_SEED")
	}
	for _, pair := range strings.Split(env("KEYS"), ",") {
		id, encoded, ok := strings.Cut(pair, ":")
		key, err := base64.StdEncoding.DecodeString(encoded)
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
	return r, nil
}

var client = &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	host := req.URL.Hostname()
	if len(via) > 4 || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Port() != "" || (host != "github.com" && host != "release-assets.githubusercontent.com" && host != "objects.githubusercontent.com") {
		return h.ErrUnavailable
	}
	return nil
}}

func readBounded(reader io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, h.ErrUnavailable
	}
	return b, nil
}

func readFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBounded(f, limit)
}

// Cache only content-addressed, verified Release assets. Recheck on every use.
func (r Release) fetch(ctx context.Context, name, pin string, limit int64) ([]byte, error) {
	if !validSHA(pin) {
		return nil, h.ErrUnavailable
	}
	dst := filepath.Join(r.Dir, pin)
	downloadLock.Lock()
	defer downloadLock.Unlock()
	if b, err := readFile(dst, limit); err == nil && h.Digest(b) == pin {
		return b, nil
	}
	url := fmt.Sprintf("https://github.com/%s/releases/download/v%s/%s", r.Repo, r.Version, name)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, h.ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ChatGPT helper Release %s returned %d", name, res.StatusCode)
	}
	b, err := readBounded(res.Body, limit)
	if err != nil || h.Digest(b) != pin {
		return nil, errors.New("ChatGPT helper Release integrity check failed")
	}
	if err = os.MkdirAll(r.Dir, 0700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(r.Dir, "download-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	closeErr := tmp.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if err = os.Rename(tmp.Name(), dst); err != nil {
		return nil, err
	}
	return b, nil
}

func (r Release) template(ctx context.Context, arch string) ([]byte, Asset, error) {
	var m Manifest
	b, err := r.fetch(ctx, "manifest.json", r.Pin, 16384)
	if err != nil {
		return nil, Asset{}, err
	}
	if common.Unmarshal(b, &m) != nil || m.Version != r.Version || m.ResourceVersion != h.ResourceVersion ||
		m.ID != h.ResourceID || m.Capacity != h.ResourceSize || (arch != "x64" && arch != "arm64") {
		return nil, Asset{}, errors.New("ChatGPT helper manifest does not match this deployment")
	}
	if len(r.signingKey) != ed25519.PrivateKeySize || m.PublicKey != base64.StdEncoding.EncodeToString(r.signingKey.Public().(ed25519.PublicKey)) {
		return nil, Asset{}, errors.New("ChatGPT helper template public key does not match the signing key")
	}
	asset := m.Assets[arch]
	name := "ChatGPTHelper-" + arch + ".exe"
	if asset.Name != name {
		return nil, asset, errors.New("unexpected ChatGPT helper template name")
	}
	exe, err := r.fetch(ctx, name, asset.SHA, maxSize)
	if err != nil {
		return nil, asset, err
	}
	if err = validate(exe, asset, arch); err != nil {
		return nil, asset, err
	}
	return exe, asset, nil
}

const codexHelperMagic = "CODEX-HELPER-3\n"

// The signed message must start with the exact marker of the pinned template.
func blankResourceMagic(block []byte) string {
	if len(block) != h.ResourceSize {
		return ""
	}
	switch magic := string(bytes.TrimRight(block, "\x00")); magic {
	case h.Magic, codexHelperMagic:
		return magic
	default:
		return ""
	}
}

func validate(exe []byte, a Asset, arch string) error {
	if len(exe) != a.Size || a.Offset <= 0 || a.Offset > len(exe)-h.ResourceSize {
		return h.ErrUnavailable
	}
	f, err := pe.NewFile(bytes.NewReader(exe))
	if err != nil {
		return h.ErrUnavailable
	}
	defer f.Close()
	opt, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || opt.DataDirectory[4].Size != 0 || f.Machine != map[string]uint16{"x64": pe.IMAGE_FILE_MACHINE_AMD64, "arm64": pe.IMAGE_FILE_MACHINE_ARM64}[arch] {
		return h.ErrUnavailable
	}
	sec := f.Section(".rsrc")
	if sec == nil || a.Offset < int(sec.Offset) || a.Offset+h.ResourceSize > int(sec.Offset)+int(sec.Size) {
		return h.ErrUnavailable
	}
	block := exe[a.Offset : a.Offset+h.ResourceSize]
	if blankResourceMagic(block) == "" {
		return h.ErrUnavailable
	}
	return nil
}

func (r Release) run(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	program := r.Signer
	if runtime.GOOS == "windows" && strings.EqualFold(filepath.Ext(program), ".ps1") {
		args = append([]string{"-NoProfile", "-NonInteractive", "-File", program}, args...)
		program = filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	}
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = []string{}
	for _, v := range os.Environ() {
		name, _, _ := strings.Cut(v, "=")
		switch strings.ToUpper(name) {
		case "SYSTEMROOT", "WINDIR", "PATH", "TEMP", "TMP", "USERPROFILE", "HOME", "LOCALAPPDATA", "APPDATA", "PROGRAMFILES", "PROGRAMFILES(X86)", "PROGRAMDATA", "COMSPEC", "SYSTEMDRIVE", "OS", "PSMODULEPATH":
			cmd.Env = append(cmd.Env, v)
		}
	}
	if cmd.Run() != nil {
		return errors.New("ChatGPT helper signing adapter failed")
	}
	return nil
}

func (r Release) Prepare(ctx context.Context) error {
	for _, arch := range []string{"x64", "arm64"} {
		if _, _, err := r.template(ctx, arch); err != nil {
			return err
		}
	}
	if r.Signer != "" {
		return r.run(ctx, "check", r.Pin, r.Keys.Origin)
	}
	return nil
}

// Only the deployment origin bound to the grant may receive it. The user's
// selected inference URL is a separate setting returned at redemption.
func (r Release) writeResource(block []byte, arch, grant string) error {
	origin := r.Keys.Origin
	magic := blankResourceMagic(block)
	if magic == "" || (arch != "x64" && arch != "arm64") ||
		!validConfigOrigin(origin) || !grantPattern.MatchString(grant) || !versionPattern.MatchString(r.Version) {
		return h.ErrInput
	}
	if len(r.signingKey) != ed25519.PrivateKeySize {
		return h.ErrUnavailable
	}
	// Signing the policy prevents stripping a required Authenticode signature.
	mode := "ed25519"
	if r.Signer != "" {
		mode = "ed25519+authenticode"
	}
	message := magic + strings.Join([]string{r.Version, arch, mode, origin, grant}, "\n")
	if len(message)+1+base64.RawURLEncoding.EncodedLen(ed25519.SignatureSize) >= len(block) {
		return h.ErrInput
	}
	sig := ed25519.Sign(r.signingKey, []byte(message))
	n := copy(block, message+"\n"+base64.RawURLEncoding.EncodeToString(sig))
	clear(block[n:])
	return nil
}

func (r Release) Publish(ctx context.Context, arch, grant string) ([]byte, error) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	default:
		return nil, h.ErrUnavailable
	}
	exe, a, err := r.template(ctx, arch)
	if err != nil {
		return nil, err
	}
	if err = r.writeResource(exe[a.Offset:a.Offset+h.ResourceSize], arch, grant); err != nil {
		return nil, err
	}
	if r.Signer == "" {
		return exe, nil
	}
	dir, err := os.MkdirTemp("", "codex-sign-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "ChatGPTHelper.exe")
	if err = os.WriteFile(path, exe, 0600); err != nil {
		return nil, err
	}
	if err = r.run(ctx, "sign", path, arch); err != nil {
		return nil, err
	}
	if err = r.run(ctx, "verify", path, arch); err != nil {
		return nil, err
	}
	signed, err := readFile(path, maxSize+1<<20)
	if err != nil || !sameImage(exe, signed) {
		return nil, h.ErrUnavailable
	}
	return signed, nil
}

// Authenticode changes only the checksum, certificate directory and appended signature.
func sameImage(exe, signed []byte) bool {
	if len(exe) < 64 || len(signed) <= len(exe) {
		return false
	}
	opt := int(binary.LittleEndian.Uint32(exe[60:])) + 24
	if opt < 24 || opt > len(exe)-152 {
		return false
	}
	check, cert := opt+64, opt+144
	offset := int(binary.LittleEndian.Uint32(signed[cert:]))
	size := int(binary.LittleEndian.Uint32(signed[cert+4:]))
	return size >= 8 && offset == (len(exe)+7)&^7 && size == len(signed)-offset &&
		bytes.Equal(exe[:check], signed[:check]) && bytes.Equal(exe[check+4:cert], signed[check+4:cert]) &&
		bytes.Equal(exe[cert+8:], signed[cert+8:len(exe)]) && bytes.Equal(signed[len(exe):offset], make([]byte, offset-len(exe)))
}
