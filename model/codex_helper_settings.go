package model

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	h "github.com/QuantumNous/new-api/internal/codexhelper"
	"github.com/QuantumNous/new-api/pkg/helperrelease"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Only this projection may enter the options map. Neither private keys nor
// their encrypted representation belong in a settings response.
type HelperSettings struct {
	h.Settings
	Deployment      helperrelease.Deployment `json:"deployment"`
	ResolvedVersion string                   `json:"resolved_version"`
	PublicKey       string                   `json:"public_key"`
}

type helperRecord struct {
	HelperSettings
	ManifestSHA256 string `json:"manifest_sha256"`
	Sealed         string `json:"sealed_credentials"`
}

// Older records and clients omit supports_websockets. Leave required fields
// unset so validation still rejects incomplete configurations.
func helperDecodeDefaults() HelperSettings {
	return HelperSettings{Settings: h.Settings{WebSockets: true}}
}

func (cfg *HelperSettings) validate() error {
	if err := cfg.Deployment.Validate(cfg.Enabled); err != nil {
		return err
	}
	if cfg.URL == "" && cfg.Deployment.Origin != "" {
		cfg.URL = cfg.Deployment.Origin
	}
	return cfg.Settings.Validate(cfg.Deployment.TrustedURLs())
}

func helperView(raw string) (string, error) {
	view := helperDecodeDefaults()
	if err := common.UnmarshalJsonStr(raw, &view); err != nil {
		return "", errors.New("invalid saved ChatGPT helper settings")
	}
	// An old environment-based deployment must be configured before use.
	if view.PublicKey == "" {
		view.Enabled = false
	}
	b, err := common.Marshal(view)
	return string(b), err
}

func helperCipher() (cipher.AEAD, error) {
	if common.CryptoSecret == "" {
		return nil, errors.New("ChatGPT helper credential encryption is unavailable")
	}
	key := sha256.Sum256([]byte("codex-helper-credentials:v1\x00" + common.CryptoSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (row helperRecord) aad() []byte {
	return []byte(h.OptionKey + ":" + strconv.FormatInt(row.Revision, 10) + ":" + row.PublicKey)
}

func (row helperRecord) credentials() (helperrelease.Credentials, error) {
	var c helperrelease.Credentials
	a, err := helperCipher()
	if err != nil {
		return c, err
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(row.Sealed)
	if err == nil && len(raw) >= a.Overhead() {
		plain, err := a.Open(nil, nil, raw, row.aad())
		if err == nil && common.Unmarshal(plain, &c) == nil && c.SigningSeed != "" && c.Keys != "" {
			return c, nil
		}
	}
	return c, errors.New("cannot decrypt ChatGPT helper credentials")
}

func (row *helperRecord) seal(c helperrelease.Credentials) error {
	a, err := helperCipher()
	if err != nil {
		return err
	}
	plain, err := common.Marshal(c)
	if err != nil {
		return err
	}
	row.Sealed = base64.StdEncoding.EncodeToString(a.Seal(nil, nil, plain, row.aad()))
	return nil
}

func readHelper(db *gorm.DB) (helperRecord, error) {
	var option Option
	row := helperRecord{HelperSettings: helperDecodeDefaults()}
	if err := db.Where(&Option{Key: h.OptionKey}).Take(&option).Error; err != nil {
		return row, err
	}
	if common.UnmarshalJsonStr(option.Value, &row) != nil {
		return row, errors.New("invalid saved ChatGPT helper settings")
	}
	return row, nil
}

// HelperRelease takes the release and both keys from the same committed
// revision. The request store rejects a concurrent deployment change.
func HelperRelease(ctx context.Context) (helperrelease.Release, int64, error) {
	row, err := readHelper(DB.WithContext(ctx))
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !row.Enabled) {
		return helperrelease.Release{}, 0, h.ErrDenied
	}
	if err != nil {
		return helperrelease.Release{}, 0, err
	}
	if err = row.validate(); err != nil {
		return helperrelease.Release{}, 0, err
	}
	c, err := row.credentials()
	if err != nil {
		return helperrelease.Release{}, 0, err
	}
	release, err := helperrelease.Load(row.Deployment, c, true)
	if err != nil {
		return helperrelease.Release{}, 0, err
	}
	if err = release.UseResolved(row.ResolvedVersion, row.ManifestSHA256); err != nil {
		return helperrelease.Release{}, 0, err
	}
	return release, row.Revision, nil
}

var errHelperChanged = errors.New("ChatGPT helper settings changed, reload before saving")

func saveHelper(raw string) error {
	var input struct {
		HelperSettings
		helperrelease.Credentials
	}
	input.HelperSettings = helperDecodeDefaults()
	if common.UnmarshalJsonStr(raw, &input) != nil {
		return errors.New("invalid ChatGPT helper settings")
	}
	cfg := helperRecord{HelperSettings: input.HelperSettings}
	if err := cfg.validate(); err != nil {
		return err
	}
	old, err := readHelper(DB)
	first := errors.Is(err, gorm.ErrRecordNotFound)
	if err != nil && !first {
		return err
	}
	if old.Revision != cfg.Revision {
		return errHelperChanged
	}
	var keys helperrelease.Credentials
	if old.PublicKey != "" || old.Sealed != "" {
		keys, err = old.credentials()
		if err != nil {
			return err
		}
	}
	if cfg.Enabled && keys.SigningSeed == "" && input.SigningSeed == "" {
		return errors.New("save with downloads disabled to generate the template public key first")
	}
	keys.Merge(input.Credentials)
	release, err := helperrelease.Load(cfg.Deployment, keys, cfg.Enabled)
	if err != nil {
		return err
	}
	cfg.PublicKey = release.PublicKey()
	cfg.ResolvedVersion = ""
	cfg.Revision++
	if err = cfg.seal(keys); err != nil {
		return err
	}
	// No network or signing operations under the writer lock.
	if cfg.Enabled {
		q := cfg.KeyDefaults()
		if q.Enabled && q.Group != "" && q.Group != "auto" && !constant.IsRuleAutoGroup(q.Group) && !ratio_setting.ContainsGroupRatio(q.Group) {
			return errors.New("unknown ChatGPT helper key group")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		if err = release.Resolve(ctx); err != nil {
			return err
		}
		if err = release.Prepare(ctx); err != nil {
			return err
		}
		cfg.ResolvedVersion, cfg.ManifestSHA256 = release.Version, release.Pin
	}
	encoded, err := common.Marshal(cfg)
	if err != nil {
		return err
	}
	optionUpdateMutex.Lock()
	defer optionUpdateMutex.Unlock()
	err = DB.Transaction(func(tx *gorm.DB) error {
		if first {
			return tx.Create(&Option{Key: h.OptionKey, Value: string(encoded)}).Error
		}
		current, err := readHelper(tx.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		if current.Revision != old.Revision {
			return errHelperChanged
		}
		return saveOption(tx, h.OptionKey, string(encoded))
	})
	if err != nil {
		return err
	}
	return updateOptionMap(h.OptionKey, string(encoded))
}
