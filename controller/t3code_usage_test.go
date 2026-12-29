package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupT3CodeUser(t *testing.T) (*gorm.DB, *model.User, string) {
	t.Helper()
	db := setupUserAccessTokenControllerTestDB(t)
	require.NoError(t, i18n.Init())
	secret := common.CryptoSecret
	common.CryptoSecret = "test-server-secret"
	t.Cleanup(func() { common.CryptoSecret = secret })
	access := "private-system-token"
	user := seedUserAccessTokenUser(t, db, 42, &access)
	require.NoError(t, db.Model(user).Updates(map[string]any{
		"group": "team", "quota": 5 * money.Dollar, "dividend_quota": money.Dollar / 4,
	}).Error)
	ctx, rec := newAuthenticatedContext(t, http.MethodGet, "/api/user/token/self", nil, user.Id)
	GetAccessToken(ctx)
	var response struct {
		Data  string `json:"data"`
		Token string `json:"t3code_token"`
	}
	require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &response))
	require.Equal(t, access, response.Data)
	require.NotEmpty(t, response.Token)
	require.NotContains(t, response.Token, access)
	return db, user, response.Token
}

func readT3CodeUsage(auth, query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/usage/t3code"+query, nil)
	ctx.Request.Header.Set("Authorization", auth)
	ctx.Request.Header.Set("Accept-Language", "zh-CN")
	GetT3CodeUsage(ctx)
	return rec
}

func TestT3CodeUsage(t *testing.T) {
	db, _, token := setupT3CodeUser(t)
	require.NoError(t, db.AutoMigrate(&model.UpstreamUsageProvider{}, &model.UpstreamUsageAccount{}, &model.OpenAIAccount{}))
	now := time.Now().UTC().Truncate(time.Second)
	reset := now.Add(time.Hour).Format(time.RFC3339)
	provider := model.UpstreamUsageProvider{IntervalMinutes: 5, AccessToken: "secret-provider", Name: "private-provider"}
	require.NoError(t, db.Create(&provider).Error)
	remote := model.UpstreamUsageAccount{
		ID: 7, ProviderID: provider.ID, AccountID: 109, Name: "work", Email: "private@example.com",
		GroupsJSON: `["team","private-group","default"]`, FetchedAt: now.Unix(),
		UsageJSON: fmt.Sprintf(`{"five_hour":{"utilization":0,"resets_at":%q},"seven_day":{"utilization":71.25,"remaining_seconds":7200}}`, reset),
	}
	require.NoError(t, db.Create(&remote).Error)
	local := model.OpenAIAccount{
		ID: 7, Identity: "local", Name: "personal@example.com", Credential: "secret-credential",
		GroupsJSON: `["team"]`, FetchedAt: now.Unix(),
		UsageJSON: fmt.Sprintf(`{"five_hour":{"utilization":100,"resets_at":%q},"seven_day":{"utilization":3,"resets_at":"2020-01-01T00:00:00Z"}}`, reset),
	}
	require.NoError(t, db.Create(&local).Error)
	for i, bad := range []model.UpstreamUsageAccount{
		{GroupsJSON: `["private-group"]`, FetchedAt: now.Unix()},
		{GroupsJSON: `["team"]`, FetchedAt: now.Add(-time.Hour).Unix()},
		{GroupsJSON: `["team"]`, FetchedAt: now.Unix(), LastError: "private error"},
	} {
		bad.ProviderID, bad.AccountID, bad.UsageJSON = provider.ID, int64(i+1), remote.UsageJSON
		require.NoError(t, db.Create(&bad).Error)
	}

	rec := readT3CodeUsage("Bearer "+token, "?providerInstanceId=work-codex")
	require.Equal(t, 200, rec.Code)
	var response struct {
		Version  int                     `json:"version"`
		Accounts []service.T3CodeAccount `json:"accounts"`
	}
	body := rec.Body.String()
	require.NoError(t, common.UnmarshalJsonStr(body, &response))
	require.Equal(t, 1, response.Version)
	require.Len(t, response.Accounts, 3)
	wallet, first, second := response.Accounts[0], response.Accounts[1], response.Accounts[2]
	require.Equal(t, "wallet", wallet.ID)
	require.Contains(t, wallet.Label, "$5.25")
	require.Equal(t, []service.T3CodeWindow{}, wallet.Windows)
	require.Equal(t, "upstream-7", first.ID)
	require.Equal(t, "work-codex", first.ProviderInstanceID)
	require.Equal(t, []service.T3CodeWindow{
		{ID: "5h", Kind: "session", Label: "5h", UsedPercent: 0, ResetsAt: reset},
		{ID: "7d", Kind: "weekly", Label: "7d", UsedPercent: 71.25, ResetsAt: now.Add(2 * time.Hour).Format(time.RFC3339)},
	}, first.Windows)
	require.Equal(t, "openai-7", second.ID)
	require.Len(t, second.Windows, 1)
	require.Equal(t, 100.0, second.Windows[0].UsedPercent)
	for _, sensitive := range []string{token, "private", "secret", "personal@example.com", `"data":`, `"success":`} {
		require.NotContains(t, body, sensitive)
	}

	rec = readT3CodeUsage("Bearer "+token, "?group=default")
	require.NotContains(t, rec.Body.String(), "openai-7")
	require.Contains(t, rec.Body.String(), "upstream-7")
	require.NotContains(t, rec.Body.String(), "providerInstanceId")
	rec = readT3CodeUsage("Bearer "+token, "?group=private-group&user_id=1")
	require.NotContains(t, rec.Body.String(), "upstream-")
	require.Contains(t, rec.Body.String(), "$5.25")
	require.Equal(t, 400, readT3CodeUsage("Bearer "+token, "?providerInstanceId=bad.id").Code)
}

func TestT3CodeUsageAuthentication(t *testing.T) {
	db, user, token := setupT3CodeUser(t)
	for _, auth := range []string{"", token, "Bearer sk-example", "Bearer " + user.GetAccessToken(),
		"Bearer " + strings.Replace(token, ".42.", ".43.", 1), "Bearer " + token + "a", "Bearer " + model.T3CodeUsageToken(42, "different")} {
		require.Equal(t, 401, readT3CodeUsage(auth, "").Code)
	}
	require.NoError(t, db.Model(user).Update("status", common.UserStatusDisabled).Error)
	require.Equal(t, 401, readT3CodeUsage("Bearer "+token, "").Code)
	require.NoError(t, db.Model(user).Update("status", common.UserStatusEnabled).Error)

	ctx, rec := newAuthenticatedContext(t, http.MethodGet, "/api/user/token", nil, user.Id)
	GenerateAccessToken(ctx)
	var issued struct {
		Token string `json:"t3code_token"`
	}
	require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &issued))
	require.NotEmpty(t, issued.Token)
	require.NotEqual(t, token, issued.Token)
	require.Equal(t, 401, readT3CodeUsage("Bearer "+token, "").Code)
	id, _, err := model.ValidateT3CodeUsageToken(t.Context(), issued.Token)
	require.NoError(t, err)
	require.Equal(t, user.Id, id)
	require.NoError(t, db.Delete(user).Error)
	require.Equal(t, 401, readT3CodeUsage("Bearer "+issued.Token, "").Code)
}
