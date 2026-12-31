package router

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestUpstreamUsageAdminRoutesAndPublicProjection(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.UpstreamUsageProvider{}, &model.UpstreamUsageAccount{}, &model.UpstreamWindowSnapshot{}, &model.Log{}, &model.OpenAIAccount{}, &model.Channel{}))
	oldRateLimit := common.GlobalApiRateLimitEnable
	common.GlobalApiRateLimitEnable = false
	t.Cleanup(func() { common.GlobalApiRateLimitEnable = oldRateLimit })
	engine := gin.New()
	engine.Use(sessions.Sessions("upstream-usage-test", cookie.NewStore([]byte("usage-test-only"))))
	engine.Use(func(c *gin.Context) {
		role, _ := strconv.Atoi(c.GetHeader("Test-Role"))
		if role > 0 {
			session := sessions.Default(c)
			session.Set("id", 1)
			session.Set("username", "tester")
			session.Set("role", role)
			session.Set("status", common.UserStatusEnabled)
		}
		c.Next()
	})
	SetApiRouter(engine)
	request := func(method, path, body string, role int) string {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Test-Role", strconv.Itoa(role))
		req.Header.Set("New-Api-User", "1")
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, req)
		return response.Body.String()
	}
	for _, route := range []struct{ method, path string }{
		{"GET", "/api/upstream-usage"},
		{"GET", "/api/upstream-accounts/openai?include_stats=false"},
		{"GET", "/api/upstream-accounts/openai/window-stats"},
		{"GET", "/api/data/seven_day_windows?start_timestamp=0&end_timestamp=100"},
		{"GET", "/api/upstream-usage/groups"},
		{"POST", "/api/upstream-usage"},
		{"PUT", "/api/upstream-usage/1"},
		{"DELETE", "/api/upstream-usage/1"},
		{"POST", "/api/upstream-usage/1/refresh"},
		{"PUT", "/api/upstream-usage/1/accounts/1/groups"},
	} {
		for _, role := range []int{0, common.RoleCommonUser} {
			require.Contains(t, request(route.method, route.path, `{}`, role), `"success":false`)
		}
	}
	body := `{"base_url":"https://private-upstream.example","access_token":"access-secret","refresh_token":"refresh-secret","interval_minutes":5}`
	require.Contains(t, request("POST", "/api/upstream-usage", body, common.RoleAdminUser), `"success":true`)
	providers, err := model.ListUpstreamUsageProviders()
	require.NoError(t, err)
	require.Len(t, providers, 1)
	accounts := []model.UpstreamUsageAccount{
		{AccountID: 11, Name: "Aurora", Email: "private@example.com", SubscriptionTier: "prolite", SubscriptionExpiresAt: "2027-01-01T00:00:00Z", Status: "active"},
		{AccountID: 22},
	}
	require.NoError(t, model.SyncUpstreamUsageAccounts(providers[0].ID, accounts))
	usage := `{"five_hour":{"utilization":0,"window_stats":{"requests":0}},"seven_day":{"window_id":"private-window","started_at":"2026-12-01T02:00:00Z","resets_at":"2026-12-08T02:00:00Z","utilization":25,"window_stats":{"requests":3998,"user_cost":100}}}`
	require.NoError(t, model.SaveUpstreamUsageResult(accounts[0].ID, usage, time.Now().Unix(), "", nil))
	path := "/api/upstream-usage/" + strconv.Itoa(providers[0].ID) + "/accounts/" + strconv.Itoa(accounts[0].ID) + "/groups"
	require.Contains(t, request("PUT", path, `{}`, common.RoleAdminUser), `"success":false`)
	require.Contains(t, request("PUT", path, `{"groups":["shared"," shared "]}`, common.RoleAdminUser), `"success":true`)
	adminView := request("GET", "/api/upstream-usage", "", common.RoleAdminUser)
	require.Contains(t, adminView, "private-upstream.example")
	require.NotContains(t, adminView, "secret")
	require.Contains(t, adminView, `"name":"Aurora"`)
	require.Contains(t, adminView, "private@example.com")
	require.Contains(t, adminView, "private-window")
	window := model.NewUpstreamWindow(providers[0].BaseURL, 11, "private-window")
	require.NoError(t, model.LOG_DB.Create(&model.Log{Type: model.LogTypeConsume, UpstreamWindow: window, CreatedAt: 30, Quota: 123 * money.Dollar}).Error)
	stats := request("GET", "/api/data/seven_day_windows?start_timestamp=0&end_timestamp=100", "", common.RoleAdminUser)
	for _, value := range []string{"private-window", `"account_name":"Aurora"`, `"status":"current"`, `"quota":123`, "pr***@example.com", `"requests":3998`} {
		require.Contains(t, stats, value)
	}
	for _, value := range []string{"private@example.com", "secret", "user_cost"} {
		require.NotContains(t, stats, value)
	}
	// Search runs before paging, and cannot be used to probe hidden email text.
	secondWindow := model.NewUpstreamWindow(providers[0].BaseURL, 13, "second")
	require.NoError(t, model.LOG_DB.Create(&model.Log{Type: model.LogTypeConsume, UpstreamWindow: secondWindow, CreatedAt: 31}).Error)
	pageURL := "/api/data/seven_day_windows?start_timestamp=0&end_timestamp=100&p=1&page_size=1"
	first := request("GET", pageURL, "", common.RoleAdminUser)
	require.Contains(t, first, `"total":2`)
	require.Contains(t, first, `"window_id":"second"`)
	require.NotContains(t, first, "private-window")
	filtered := request("GET", pageURL+"&keyword=AuRoRa", "", common.RoleAdminUser)
	for _, value := range []string{`"page":1`, `"page_size":1`, `"total":1`, `"items":[{`, `"first_call":30`, `"last_call":30`, "private-window", "pr***@example.com"} {
		require.Contains(t, filtered, value)
	}
	require.NotContains(t, filtered, "private@example.com")
	require.Contains(t, filtered, `"resets_at":`+strconv.FormatInt(time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC).Unix(), 10))
	noResults := request("GET", pageURL+"&keyword=private%40example.com", "", common.RoleAdminUser)
	require.Contains(t, noResults, `"total":0`)
	require.Contains(t, noResults, `"items":[]`)
	require.Contains(t, adminView, `"groups":["shared"]`)
	details := request("GET", "/api/upstream-usage/groups", "", common.RoleAdminUser)
	require.Contains(t, details, `"email":"pr***@example.com"`)
	require.Contains(t, details, `"subscription_expires_at":"2027-01-01T00:00:00Z"`)
	require.Contains(t, details, `"status":"active"`)
	const userPath = "/api/user/group-upstream-usage"
	require.Contains(t, request("GET", userPath, "", common.RoleGuestUser), `"success":false`)
	userView := request("GET", userPath, "", common.RoleCommonUser)
	for _, view := range []string{details, userView} {
		require.Contains(t, view, `"name":"Aurora"`)
		require.Contains(t, view, `"subscription_tier":"prolite"`)
	}
	publicView := request("GET", "/api/perf-metrics/upstream-usage", "", 0)
	for _, view := range []string{details, userView, publicView} {
		require.Contains(t, view, `"shared":[{`)
		require.Contains(t, view, `"account_id":11`)
		require.NotContains(t, view, `"quota_percent"`)
		require.Contains(t, view, `"groups":[]`)
		require.Contains(t, view, `"requests":0`)
		require.Contains(t, view, `"requests":3998`)
		for _, value := range []string{`"account_id":22`, "private-window", "started_at", "private-upstream", "access_token", "refresh_token", "secret", "user_cost", "private@example.com"} {
			require.NotContains(t, view, value)
		}
	}
	for _, view := range []string{userView, publicView} {
		for _, value := range []string{`"email"`, "example.com", "subscription_expires_at", `"status"`} {
			require.NotContains(t, view, value)
		}
	}
	for _, value := range []string{`"name"`, "Aurora", "subscription_tier", "prolite"} {
		require.NotContains(t, publicView, value)
	}

	require.NoError(t, model.DB.Model(&accounts[0]).Update("name", "private@example.com").Error)
	masked := request("GET", userPath, "", common.RoleCommonUser)
	require.Contains(t, masked, `"name":"pr***@example.com"`)
	require.NotContains(t, masked, "private@example.com")

	direct := model.OpenAIAccount{Identity: "local", Name: "Local", Email: "local@example.org", PlanType: "pro", Credential: "hidden",
		UsageJSON: `{"five_hour":{"utilization":10,"window_id":"local-short","resets_at":"2098-01-01T00:00:00Z"},"seven_day":{"utilization":67,"window_id":"local-week","resets_at":"2098-01-01T00:00:00Z"}}`,
		FetchedAt: time.Now().Unix()}
	require.NoError(t, model.SaveOpenAIAccount(&direct))
	current := model.LocalOpenAIWindow(direct.ID, "local-week")
	current.FiveHourKey = model.LocalOpenAIFiveHourKey(direct.ID, "local-short")
	require.NoError(t, model.LOG_DB.Create(&[]model.Log{
		{Type: model.LogTypeConsume, UpstreamWindow: current, PromptTokens: 120, CompletionTokens: 5,
			Quota: money.Dollar / 4, Other: `{"model_price":1,"group_ratio":0.25}`},
		{Type: model.LogTypeConsume, UpstreamWindow: model.LocalOpenAIWindow(direct.ID, "local-week"), PromptTokens: 800,
			Quota: 0, Other: `{"model_price":2,"group_ratio":0}`},
		{Type: model.LogTypeError, UpstreamWindow: current, PromptTokens: 999},
	}).Error)
	const oauthPath = "/api/upstream-accounts/openai"
	inventory := request("GET", oauthPath, "", common.RoleAdminUser)
	require.Contains(t, inventory, "local-week")
	quick := request("GET", oauthPath+"?include_stats=false", "", common.RoleAdminUser)
	require.Contains(t, quick, "local-short")
	require.Contains(t, quick, "local-week")
	require.Contains(t, quick, `"utilization":67`)
	require.NotContains(t, quick, `"requests"`)
	totals := request("GET", oauthPath+"/window-stats", "", common.RoleAdminUser)
	require.JSONEq(t, gjson.Get(inventory, "data.accounts.0.usage").Raw, gjson.Get(totals, "data."+strconv.Itoa(direct.ID)).Raw)
	for _, private := range []string{"local@example.org", "hidden", "codex_models", "channels", "reset_snapshot_json"} {
		require.NotContains(t, totals, private)
	}
	require.NotContains(t, request("GET", userPath, "", common.RoleCommonUser), "Local")
	require.NoError(t, model.SetOpenAIUsageGroups(direct.ID, []string{"shared"}))
	require.NoError(t, model.ConfigureOpenAIQuota(direct.ID, 90, 80))
	localView := request("GET", userPath, "", common.RoleCommonUser)
	require.Contains(t, localView, `"name":"Local"`)
	require.Contains(t, localView, `"subscription_tier":"pro"`)
	publicView = request("GET", "/api/perf-metrics/upstream-usage", "", 0)
	require.Contains(t, publicView, `"utilization":67`)
	require.NotContains(t, publicView, "Local")
	adminGroups := request("GET", "/api/upstream-usage/groups", "", common.RoleAdminUser)
	for _, view := range []string{inventory, publicView, localView, adminGroups} {
		require.Contains(t, view, `"requests":1,"tokens":125,"cost":1,"standard_cost":1`)
		require.Contains(t, view, `"requests":2,"tokens":925,"cost":3,"standard_cost":3`)
		require.NotContains(t, view, current.FiveHourKey)
	}
	for _, view := range []string{publicView, localView, adminGroups} {
		require.Equal(t, int64(90), gjson.Get(view, "data.shared.#(id<0).quota_percent").Int())
		require.False(t, gjson.Get(view, "data.shared.#(id>0).quota_percent").Exists())
		require.NotContains(t, view, "new_session_percent")
		for _, v := range []string{"local-week", "local-short", "hidden", "local@example.org", "reset_snapshot_json"} {
			require.NotContains(t, view, v)
		}
	}
	require.NoError(t, model.ConfigureOpenAIQuota(direct.ID, 100, 80))
	require.NotContains(t, request("GET", userPath, "", common.RoleCommonUser), `"quota_percent"`)
}
