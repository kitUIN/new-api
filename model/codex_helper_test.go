package model

import (
	"context"
	"encoding/base64"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	h "github.com/QuantumNous/new-api/internal/codexhelper"
	"github.com/QuantumNous/new-api/pkg/helperrelease"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func helperJSON(cfg any) string { b, _ := common.Marshal(cfg); return string(b) }

func helperTestSecrets(t *testing.T) {
	t.Helper()
	old, previous := common.OptionMap, common.CryptoSecret
	common.OptionMap = map[string]string{}
	common.CryptoSecret = "test-helper-secret"
	t.Cleanup(func() { common.OptionMap, common.CryptoSecret = old, previous })
}

func TestCodexHelperLegacySettings(t *testing.T) {
	db := setupInvitationTestDB(t)
	require.NoError(t, db.AutoMigrate(&Option{}))
	helperTestSecrets(t)
	legacy := h.Defaults("https://example.org")
	legacy.Enabled, legacy.Revision = true, 7
	var fields map[string]any
	require.NoError(t, common.UnmarshalJsonStr(helperJSON(legacy), &fields))
	delete(fields, "supports_websockets")
	raw := helperJSON(fields)
	require.NoError(t, db.Create(&Option{Key: h.OptionKey, Value: raw}).Error)
	require.NoError(t, updateOptionMap(h.OptionKey, raw))
	var view HelperSettings
	require.NoError(t, common.UnmarshalJsonStr(common.OptionMap[h.OptionKey], &view))
	require.False(t, view.Enabled)
	require.True(t, view.WebSockets)
	require.Equal(t, legacy.URL, view.URL)
	require.Equal(t, legacy.Revision, view.Revision)
	require.Empty(t, view.PublicKey)

	// An existing deployment must also default on before an admin saves it.
	fields["deployment"] = helperrelease.Deployment{Origin: "https://example.org", Repository: "org/test"}
	active, err := parseHelper(helperJSON(fields))
	require.NoError(t, err)
	require.True(t, active.WebSockets)

	view.WebSockets = false
	view.Deployment.Origin = "https://example.org"
	view.Deployment.Version = "v1.2.3"
	view.ResolvedVersion = "9.9.9"
	view.PublicKey = "client-supplied"
	require.NoError(t, UpdateOption(h.OptionKey, helperJSON(view)))
	row, err := readHelper(db)
	require.NoError(t, err)
	require.Equal(t, "1.2.3", row.Deployment.Version)
	require.Empty(t, row.ResolvedVersion)
	require.NotEqual(t, view.PublicKey, row.PublicKey)
	require.Equal(t, legacy.Revision+1, row.Revision)
	require.Equal(t, legacy.URL, row.URL)
	require.False(t, row.WebSockets)
	current, err := (HelperStore{}).Current(t.Context())
	require.NoError(t, err)
	require.False(t, current.WebSockets)
}

func TestCodexHelperPrivateSettings(t *testing.T) {
	db := setupInvitationTestDB(t)
	require.NoError(t, db.AutoMigrate(&Option{}))
	helperTestSecrets(t)
	cfg := HelperSettings{Settings: h.Defaults(""), Deployment: helperrelease.Deployment{Origin: "https://example.org"}}
	require.NoError(t, UpdateOption(h.OptionKey, helperJSON(cfg)))
	read := func() (helperRecord, helperrelease.Credentials) {
		row, err := readHelper(db)
		require.NoError(t, err)
		keys, err := row.credentials()
		require.NoError(t, err)
		require.NotEmpty(t, row.PublicKey)
		for _, secret := range []string{keys.SigningSeed, keys.Keys, "sealed_credentials", row.Sealed} {
			require.NotContains(t, common.OptionMap[h.OptionKey], secret)
		}
		return row, keys
	}
	row, keys := read()
	require.Equal(t, "https://example.org/v1", row.URL)
	require.NotEqual(t, keys.SigningSeed, strings.TrimPrefix(keys.Keys, "k1:"))
	require.NoError(t, UpdateOption(h.OptionKey, common.OptionMap[h.OptionKey]))
	saved, preserved := read()
	require.Equal(t, keys, preserved)
	require.Equal(t, row.PublicKey, saved.PublicKey)
	require.NotEqual(t, row.Sealed, saved.Sealed)
	var option Option
	require.NoError(t, db.Take(&option).Error)
	require.NotContains(t, option.Value, keys.Keys)
	require.NotContains(t, option.Value, keys.SigningSeed)
	delete(common.OptionMap, h.OptionKey)
	require.NoError(t, updateOptionMap(h.OptionKey, option.Value))
	read()
	input := struct {
		HelperSettings
		helperrelease.Credentials
	}{HelperSettings: saved.HelperSettings}
	input.Keys = "k1:" + keys.SigningSeed
	require.Error(t, UpdateOption(h.OptionKey, helperJSON(input)))
	input.Keys = "new:" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))) + "," + keys.Keys
	require.NoError(t, UpdateOption(h.OptionKey, helperJSON(input)))
	rotated, updated := read()
	require.Equal(t, keys.SigningSeed, updated.SigningSeed)
	require.Equal(t, input.Keys, updated.Keys)
	require.ErrorIs(t, UpdateOption(h.OptionKey, helperJSON(input)), errHelperChanged)
	before := common.OptionMap[h.OptionKey]
	common.CryptoSecret = "different-secret"
	require.Error(t, UpdateOption(h.OptionKey, before))
	require.Equal(t, before, common.OptionMap[h.OptionKey])
	unchanged, err := readHelper(db)
	require.NoError(t, err)
	require.Equal(t, rotated, unchanged)
}

func TestCodexGrantConcurrentBinding(t *testing.T) {
	db := setupInvitationTestDB(t)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&h.Grant{}, &Option{}, &Token{}))
	ctx := context.Background()
	s := HelperStore{}
	require.NoError(t, s.Insert(ctx, h.Grant{Digest: "grant", ExpiresAt: 1234}))
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, credential := range []string{"first", "second"} {
		wg.Add(1)
		go func() { defer wg.Done(); results <- s.Bind(ctx, "grant", credential, 123) }()
	}
	wg.Wait()
	close(results)
	outcomes := map[error]int{}
	for err := range results {
		outcomes[err]++
	}
	require.Equal(t, 1, outcomes[nil])
	require.Equal(t, 1, outcomes[h.ErrConflict])
	g, err := s.Lookup(ctx, "grant")
	require.NoError(t, err)
	require.NoError(t, s.Bind(ctx, "grant", g.Instance, 123))
	require.ErrorIs(t, s.Bind(ctx, "grant", g.Instance, 1234), h.ErrExpired)
	helperTestSecrets(t)
	cfg := h.Defaults("https://example.org")
	input := cfg
	input.URL = "https://example.org/"
	require.NoError(t, UpdateOption(h.OptionKey, helperJSON(input)))
	saved, err := s.Current(ctx)
	require.NoError(t, err)
	require.Equal(t, cfg.URL, saved.URL)
	require.EqualValues(t, 1, saved.Revision)
	require.Error(t, UpdateOption(h.OptionKey, helperJSON(cfg)))
	saved.ProviderID = "bad.id"
	require.Error(t, UpdateOption(h.OptionKey, helperJSON(saved)))
	cfg.Revision = 1
	var view HelperSettings
	require.NoError(t, common.UnmarshalJsonStr(common.OptionMap[h.OptionKey], &view))
	require.Equal(t, cfg, view.Settings)
	user := User{Id: 7, Username: "tester", Group: "default", Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&user).Error)
	token := Token{Id: 11, UserId: 7, Key: "test", UnlimitedQuota: true, Status: common.TokenStatusEnabled, ExpiredTime: -1}
	require.NoError(t, db.Create(&token).Error)
	_, _, err = HelperToken(ctx, 8, 11, 123)
	require.ErrorIs(t, err, h.ErrDenied)
	_, _, err = HelperToken(ctx, 7, 11, 123)
	require.NoError(t, err)
	require.NoError(t, db.Model(&token).Update("status", common.TokenStatusDisabled).Error)
	_, _, err = HelperToken(ctx, 7, 11, 123)
	require.ErrorIs(t, err, h.ErrDenied)
}

func setupHelperKeyTest(t *testing.T) (*gorm.DB, HelperKey, h.Grant) {
	t.Helper()
	db := setupInvitationTestDB(t)
	require.NoError(t, db.AutoMigrate(&h.Grant{}, &Option{}, &Token{}))
	user := User{Username: "helper", Group: "default", Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&user).Error)
	cfg := HelperSettings{Settings: h.Defaults("https://example.org"), Deployment: helperrelease.Deployment{Origin: "https://example.org", Repository: "org/test", Version: "1.0.0"}}
	cfg.Enabled, cfg.Revision = true, 3
	require.NoError(t, db.Create(&Option{Key: h.OptionKey, Value: helperJSON(cfg)}).Error)
	now := time.Now().Unix()
	grant := h.Grant{IssuedAt: now, ExpiresAt: now + 60, UserID: user.Id, URL: cfg.URL}
	key := HelperKey{Token: Token{UserId: user.Id, UnlimitedQuota: true}, UserGroup: user.Group, Revision: cfg.Revision}
	return db, key, grant
}

func TestCodexHelperConcurrentDownloads(t *testing.T) {
	db, key, grant := setupHelperKeyTest(t)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, digest := range []string{"one", "two"} {
		go func() {
			g := grant
			g.Digest = digest
			<-start
			results <- key.Insert(t.Context(), g)
		}()
	}
	close(start)
	first, second := <-results, <-results
	require.NoError(t, first)
	require.NoError(t, second)
	var names []string
	require.NoError(t, db.Model(&Token{}).Order("id").Pluck("name", &names).Error)
	require.Equal(t, []string{"Codex Helper-1", "Codex Helper-2"}, names)
	var ids []int
	require.NoError(t, db.Model(&h.Grant{}).Pluck("token_id", &ids).Error)
	require.Len(t, ids, 2)
	require.NotEqual(t, ids[0], ids[1])
}

func TestCodexHelperKeyAndGrantCommitTogether(t *testing.T) {
	db, key, grant := setupHelperKeyTest(t)
	grant.Digest = "duplicate"
	require.NoError(t, db.Create(&grant).Error)
	ctx := context.Background()
	require.Error(t, key.Insert(ctx, grant), "duplicate grant must roll back the inserted key")
	grant.Digest = "new"
	key.Revision--
	require.ErrorIs(t, key.Insert(ctx, grant), h.ErrChanged)
	key.Revision++
	key.UserGroup = "changed"
	require.ErrorIs(t, key.Insert(ctx, grant), h.ErrChanged)
	count, err := CountUserTokens(grant.UserID)
	require.NoError(t, err)
	require.Zero(t, count)
	key.UserGroup = "default"
	require.NoError(t, key.Insert(ctx, grant))
	var token Token
	require.NoError(t, db.Take(&token).Error)
	require.Equal(t, "Codex Helper-1", token.Name)
	require.EqualValues(t, -1, token.ExpiredTime)
	require.True(t, token.UnlimitedQuota)
}
