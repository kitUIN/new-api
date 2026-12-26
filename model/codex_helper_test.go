package model

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	h "github.com/QuantumNous/new-api/internal/codexhelper"
	"github.com/stretchr/testify/require"
)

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
	old := common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() { common.OptionMap = old })
	cfg := h.Defaults("https://example.org")
	require.NoError(t, UpdateOption(h.OptionKey, helperJSON(cfg)))
	saved, err := s.Current(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Revision)
	require.Error(t, UpdateOption(h.OptionKey, helperJSON(cfg)))
	saved.ProviderID = "bad.id"
	require.Error(t, UpdateOption(h.OptionKey, helperJSON(saved)))
	cfg.Revision = 1
	require.Equal(t, helperJSON(cfg), common.OptionMap[h.OptionKey])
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

func TestCodexHelperKeyAndGrantCommitTogether(t *testing.T) {
	db := setupInvitationTestDB(t)
	require.NoError(t, db.AutoMigrate(&h.Grant{}, &Option{}, &Token{}))
	user := User{Username: "helper", Group: "default", Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&user).Error)
	cfg := h.Defaults("https://example.org")
	t.Setenv("CODEX_HELPER_API_URLS", cfg.URL)
	cfg.Enabled, cfg.Revision = true, 3
	require.NoError(t, db.Create(&Option{Key: h.OptionKey, Value: helperJSON(cfg)}).Error)
	now := time.Now().Unix()
	grant := h.Grant{Digest: "duplicate", IssuedAt: now, ExpiresAt: now + 60, UserID: user.Id, URL: cfg.URL}
	require.NoError(t, db.Create(&grant).Error)
	key := HelperKey{Token: Token{UserId: user.Id, Name: "helper", UnlimitedQuota: true}, UserGroup: user.Group, Revision: cfg.Revision}
	ctx := context.Background()
	require.Error(t, key.Insert(ctx, grant), "duplicate grant must roll back the inserted key")
	grant.Digest = "new"
	key.Revision--
	require.ErrorIs(t, key.Insert(ctx, grant), h.ErrChanged)
	key.Revision++
	key.UserGroup = "changed"
	require.ErrorIs(t, key.Insert(ctx, grant), h.ErrChanged)
	count, err := CountUserTokens(user.Id)
	require.NoError(t, err)
	require.Zero(t, count)
	key.UserGroup = user.Group
	require.NoError(t, key.Insert(ctx, grant))
	var token Token
	require.NoError(t, db.Take(&token).Error)
	require.EqualValues(t, -1, token.ExpiredTime)
	require.True(t, token.UnlimitedQuota)
}
