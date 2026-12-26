package controller

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	h "github.com/QuantumNous/new-api/internal/codexhelper"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type captureGrant struct{ value string }

func (c *captureGrant) Publish(_ context.Context, _, grant string) ([]byte, error) {
	c.value = grant
	return []byte("fixture"), nil
}

func helperTestDB(t *testing.T) (*gorm.DB, h.Settings, model.User) {
	t.Helper()
	previous := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { model.DB = previous; _ = sqlDB.Close() })
	model.DB = db
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Ability{}, &model.Option{}, &h.Grant{}))
	const site = "https://api.example.org"
	for key, val := range map[string]string{
		"ORIGIN": site, "API_URLS": site + "/v1", "REPOSITORY": "example/test", "VERSION": "1.0.0",
		"SIGNER": "", "SIGNING_SEED": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", 32))),
		"KEYS": "k1:" + base64.StdEncoding.EncodeToString(make([]byte, 32)), "MANIFEST_SHA256": strings.Repeat("a", 64),
	} {
		t.Setenv("CODEX_HELPER_"+key, val)
	}
	cfg := h.Defaults(site)
	cfg.Enabled = true
	cfg.FullAccess = true
	raw, err := common.Marshal(cfg)
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.Option{Key: h.OptionKey, Value: string(raw)}).Error)
	user := model.User{Username: "helper", Status: common.UserStatusEnabled, Group: "helper-group"}
	require.NoError(t, db.Create(&user).Error)
	return db, cfg, user
}

func TestCodexHelperConfigProtocol(t *testing.T) {
	db, cfg, user := helperTestDB(t)
	token := model.Token{UserId: user.Id, Status: common.TokenStatusEnabled, Key: "private-test-key", UnlimitedQuota: true, ExpiredTime: -1, ModelLimitsEnabled: true, ModelLimits: cfg.Model}
	require.NoError(t, db.Create(&token).Error)
	require.NoError(t, db.Create(&model.Ability{Group: user.Group, Model: cfg.Model, ChannelId: 1, Enabled: true}).Error)
	s, err := service.CodexHelper("127.0.0.1")
	require.NoError(t, err)
	captured := new(captureGrant)
	s.Publisher = captured
	_, err = s.Issue(context.Background(), user.Id, h.Download{TokenID: token.Id, Arch: "x64", URL: cfg.URL, AllowFullAccess: true})
	require.NoError(t, err)
	router := gin.New()
	router.POST("/api/codex-helper/config", middleware.DisableCache(), CodexHelperConfig)
	call := func(phase string) *httptest.ResponseRecorder {
		body, err := common.Marshal(h.Request{Phase: phase, Version: s.Version, Arch: "x64"})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/codex-helper/config", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+captured.value)
		req.Header.Set("X-Helper-Instance", base64.RawURLEncoding.EncodeToString(make([]byte, 32)))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
		require.NotContains(t, w.Body.String(), captured.value)
		return w
	}
	require.Equal(t, 409, call("apply").Code)
	check := call("check")
	require.Equal(t, 200, check.Code)
	require.NotContains(t, check.Body.String(), "apikey")
	require.NotContains(t, check.Body.String(), token.Key)
	apply := call("apply")
	require.Equal(t, 200, apply.Code)
	require.Contains(t, apply.Body.String(), `"apikey":"sk-private-test-key"`)
	require.Contains(t, apply.Body.String(), `"full_access":true`)
	require.NoError(t, db.Model(&token).Update("model_limits", "denied").Error)
	denied := call("apply")
	require.Equal(t, 403, denied.Code)
	require.NotContains(t, denied.Body.String(), token.Key)
}

func TestCodexHelperQuickSetup(t *testing.T) {
	db, cfg, user := helperTestDB(t)
	groups, ratios := setting.UserUsableGroups2JSONString(), ratio_setting.GroupRatio2JSONString()
	limit := operation_setting.GetTokenSetting().MaxUserTokens
	t.Cleanup(func() {
		operation_setting.GetTokenSetting().MaxUserTokens = limit
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(groups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(ratios))
	})
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"codex-test":"test"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"codex-test":1,"other":1}`))
	operation_setting.GetTokenSetting().MaxUserTokens = 1
	quota := 125 * money.Dollar / 100
	cfg.QuickSetup = &h.QuickSetup{Enabled: true, Name: "Quick key", Group: "codex-test", LifetimeDays: 7, QuotaUSD: &quota}
	save := func() {
		cfg.Revision++
		raw, err := common.Marshal(cfg)
		require.NoError(t, err)
		require.NoError(t, db.Model(&model.Option{}).Where(&model.Option{Key: h.OptionKey}).Update("value", string(raw)).Error)
	}
	save()
	ctx := context.Background()
	s, err := service.CodexHelper("127.0.0.1")
	require.NoError(t, err)
	captured := new(captureGrant)
	s.Publisher = captured
	d := h.Download{QuickSetup: true, URL: cfg.URL, Arch: "arm64"}
	_, err = s.Issue(ctx, user.Id, d)
	require.ErrorIs(t, err, h.ErrDenied, "model not available in selected group")
	for i, group := range []string{"codex-test", "other"} {
		require.NoError(t, db.Create(&model.Ability{Group: group, Model: cfg.Model, ChannelId: i + 1, Enabled: true}).Error)
	}
	cfg.QuickSetup.Group = "other"
	save()
	_, err = s.Issue(ctx, user.Id, d)
	require.ErrorIs(t, err, h.ErrDenied, "user cannot access this group")
	require.Empty(t, captured.value)
	count, err := model.CountUserTokens(user.Id)
	require.NoError(t, err)
	require.Zero(t, count)

	cfg.QuickSetup.Group = "codex-test"
	save()
	data, err := s.Issue(ctx, user.Id, d)
	require.NoError(t, err)
	var token model.Token
	require.NoError(t, db.Where("user_id = ?", user.Id).Take(&token).Error)
	require.Len(t, token.Key, 48)
	require.NotContains(t, string(data), token.Key)
	require.Equal(t, cfg.QuickSetup.Group, token.Group)
	require.Equal(t, cfg.QuickSetup.Name, token.Name)
	require.False(t, token.UnlimitedQuota)
	require.Equal(t, quota, token.RemainQuota)
	require.Equal(t, token.CreatedTime+7*86400, token.ExpiredTime)
	var g h.Grant
	require.NoError(t, db.Take(&g).Error)
	require.Equal(t, token.Id, g.TokenID)
	require.False(t, g.AllowFullAccess)
	req := h.Request{Phase: "check", Version: s.Version, Arch: d.Arch}
	instance := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	_, err = s.Redeem(ctx, req, captured.value, instance)
	require.NoError(t, err)
	req.Phase = "apply"
	res, err := s.Redeem(ctx, req, captured.value, instance)
	require.NoError(t, err)
	result := res.(h.Config)
	require.Equal(t, "sk-"+token.Key, result.APIKey)
	require.Equal(t, cfg.Model, result.Model)
	require.False(t, result.FullAccess)
	require.Nil(t, result.QuickSetup)

	_, err = s.Issue(ctx, user.Id, d)
	require.ErrorIs(t, err, h.ErrKeyLimit)
	var grants int64
	require.NoError(t, db.Model(&h.Grant{}).Count(&grants).Error)
	require.EqualValues(t, 1, grants)
}
