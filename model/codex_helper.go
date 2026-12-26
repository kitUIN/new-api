package model

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/QuantumNous/new-api/common"
	h "github.com/QuantumNous/new-api/internal/codexhelper"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func parseHelper(raw string) (h.Settings, error) {
	var cfg HelperSettings
	if common.UnmarshalJsonStr(raw, &cfg) != nil {
		return h.Settings{}, errors.New("invalid ChatGPT helper settings")
	}
	err := cfg.validate()
	return cfg.Settings, err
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

// HelperKey is prepared without a database write. A signed download resolves
// the key and commits its grant under the same user lock.
type HelperKey struct {
	Token     Token
	UserGroup string
	Revision  int64
	ClientIP  string
}

func (k HelperKey) Insert(ctx context.Context, grant h.Grant) error {
	if k.Token.UserId != grant.UserID || grant.AllowFullAccess || grant.TokenID != 0 {
		return h.ErrInput
	}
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
		grant.TokenID, err = k.resolveTokenID(tx, cfg, grant.IssuedAt)
		if err != nil {
			return err
		}
		if time.Now().Unix() >= grant.ExpiresAt {
			return h.ErrExpired
		}
		return tx.Create(&grant).Error
	})
}

func (k HelperKey) resolveTokenID(tx *gorm.DB, cfg h.Settings, issuedAt int64) (int, error) {
	var candidates []Token
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND name = ? AND status = ?", k.Token.UserId, k.Token.Name, common.TokenStatusEnabled).
		Order("id DESC").Find(&candidates).Error
	if err != nil {
		return 0, err
	}
	now := time.Now().Unix()
	for i := range candidates {
		token := &candidates[i]
		// Check the exact name even on databases with case-insensitive collations.
		if token.Name == k.Token.Name && !k.Token.groupChanged(token) &&
			token.helperActive(now) && token.AllowsHelperRequest(k.ClientIP, cfg.Model) {
			return token.Id, nil
		}
	}

	var count int64
	if err := tx.Model(&Token{}).Where("user_id = ?", k.Token.UserId).Count(&count).Error; err != nil {
		return 0, err
	}
	if count >= int64(operation_setting.GetMaxUserTokens()) {
		return 0, h.ErrKeyLimit
	}
	key, err := common.GenerateKey()
	if err != nil {
		return 0, err
	}
	k.Token.Key = key
	k.Token.CreatedTime, k.Token.AccessedTime = issuedAt, issuedAt
	if days := cfg.KeyDefaults().LifetimeDays; days > 0 {
		k.Token.ExpiredTime = issuedAt + days*86400
	}
	if err := tx.Create(&k.Token).Error; err != nil {
		return 0, err
	}
	return k.Token.Id, nil
}

func (token *Token) helperActive(now int64) bool {
	return token.Status == common.TokenStatusEnabled && token.Key != "" &&
		(token.ExpiredTime == -1 || token.ExpiredTime > now) && (token.UnlimitedQuota || token.RemainQuota > 0)
}

func (token *Token) AllowsHelperRequest(ip, name string) bool {
	if ips := token.GetIpLimits(); len(ips) > 0 && !common.IsIpInCIDRList(net.ParseIP(ip), ips) {
		return false
	}
	return !token.ModelLimitsEnabled || token.GetModelLimitsMap()[name]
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
	if err != nil || !token.helperActive(now) {
		return Token{}, "", h.ErrDenied
	}
	return token, group, nil
}

func CleanupHelperGrants(ctx context.Context) error {
	return DB.WithContext(ctx).Where("expires_at < ?", time.Now().Add(-24*time.Hour).Unix()).Delete(&h.Grant{}).Error
}
