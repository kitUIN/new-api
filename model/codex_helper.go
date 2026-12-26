package model

import (
	"context"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	h "github.com/QuantumNous/new-api/internal/codexhelper"
	"github.com/QuantumNous/new-api/pkg/helperrelease"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func helperJSON(cfg h.Settings) string { b, _ := common.Marshal(cfg); return string(b) }
func parseHelper(raw string) (h.Settings, error) {
	var s h.Settings
	if common.UnmarshalJsonStr(raw, &s) != nil {
		return s, errors.New("invalid ChatGPT helper settings")
	}
	return s, s.Validate(helperrelease.TrustedURLs())
}

// Download and verify the templates before acquiring the option writer lock.
func saveHelper(raw string) error {
	cfg, err := parseHelper(raw)
	if err != nil {
		return err
	}
	if cfg.Enabled {
		q := cfg.KeyDefaults()
		if q.Enabled && q.Group != "" && q.Group != "auto" && !constant.IsRuleAutoGroup(q.Group) && !ratio_setting.ContainsGroupRatio(q.Group) {
			return errors.New("unknown ChatGPT helper key group")
		}
		release, err := helperrelease.Load()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		if err = release.Prepare(ctx); err != nil {
			return err
		}
	}
	optionUpdateMutex.Lock()
	defer optionUpdateMutex.Unlock()
	var encoded string
	err = DB.Transaction(func(tx *gorm.DB) error {
		var row Option
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(&Option{Key: h.OptionKey}).Take(&row).Error
		var old h.Settings
		switch {
		case err == nil:
			if common.UnmarshalJsonStr(row.Value, &old) != nil {
				return errors.New("invalid saved ChatGPT helper settings")
			}
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}
		if old.Revision != cfg.Revision {
			return errors.New("ChatGPT helper settings changed, reload before saving")
		}
		cfg.Revision++
		encoded = helperJSON(cfg)
		if row.Key == "" {
			return tx.Create(&Option{Key: h.OptionKey, Value: encoded}).Error
		}
		return saveOption(tx, h.OptionKey, encoded)
	})
	if err != nil {
		return err
	}
	return updateOptionMap(h.OptionKey, encoded)
}

type HelperStore struct{}

func (HelperStore) Current(ctx context.Context) (h.Settings, error) {
	var option Option
	err := DB.WithContext(ctx).Where(&Option{Key: h.OptionKey}).Take(&option).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return h.Settings{}, h.ErrDenied
	}
	if err != nil {
		return h.Settings{}, err
	}
	return parseHelper(option.Value)
}

func (HelperStore) Insert(ctx context.Context, g h.Grant) error {
	return DB.WithContext(ctx).Create(&g).Error
}

func (HelperStore) Lookup(ctx context.Context, digest string) (h.Grant, error) {
	var row h.Grant
	err := DB.WithContext(ctx).Where("digest = ?", digest).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = h.ErrInvalid
	}
	return row, err
}

func (s HelperStore) Bind(ctx context.Context, digest, instance string, now int64) error {
	result := DB.WithContext(ctx).Model(&h.Grant{}).Where("digest = ? AND instance = ? AND expires_at > ? AND revoked = ?", digest, "", now, false).Update("instance", instance)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		return nil
	}
	row, err := s.Lookup(ctx, digest)
	if err != nil {
		return err
	}
	if row.Revoked || row.Instance != instance {
		return h.ErrConflict
	}
	if now >= row.ExpiresAt {
		return h.ErrExpired
	}
	return nil
}

func helperUserGroup(db *gorm.DB, userID int) (string, error) {
	var user User
	err := db.Select("id", "status", "group").Where("id = ?", userID).Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && user.Status != common.UserStatusEnabled) {
		return "", h.ErrDenied
	}
	return user.Group, err
}

func HelperUserGroup(ctx context.Context, userID int) (string, error) {
	return helperUserGroup(DB.WithContext(ctx), userID)
}

// HelperKey is prepared without a database write. Only a signed download can
// commit the new key and its grant, together, under the user's token limit.
type HelperKey struct {
	Token     Token
	UserGroup string
	Revision  int64
}

func (k HelperKey) Insert(ctx context.Context, grant h.Grant) error {
	if k.Token.UserId != grant.UserID || grant.AllowFullAccess || grant.TokenID != 0 {
		return h.ErrInput
	}
	key, err := common.GenerateKey()
	if err != nil {
		return err
	}
	k.Token.Key = key
	k.Token.CreatedTime, k.Token.AccessedTime = grant.IssuedAt, grant.IssuedAt
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		lock := clause.Locking{Strength: "UPDATE"}
		group, err := helperUserGroup(tx.Clauses(lock), grant.UserID)
		if err != nil {
			return err
		}
		if group != k.UserGroup {
			return h.ErrChanged
		}
		var row Option
		if err := tx.Clauses(lock).Where(&Option{Key: h.OptionKey}).Take(&row).Error; err != nil {
			return err
		}
		cfg, err := parseHelper(row.Value)
		if err != nil {
			return err
		}
		if cfg.Revision != k.Revision || !cfg.Enabled || !cfg.KeyDefaults().Enabled || cfg.URL != grant.URL {
			return h.ErrChanged
		}
		var count int64
		if err := tx.Model(&Token{}).Where("user_id = ?", grant.UserID).Count(&count).Error; err != nil {
			return err
		}
		if count >= int64(operation_setting.GetMaxUserTokens()) {
			return h.ErrKeyLimit
		}
		if time.Now().Unix() >= grant.ExpiresAt {
			return h.ErrExpired
		}
		if days := cfg.KeyDefaults().LifetimeDays; days > 0 {
			k.Token.ExpiredTime = grant.IssuedAt + days*86400
		}
		if err := tx.Create(&k.Token).Error; err != nil {
			return err
		}
		grant.TokenID = k.Token.Id
		return tx.Create(&grant).Error
	})
}

func HelperToken(ctx context.Context, userID, tokenID int, now int64) (Token, string, error) {
	group, err := HelperUserGroup(ctx, userID)
	if err != nil {
		return Token{}, "", err
	}
	var token Token
	err = DB.WithContext(ctx).Where("id = ? AND user_id = ?", tokenID, userID).Take(&token).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return Token{}, "", err
	}
	if err != nil || token.Status != common.TokenStatusEnabled || token.Key == "" || (token.ExpiredTime != -1 && token.ExpiredTime <= now) || (!token.UnlimitedQuota && token.RemainQuota <= 0) {
		return Token{}, "", h.ErrDenied
	}
	return token, group, nil
}

func CleanupHelperGrants(ctx context.Context) error {
	return DB.WithContext(ctx).Where("expires_at < ?", time.Now().Add(-24*time.Hour).Unix()).Delete(&h.Grant{}).Error
}
