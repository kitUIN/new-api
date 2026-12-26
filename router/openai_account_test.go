package router

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/codex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type oauthTransport func(*http.Request) (*http.Response, error)

func (f oauthTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestOpenAIAccountOAuthToChannel(t *testing.T) {
	t.Setenv("CODEX_CLIENT_VERSION", "0.180.0")
	setupRelayRouterTestDB(t)
	db := model.DB
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.ChannelCheckRecord{}, &model.ChannelProvider{}, &model.OpenAIAccount{}, &model.UpstreamProxy{}, &model.UpstreamWindowSnapshot{}, &model.Log{}))
	oldSecret, oldCache := common.CryptoSecret, common.MemoryCacheEnabled
	common.CryptoSecret, common.MemoryCacheEnabled = "account-test", false
	t.Cleanup(func() { common.CryptoSecret, common.MemoryCacheEnabled = oldSecret, oldCache })
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	client := service.GetHttpClient()
	transport := client.Transport
	t.Cleanup(func() { client.Transport = transport })
	role := common.RoleCommonUser
	engine := gin.New()
	engine.Use(sessions.Sessions("test", cookie.NewStore([]byte("account-session"))))
	engine.Use(func(c *gin.Context) {
		s := sessions.Default(c)
		s.Set("id", 1)
		s.Set("username", "operator")
		s.Set("role", role)
		s.Set("status", common.UserStatusEnabled)
		c.Next()
	})
	SetApiRouter(engine)
	const path = "/api/upstream-accounts/openai"
	const proxies = "/api/upstream-accounts/proxies"
	var session *http.Cookie
	call := func(method, route, body string) gjson.Result {
		t.Helper()
		if _, mocked := client.Transport.(oauthTransport); mocked {
			clients, err := service.GetCodexAccountClients("")
			require.NoError(t, err)
			clients.OAuth.Transport, clients.Management.Transport = client.Transport, client.Transport
		}
		req := httptest.NewRequest(method, route, strings.NewReader(body))
		req.Header.Set("New-Api-User", "1")
		req.Header.Set("Content-Type", "application/json")
		if session != nil {
			req.AddCookie(session)
		}
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		for _, v := range rec.Result().Cookies() {
			if v.Name == "test" {
				session = v
			}
		}
		require.NotContains(t, rec.Body.String(), "private-refresh")
		require.NotContains(t, rec.Body.String(), "private-access")
		require.NotContains(t, rec.Body.String(), "private-card")
		require.NotContains(t, rec.Body.String(), "proxy-password")
		return gjson.Parse(rec.Body.String())
	}
	require.False(t, call("GET", path, "").Get("success").Bool())
	require.False(t, call("GET", proxies, "").Get("success").Bool())
	require.False(t, call("POST", proxies, `{"items":[{"url":"http://localhost:1080"}]}`).Get("success").Bool())
	require.False(t, call("PUT", proxies+"/1/enabled", `{"enabled":false}`).Get("success").Bool())
	require.False(t, call("POST", proxies+"/1/test/gpt", "").Get("success").Bool())
	require.False(t, call("PUT", path+"/1/proxy", `{"proxy_id":1}`).Get("success").Bool())
	require.False(t, call("POST", path+"/oauth/start", "").Get("success").Bool())
	require.False(t, call("POST", path+"/1/channels", "{}").Get("success").Bool())
	require.False(t, call("PUT", path+"/1/quota", `{"quota_percent":95,"new_session_percent":80}`).Get("success").Bool())
	require.False(t, call("PUT", path+"/1/concurrency", `{"concurrency_limit":2}`).Get("success").Bool())
	require.False(t, call("POST", path+"/1/reset", `{"version":0,"confirm":true}`).Get("success").Bool())
	require.False(t, call("PUT", path+"/1/reset", `{}`).Get("success").Bool())
	role = common.RoleAdminUser
	auth := func() url.Values {
		t.Helper()
		result := call("POST", path+"/oauth/start", "")
		require.True(t, result.Get("success").Bool(), result.Raw)
		u, err := url.Parse(result.Get("data.authorize_url").Str)
		require.NoError(t, err)
		require.Equal(t, "auth.openai.com", u.Host)
		require.Equal(t, "S256", u.Query().Get("code_challenge_method"))
		require.Equal(t, "openid profile email offline_access", u.Query().Get("scope"))
		require.False(t, u.Query().Has("originator"))
		require.Regexp(t, "^[a-f0-9]{64}$", u.Query().Get("state"))
		return u.Query()
	}
	flow := auth()
	exchange := func(state string, id int) gjson.Result {
		return call("POST", path+"/oauth/complete", fmt.Sprintf(`{"id":%d,"name":"Dev","input":"http://localhost:1455/auth/callback?code=valid&state=%s"}`, id, state))
	}
	token := func(prefix, payload string) string {
		return prefix + "." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".signature"
	}
	account := "workspace"
	version, usageCalls, relayCalls := 0, 0, 0
	consumed := 0
	var current string
	client.Transport = oauthTransport(func(r *http.Request) (*http.Response, error) {
		status := 200
		var body string
		switch r.URL.Host + r.URL.Path {
		case "api.github.com/repos/openai/codex/releases/latest":
			body = `{"name":"0.178.0"}`
		case "codex.example.org/backend-api/codex/models":
			require.NotEmpty(t, r.URL.Query().Get("client_version"))
			require.Equal(t, "Bearer test-access", r.Header.Get("Authorization"))
			require.Equal(t, "test-account", r.Header.Get("ChatGPT-Account-Id"))
			body = `{"models":[{"slug":"gpt-test"}]}`
		case "auth.openai.com/oauth/token":
			require.Equal(t, "codex_cli_rs", r.Header.Get("Originator"))
			require.Contains(t, r.UserAgent(), "codex_cli_rs/0.180.0 ")
			require.Empty(t, r.Header.Get("Version"))
			require.Equal(t, "application/x-www-form-urlencoded", r.Header.Get("Content-Type"))
			require.NoError(t, r.ParseForm())
			if r.Form.Get("grant_type") == "authorization_code" {
				require.False(t, r.Form.Has("scope"))
				require.Equal(t, "valid", r.Form.Get("code"))
				require.Regexp(t, "^[a-f0-9]{128}$", r.Form.Get("code_verifier"))
				digest := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				require.Equal(t, flow.Get("code_challenge"), base64.RawURLEncoding.EncodeToString(digest[:]))
			} else {
				require.Equal(t, "refresh_token", r.Form.Get("grant_type"))
				require.Equal(t, "openid profile email", r.Form.Get("scope"))
				require.Equal(t, "private-refresh", r.Form.Get("refresh_token"))
			}
			version++
			current = token(fmt.Sprintf("private-access-%d", version), fmt.Sprintf(`{"https://api.openai.com/auth":{"chatgpt_account_id":"%s","chatgpt_user_id":"member"}}`, account))
			idToken := token("id", `{"email":"admin@example.org","https://api.openai.com/auth":{"chatgpt_plan_type":"plus"}}`)
			body = fmt.Sprintf(`{"access_token":"%s","id_token":"%s","expires_in":3600`, current, idToken)
			if version == 1 || r.Form.Get("grant_type") == "authorization_code" {
				body += `,"refresh_token":"private-refresh"`
			}
			body += "}"
		case "chatgpt.com/backend-api/wham/usage":
			require.Equal(t, "Codex Desktop", r.Header.Get("Originator"))
			require.Equal(t, "codex-1", r.Header.Get("OpenAI-Beta"))
			require.Equal(t, "Bearer "+current, r.Header.Get("Authorization"))
			require.Equal(t, "workspace", r.Header.Get("chatgpt-account-id"))
			usageCalls++
			if usageCalls == 1 {
				status = 401
			}
			body = `{"plan_type":"plus","access_token":"private-access","rate_limit":{"allowed":true,"primary_window":{"limit_window_seconds":604800,"used_percent":78,"reset_after_seconds":30000},"secondary_window":{"limit_window_seconds":18000,"used_percent":0,"reset_after_seconds":3600}}}`
		case "chatgpt.com/backend-api/wham/rate-limit-reset-credits":
			require.Equal(t, "Codex Desktop", r.Header.Get("Originator"))
			body = `{"credits":[{"id":"private-card","expires_at":"2099-01-01T00:00:00Z"}]}`
			if consumed > 0 {
				body = "[]"
			}
		case "chatgpt.com/backend-api/wham/rate-limit-reset-credits/consume":
			require.Equal(t, "POST", r.Method)
			consumed++
			body = `{"code":"ok","credit":{"id":"private-card"},"windows_reset":2}`
		case "chatgpt.com/backend-api/settings/account_user_setting":
			require.Equal(t, http.MethodPatch, r.Method)
			require.Equal(t, "false", r.URL.Query().Get("value"))
			body = "{}"
		case "chatgpt.com/backend-api/accounts/check/v4-2023-04-27":
			require.Equal(t, "https://chatgpt.com", r.Header.Get("Origin"))
			require.Equal(t, "https://chatgpt.com/", r.Header.Get("Referer"))
			body = `{"accounts":{"default":{"account":{"account_id":"workspace","plan_type":"plus"},"entitlement":{"expires_at":"2099-01-01T00:00:00Z"}}}}`
		case "chatgpt.com/backend-api/subscriptions":
			require.Equal(t, "workspace", r.URL.Query().Get("account_id"))
			body = `{"plan_type":"plus","active_until":"2027-02-01T00:00:00Z"}`
		case "chatgpt.com/backend-api/codex/responses":
			require.Equal(t, "0.180.0", r.Header.Get("Version"))
			require.Equal(t, "model=gpt-5", r.Header.Get("X-Codex-Routing-Hint"))
			require.Equal(t, "Bearer "+current, r.Header.Get("Authorization"))
			require.Equal(t, "workspace", r.Header.Get("chatgpt-account-id"))
			relayCalls++
			body = `{"id":"response","status":"completed"}`
		default:
			t.Fatalf("unexpected URL %s", r.URL)
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	require.False(t, exchange("incorrect", 0).Get("success").Bool())
	require.Zero(t, version)
	result := exchange(flow.Get("state"), 0)
	require.True(t, result.Get("success").Bool(), result.Raw)
	require.Equal(t, int64(1), result.Get("data.id").Int())
	require.False(t, exchange(flow.Get("state"), 0).Get("success").Bool())
	stored, err := model.GetOpenAIAccount(1)
	require.NoError(t, err)
	require.NotContains(t, stored.Credential, "private-")
	require.Equal(t, "plus", stored.PlanType)
	require.Equal(t, "training_off", stored.PrivacyMode)
	require.Equal(t, "2099-01-01T00:00:00Z", stored.SubscriptionExpiresAt)
	require.False(t, call("PUT", path+"/1/quota", `{"quota_percent":90}`).Get("success").Bool())
	require.False(t, call("PUT", path+"/1/quota", `{"quota_percent":90,"new_session_percent":95}`).Get("success").Bool())
	require.True(t, call("PUT", path+"/1/quota", `{"quota_percent":95,"new_session_percent":80}`).Get("success").Bool())
	config := call("GET", path, "").Get("data.accounts.0")
	require.EqualValues(t, 95, config.Get("quota_percent").Int())
	require.EqualValues(t, 80, config.Get("new_session_percent").Int())
	require.True(t, call("PUT", path+"/1/quota", `{"quota_percent":100,"new_session_percent":0}`).Get("success").Bool())
	require.False(t, call("PUT", path+"/1/concurrency", `{"concurrency_limit":-2}`).Get("success").Bool())
	require.True(t, call("PUT", path+"/1/concurrency", `{"concurrency_limit":2}`).Get("success").Bool())
	require.EqualValues(t, 2, call("GET", path, "").Get("data.accounts.0.concurrency_limit").Int())
	require.Equal(t, "admin@example.org", stored.Email)
	require.Greater(t, stored.ExpiresAt, time.Now().Unix())
	result = call("POST", proxies, `{"items":[{"url":"https://localhost:7890"},{"url":"socks5://proxy-password@bad:0"}]}`)
	require.False(t, result.Get("success").Bool())
	require.Equal(t, "[]", call("GET", proxies, "").Get("data").Raw)
	result = call("POST", proxies, `{"items":[{"name":"office","url":"https://user:proxy-password@localhost:7890"},{"url":"socks5h://localhost:1080"}]}`)
	require.True(t, result.Get("success").Bool(), result.Raw)
	require.False(t, call("PUT", path+"/1/proxy", `{"proxy_id":99}`).Get("success").Bool())
	require.True(t, call("PUT", path+"/1/proxy", `{"proxy_id":1}`).Get("success").Bool())
	require.False(t, call("DELETE", proxies+"/1", "").Get("success").Bool())
	result = call("GET", proxies, "")
	require.Equal(t, "https://localhost:7890", result.Get("data.1.endpoint").Str)
	require.True(t, result.Get("data.1.authenticated").Bool())
	require.True(t, result.Get("data.1.enabled").Bool())
	require.Equal(t, int64(1), result.Get("data.1.accounts").Int())
	require.False(t, result.Get("data.1.secret").Exists())
	require.False(t, call("PUT", proxies+"/1/enabled", `{}`).Get("success").Bool())
	require.False(t, call("PUT", proxies+"/99/enabled", `{"enabled":true}`).Get("success").Bool())
	require.True(t, call("PUT", proxies+"/1/enabled", `{"enabled":false}`).Get("success").Bool())
	require.True(t, call("PUT", proxies+"/1", `{"name":"renamed","url":""}`).Get("success").Bool())
	result = call("GET", proxies, "")
	require.Equal(t, "false", result.Get("data.1.enabled").Raw)
	require.Equal(t, int64(1), result.Get("data.1.accounts").Int())
	require.True(t, model.OpenAIAccountBlocked(1))
	require.False(t, call("PUT", path+"/1/proxy", `{"proxy_id":1}`).Get("success").Bool())
	require.False(t, call("GET", path+"/1/usage", "").Get("success").Bool())
	require.Zero(t, usageCalls)
	require.True(t, call("PUT", proxies+"/1/enabled", `{"enabled":true}`).Get("success").Bool())
	require.False(t, model.OpenAIAccountBlocked(1))
	for i := 1; i <= 2; i++ {
		body := `{"name":"local","models":["gpt-5","gpt-5"],"group":"default","concurrency_limit":0,"base_url":"https://example.org","key":"ignored","supports_responses_websocket":true,"use_responses_websocket":false,"reuse_responses_websocket":false}`
		if i == 2 {
			body = `{"name":"defaults","models":["gpt-5"],"concurrency_limit":0}`
		}
		result = call("POST", path+"/1/channels", body)
		require.True(t, result.Get("success").Bool(), result.Raw)
		ch, err := model.GetChannelById(i, true)
		require.NoError(t, err)
		require.Equal(t, constant.ChannelTypeCodex, ch.Type)
		require.Equal(t, "https://chatgpt.com", ch.GetBaseURL())
		require.Equal(t, 1, ch.OpenAIAccountID)
		require.Equal(t, "zstd", ch.GetSetting().GetRequestBodyCompression())
		require.False(t, ch.IsAutoTestEnabled())
		require.Empty(t, ch.Key)
		require.Empty(t, ch.Group)
		require.Equal(t, "gpt-5", ch.Models)
		require.Equal(t, 0, *ch.ConcurrencyLimit)
		settings := ch.GetOtherSettings()
		require.True(t, settings.AllowServiceTier)
		require.True(t, settings.IsResponsesWebSocketEnabled())
		require.False(t, settings.UseResponsesWebSocket)
		require.Equal(t, i == 2, settings.IsResponsesWebSocketReuseEnabled())
		_, proxy, err := service.OpenAIChannelKey(t.Context(), ch)
		require.NoError(t, err)
		require.Equal(t, "https://user:proxy-password@localhost:7890", proxy)
	}
	require.True(t, call("PUT", proxies+"/1", `{"name":"updated","url":"socks5://localhost:1081"}`).Get("success").Bool())
	ch, err := model.GetChannelById(1, true)
	require.NoError(t, err)
	_, proxy, err := service.OpenAIChannelKey(t.Context(), ch)
	require.NoError(t, err)
	require.Equal(t, "socks5://localhost:1081", proxy)
	require.True(t, call("PUT", path+"/1/proxy", `{"proxy_id":2}`).Get("success").Bool())
	require.True(t, call("DELETE", proxies+"/1", "").Get("success").Bool())
	require.True(t, call("PUT", path+"/1/proxy", `{"proxy_id":0}`).Get("success").Bool())
	require.True(t, call("DELETE", proxies+"/2", "").Get("success").Bool())
	probeHosts := make(chan string, 2)
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect && r.Header.Get("Proxy-Authorization") != "" {
			probeHosts <- r.Host
		}
		status := http.StatusProxyAuthRequired
		if r.Host == "chatgpt.com:443" {
			status = http.StatusUnauthorized
		}
		http.Error(w, "proxy-password", status)
	}))
	defer proxyServer.Close()
	proxyURL := strings.Replace(proxyServer.URL, "http://", "http://user:proxy-password@", 1)
	require.True(t, call("POST", proxies, fmt.Sprintf(`{"items":[{"url":%q}]}`, proxyURL)).Get("success").Bool())
	probePath := proxies + "/" + call("GET", proxies, "").Get("data.0.id").String()
	require.True(t, call("PUT", probePath+"/enabled", `{"enabled":false}`).Get("success").Bool())
	require.False(t, call("POST", probePath+"/test/custom", "").Get("success").Bool())
	for _, probe := range []struct {
		kind string
		code int
	}{
		{"latency", http.StatusProxyAuthRequired},
		{"gpt", http.StatusUnauthorized},
	} {
		result = call("POST", probePath+"/test/"+probe.kind, "")
		require.True(t, result.Get("success").Bool(), result.Raw)
		require.Equal(t, "false", result.Get("data.ok").Raw)
		require.Equal(t, int64(probe.code), result.Get("data.status_code").Int())
		require.True(t, result.Get("data.latency_ms").Exists())
	}
	require.Len(t, probeHosts, 2)
	require.Equal(t, "www.gstatic.com:443", <-probeHosts)
	require.Equal(t, "chatgpt.com:443", <-probeHosts)
	require.True(t, call("DELETE", probePath, "").Get("success").Bool())
	result = call("GET", path, "")
	require.Equal(t, int64(2), result.Get("data.accounts.0.channels.#").Int(), result.Raw)
	require.False(t, result.Get("data.accounts.0.credential").Exists())
	require.False(t, result.Get("data.accounts.0.usage").Exists())
	require.False(t, call("DELETE", path+"/1", "").Get("success").Bool())
	require.False(t, call("PUT", "/api/channel/", `{"id":1,"base_url":"https://example.org"}`).Get("success").Bool())
	require.False(t, call("POST", "/api/channel/1/codex/oauth/start", "").Get("success").Bool())
	result = call("PUT", "/api/channel/", `{"id":1,"name":"edited","type":57}`)
	require.True(t, result.Get("success").Bool(), result.Raw)
	require.NoError(t, model.SetGroupChannelBindings("default", []int{1, 2}, nil))
	var abilities []model.Ability
	require.NoError(t, db.Find(&abilities).Error)
	require.Len(t, abilities, 2)
	result = call("GET", path+"/1/usage", "")
	require.True(t, result.Get("data.rate_limit.allowed").Bool(), result.Raw)
	require.EqualValues(t, 1, result.Get("data.rate_limit_reset_credits.available_count").Int())
	require.NotContains(t, result.Raw, "private-card")
	require.False(t, call("POST", path+"/1/reset", `{"version":0}`).Get("success").Bool())
	require.False(t, call("PUT", path+"/1/reset", `{"version":0,"five_hour":101,"seven_day":0,"scheduled_at":0}`).Get("success").Bool())
	require.True(t, call("PUT", path+"/1/reset", `{"version":0,"five_hour":0,"seven_day":99.5,"scheduled_at":0}`).Get("success").Bool())
	require.True(t, call("PUT", path+"/1/groups", `{"groups":["default","default"]}`).Get("success").Bool())
	require.Equal(t, 2, usageCalls)
	require.True(t, call("POST", path+"/1/refresh", "").Get("success").Bool())
	require.Equal(t, 3, version)
	flow = auth()
	require.True(t, exchange(flow.Get("state"), 1).Get("success").Bool())
	inventory := call("GET", path, "").Get("data.accounts.0")
	require.Equal(t, "workspace", inventory.Get("account_id").Str)
	require.False(t, inventory.Get("usage_json").Exists())
	require.False(t, inventory.Get("window_id").Exists())
	require.False(t, inventory.Get("window_end").Exists())
	usage := inventory.Get("usage")
	require.True(t, usage.IsObject(), inventory.Raw)
	require.Equal(t, "0", usage.Get("five_hour.utilization").Raw)
	require.Equal(t, "null", usage.Get("five_hour.window_stats").Raw)
	require.Equal(t, 78.0, usage.Get("seven_day.utilization").Float())
	require.Equal(t, model.LocalOpenAIWindowID(1), usage.Get("seven_day.window_id").Str)
	require.NotEmpty(t, usage.Get("seven_day.window_id").Str)
	for _, field := range []string{"updated_at", "five_hour.resets_at", "seven_day.resets_at"} {
		_, err := time.Parse(time.RFC3339, usage.Get(field).Str)
		require.NoError(t, err, field)
	}
	require.Equal(t, 99.5, inventory.Get("reset.seven_day").Float())
	require.Equal(t, `["default"]`, inventory.Get("groups").Raw)
	require.EqualValues(t, 1, inventory.Get("reset.snapshot.expires_at.#").Int())
	versionBody := fmt.Sprintf(`{"version":%d,"confirm":true}`, inventory.Get("reset.version").Int())
	require.Equal(t, "success", call("POST", path+"/1/reset", versionBody).Get("data.result").Str)
	require.False(t, call("POST", path+"/1/reset", versionBody).Get("success").Bool())
	require.Equal(t, 1, consumed)
	require.Equal(t, "[]", call("GET", path, "").Get("data.accounts.0.reset.snapshot.expires_at").Raw)
	relayClient, err := service.GetCodexHTTPClient(1, "")
	require.NoError(t, err)
	require.NotSame(t, client, relayClient)
	relayClient.Transport = client.Transport
	t.Cleanup(service.ResetProxyClientCache)
	for i := 1; i <= 2; i++ {
		ch, err := model.GetChannelById(i, true)
		require.NoError(t, err)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
		require.Nil(t, middleware.SetupContextForSelectedChannel(c, ch, "gpt-5"))
		info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeResponses}
		info.InitChannelMeta(c)
		require.NotContains(t, info.ApiKey, "private-refresh")
		reply, err := (&codex.Adaptor{}).DoRequest(c, info, strings.NewReader(`{"model":"gpt-5","input":[]}`))
		require.NoError(t, err)
		require.NoError(t, reply.(*http.Response).Body.Close())
	}
	require.Equal(t, 2, relayCalls)
	flow = auth()
	account = "wrong-workspace"
	require.False(t, exchange(flow.Get("state"), 1).Get("success").Bool())
	require.NoError(t, model.BatchDeleteChannels([]int{1, 2}))
	require.True(t, call("DELETE", path+"/1", "").Get("success").Bool())

	// Standalone channel creation accepts a multi-line OAuth JSON key.
	role = common.RoleRootUser
	reqBody, err := common.Marshal(map[string]any{
		"type": constant.ChannelTypeCodex, "base_url": "https://codex.example.org",
		"key": `{
			"access_token":"test-access",
			"account_id":"test-account"
		}`,
	})
	require.NoError(t, err)
	result = call("POST", "/api/channel/fetch_models", string(reqBody))
	require.Equal(t, "gpt-test", result.Get("data.0").Str, result.Raw)
}
