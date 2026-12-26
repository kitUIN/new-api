package router

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func configureRoutingPool(t *testing.T) {
	old := ratio_setting.GroupCombinations2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(old)) })
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"A":1,"B":2,"pool":3,"C":4}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"A":"A","B":"B","C":"C","pool":"pool"}`))
	require.NoError(t, ratio_setting.UpdateGroupCombinationsByJSONString(`{"pool":[{"group":"A","models":["gpt-test"]},{"group":"B","models":["gpt-test"]}]}`))
}

func closeRoutingGroupA(t *testing.T) {
	config := ratio_setting.GetGroupRatioSetting().GroupOpeningHours
	original, err := common.Marshal(config)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, common.Unmarshal(original, config)) })
	now := time.Now().In(time.FixedZone("UTC+8", 8*3600))
	data, err := common.Marshal(map[string][]ratio_setting.GroupOpeningInterval{"A": {{Start: now.Add(time.Hour).Format("15:04"), End: now.Add(2 * time.Hour).Format("15:04")}}})
	require.NoError(t, err)
	require.NoError(t, common.Unmarshal(data, config))
}

func TestRelayRoutingPolicies(t *testing.T) {
	require.NoError(t, i18n.Init())
	service.InitHttpClient()
	server := miniredis.RunT(t)
	oldRedis, oldEnabled := common.RDB, common.RedisEnabled
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	common.RDB = client
	t.Cleanup(func() { common.RDB, common.RedisEnabled = oldRedis, oldEnabled; _ = client.Close() })
	// The application caches keep their Redis client. Reuse the same isolated
	// in-process server, removing only its test fixtures between cases.
	reset := func() { server.FlushAll(); common.RedisEnabled = true }
	t.Run("Hours", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			token model.Token
		}{
			{"failover", model.Token{Group: "A", SessionGroupFailoverEnabled: true, SessionFailoverGroups: `["A","B"]`}},
			{"modelOnlyB", model.Token{Group: "A", ModelGroupCombinationEnabled: true, ModelGroupCombinationGroups: `[{"group":"A","models":["other"]},{"group":"B","models":["gpt-test"]}]`}},
			{"pool", model.Token{Group: "pool"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				request := setupSessionPolicyTest(t, tc.token)
				reset()
				configureRoutingPool(t)
				if tc.name == "modelOnlyB" {
					request("control", 200, "B/2")
				}
				closeRoutingGroupA(t)
				request("fresh", 200, "B/2")
			})
		}
	})
	t.Run("FailoverRate", func(t *testing.T) {
		req := setupSessionPolicyTest(t, model.Token{Group: "A", SessionGroupFailoverEnabled: true, SessionFailoverGroups: `["A","B"]`})
		reset()
		useSessionGroupRateLimits(t, `{"A":[0,1],"B":[0,3]}`)
		require.NoError(t, model.DB.Where("channel_id = ?", 1).Delete(&model.Ability{}).Error)
		req("existing", 200, "B/2")
		req("existing", 200, "B/2")
		req("existing", 200, "B/2")
		req("existing", 429, "")
	})
	t.Run("UnavailablePool", func(t *testing.T) {
		req := setupSessionPolicyTest(t, model.Token{Group: "pool", SessionGroupFailoverEnabled: true, SessionFailoverGroups: `["pool","C"]`})
		reset()
		configureRoutingPool(t)

		require.NoError(t, model.DB.Model(&model.Channel{}).Where("id IN ?", []int{1, 2}).Update("settings", `{"disabled_user_ids":[1]}`).Error)
		require.NoError(t, model.DB.Create(&model.Channel{Id: 3, Name: "C", Group: "C", Models: "gpt-test", Type: 1, Status: common.ChannelStatusEnabled, Key: "test-C"}).Error)
		require.NoError(t, model.DB.Create(&model.Ability{ChannelId: 3, Group: "C", Model: "gpt-test", Enabled: true}).Error)
		req("fresh", 200, "C/3")
	})
	t.Run("Priorities", func(t *testing.T) {
		setupRelaySessionRoutes(t)
		for i, p := range []int64{30, 20, 10} {
			ch := model.Channel{Id: 10 + i, Group: "A", Models: "m", Key: "fake", Priority: &p, Status: common.ChannelStatusEnabled}
			require.NoError(t, model.DB.Create(&ch).Error)
			require.NoError(t, ch.AddAbilities(nil))
		}
		ch := model.Channel{Id: 20, Group: "A", Models: "gpt-4o-gizmo-*", Key: "fake", Status: common.ChannelStatusEnabled}
		require.NoError(t, model.DB.Create(&ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
		for _, mem := range []bool{false, true} {
			common.MemoryCacheEnabled = mem
			if mem {
				model.InitChannelCache()
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			retry := &service.RetryParam{Ctx: c, TokenGroup: "A", ModelName: "m"}
			first, _, err := service.CacheGetRandomSatisfiedChannel(retry)
			require.NoError(t, err)
			require.NotNil(t, first)
			retry.ExcludeChannel(first.Id)
			retry.IncreaseRetry()
			next, _, err := service.CacheGetRandomSatisfiedChannel(retry)
			require.NoError(t, err)
			require.NotNil(t, next)
			can := model.HasAvailableChannelForGroupModel("A", "gpt-4o-gizmo-test")
			actual, _, err := model.SelectChannelWithTrace("A", "gpt-4o-gizmo-test", 0, nil)
			require.NoError(t, err)
			require.EqualValues(t, 30, *first.Priority)
			require.EqualValues(t, 20, *next.Priority)
			require.True(t, can)
			require.NotNil(t, actual)
		}
	})
	t.Run("MultiKey", func(t *testing.T) {
		req := setupSessionPolicyTest(t, model.Token{Group: "A"})
		require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 1).Update("channel_info", model.ChannelInfo{IsMultiKey: true, MultiKeyStatusList: map[int]int{0: common.ChannelStatusManuallyDisabled}}).Error)
		var ch model.Channel
		require.NoError(t, model.DB.First(&ch, 1).Error)
		_, _, err := ch.GetNextEnabledKey()
		require.NotNil(t, err)
		req("keytest", 503, "")
	})

	t.Run("QQGroupChange", func(t *testing.T) {
		req := setupSessionPolicyTest(t, model.Token{Group: "A", SessionGroupFailoverEnabled: true, SessionFailoverGroups: `["A","B"]`})
		reset()
		tok, err := model.UpdateTokenGroupByIds(1, 1, "B")
		require.NoError(t, err)
		require.Equal(t, "B", tok.Group)
		req("fresh", 200, "B/2")
	})
	t.Run("RemovedP0", func(t *testing.T) {
		req := setupSessionPolicyTest(t, model.Token{Group: "B", SessionGroupFailoverEnabled: true, SessionFailoverGroups: `["B","A"]`})
		reset()
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"A":"A"}`))
		req("fresh", 200, "A/1")
	})
	t.Run("CrossModel", func(t *testing.T) {
		req := setupSessionPolicyTest(t, model.Token{Group: "A", SessionGroupFailoverEnabled: true, SessionFailoverGroups: `["A","B"]`})
		reset()
		require.NoError(t, model.DB.Where("channel_id = ?", 1).Delete(&model.Ability{}).Error)
		require.NoError(t, model.DB.Create(&model.Ability{ChannelId: 1, Group: "A", Model: "only-A", Enabled: true}).Error)
		req("new1", 200, "B/2")
		gateway := gin.New()
		gateway.POST("/v1/responses", middleware.BodyStorageCleanup(), middleware.TokenAuth(), middleware.ModelRequestRateLimit(), middleware.Distribute(), func(c *gin.Context) { c.Status(200) })
		next := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"only-A","prompt_cache_key":"new2"}`))
		next.Header.Set("Content-Type", "application/json")
		next.Header.Set("Authorization", "Bearer sk-policy")
		w := httptest.NewRecorder()
		gateway.ServeHTTP(w, next)
		require.Equal(t, 200, w.Code, w.Body.String())
	})
	for _, tc := range []struct {
		name                                                                     string
		aStatus, bStatus, retries, threshold, requests                           int
		wantStatus, wantCallsA, wantCallsB, wantLevel, wantFailures, wantBreaker int
	}{
		{"Recovered", 502, 200, 0, 1, 1, 200, 1, 1, 0, 0, 1},
		{"BothFailed", 502, 502, 0, 2, 1, 502, 1, 1, 0, 1, 1},
		{"Exhausted", 502, 502, 2, 2, 1, 502, 1, 1, 0, 1, 1},
		{"Locked", 502, 200, 0, 2, 3, 502, 3, 0, 1, 0, 3},
		{"RateLimited", 429, 200, 0, 1, 5, 200, 5, 5, 0, 0, 0},
		{"Auto", 502, 200, 1, 1, 1, 200, 1, 1, 0, 0, 0},
		{"TokenCombination", 502, 200, 0, 1, 1, 200, 1, 1, 0, 0, 0},
		{"WS", 502, 200, 0, 1, 1, 502, 1, 0, 1, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupRelaySessionRoutes(t)
			configureRoutingPool(t)
			reset()
			prevRetry, prevRatios := common.RetryTimes, ratio_setting.TokenPricesSnapshot()
			t.Cleanup(func() {
				common.RetryTimes = prevRetry
				ratio_setting.PublishTokenPrices(prevRatios)
			})
			common.RetryTimes = tc.retries
			require.NoError(t, model.DB.AutoMigrate(&model.Log{}, &model.BillingOperation{}, &model.UsageJournal{}, &model.PerfMetricBucket{}))
			ratio_setting.PublishTokenPrices(ratio_setting.TokenCatalog{"gpt-test": {Input: 2, Output: 4}})
			require.NoError(t, model.DB.Create(&model.User{Id: 1, Username: "u", Group: "A", Status: common.UserStatusEnabled, Quota: 10000000, Setting: `{"billing_preference":"wallet_only","quota_warning_threshold":-1}`}).Error)
			token := model.Token{Id: 1, UserId: 1, Key: "mockreview", Group: "pool", SessionGroupFailoverEnabled: true, SessionFailoverGroups: `["pool","C"]`, SessionFailoverThreshold: tc.threshold, UnlimitedQuota: true, ExpiredTime: -1, Status: common.TokenStatusEnabled}
			switch tc.name {
			case "WS":
				token.Group = "A"
				token.SessionFailoverGroups = `["A","B"]`
			case "Auto":
				token.Group = "auto"
				token.CrossGroupRetry = true
				token.SessionGroupFailoverEnabled = false
				token.SessionFailoverGroups = ""
				oldAuto := setting.AutoGroups2JsonString()
				t.Cleanup(func() { require.NoError(t, setting.UpdateAutoGroupsByJsonString(oldAuto)) })
				require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"A":"A","B":"B","auto":"auto"}`))
				require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["A","B"]`))
			case "TokenCombination":
				token.Group = "A"
				token.SessionGroupFailoverEnabled = false
				token.SessionFailoverGroups = ""
				token.ModelGroupCombinationEnabled = true
				token.ModelGroupCombinationGroups = `[{"group":"A","models":["gpt-test"]},{"group":"B","models":["gpt-test"]}]`
			}
			require.NoError(t, model.DB.Create(&token).Error)
			var calls [2]atomic.Int32
			for idx, status := range []int{tc.aStatus, tc.bStatus} {
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls[idx].Add(1)
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(status)
					if status != 200 {
						fmt.Fprint(w, `{"error":{"message":"mock upstream failure","type":"api_error","code":"mock"}}`)
						return
					}
					fmt.Fprint(w, `{"id":"chatcmpl-mock","object":"chat.completion","model":"gpt-test","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`)
				}))
				t.Cleanup(upstream.Close)
				require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", idx+1).Updates(map[string]any{"base_url": upstream.URL, "models": "gpt-test"}).Error)
			}
			fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected call to C"); w.WriteHeader(503) }))
			t.Cleanup(fallback.Close)
			require.NoError(t, model.DB.Create(&model.Channel{Id: 3, Name: "C", Group: "C", Models: "gpt-test", Type: 1, Key: "local", BaseURL: &fallback.URL, Status: common.ChannelStatusEnabled}).Error)
			require.NoError(t, model.DB.Create(&model.Ability{Group: "C", Model: "gpt-test", ChannelId: 3, Enabled: true}).Error)
			engine := gin.New()
			engine.Use(middleware.RequestId())
			SetRelayRouter(engine)
			if tc.name == "WS" {
				gateway := parallelResponsesServer(t, engine)
				ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(gateway.URL, "http")+"/v1/responses", http.Header{"Authorization": {"Bearer sk-mockreview"}})
				require.NoError(t, err)
				defer ws.Close()
				require.NoError(t, ws.SetReadDeadline(time.Now().Add(5*time.Second)))
				require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.create","model":"gpt-test","input":"hello"}`)))
				_, data, err := ws.ReadMessage()
				require.NoError(t, err)
				require.EqualValues(t, tc.wantStatus, gjson.GetBytes(data, "status").Int(), string(data))
				_, _, _ = ws.ReadMessage()
			} else {
				for range tc.requests {
					req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"gpt-test","messages":[{"role":"user","content":"hi"}]}`))
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("Authorization", "Bearer sk-mockreview")
					if tc.name == "Locked" {
						req.Header.Set("X-Session-ID", "locked")
					}
					w := httptest.NewRecorder()
					engine.ServeHTTP(w, req)
					require.Equal(t, tc.wantStatus, w.Code, w.Body.String())
				}
			}
			state := service.GetApiKeyGroupFailoverRuntime(&token)
			if state != nil {
				require.Equal(t, tc.wantLevel, state.CurrentLevel)
				require.Equal(t, tc.wantFailures, state.FailureCount)
			} else {
				require.False(t, token.SessionGroupFailoverEnabled)
			}
			summary, err := service.GetGroupCombinationCircuitBreakerSummary()
			require.NoError(t, err)
			require.Equal(t, tc.wantBreaker, summary.Groups[0].ConsecutiveFailures)
			require.EqualValues(t, tc.wantCallsA, calls[0].Load())
			require.EqualValues(t, tc.wantCallsB, calls[1].Load())
		})
	}
}

func TestRoutePreviewReadOnly(t *testing.T) {
	setupRelaySessionRoutes(t)
	configureRoutingPool(t)
	require.NoError(t, model.DB.Create(&model.User{Id: 1, Username: "test", Group: "A", Status: common.UserStatusEnabled}).Error)
	token := model.Token{Id: 1, UserId: 1, Key: "private-preview-key", Group: "pool", SessionGroupFailoverEnabled: true, SessionFailoverGroups: `["pool","C"]`, UnlimitedQuota: true}
	require.NoError(t, model.DB.Create(&token).Error)
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 1).Updates(map[string]any{
		"settings":      `{"client_restrictions":{"codex":"deny"}}`,
		"model_mapping": `{"gpt-test":"mapped"}`,
	}).Error)
	now := time.Now().Unix() - 60
	lock := model.RelaySession{ID: "lock", UserID: 1, TokenID: 1, LastGroup: "B", LastChannelID: 2, RequestedGroup: "pool", CreatedAt: now, LastSeenAt: now, SessionKey: "private-session"}
	require.NoError(t, model.DB.Create(&lock).Error)
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	old := common.RDB
	common.RDB, common.RedisEnabled = client, true
	t.Cleanup(func() { common.RDB, common.RedisEnabled = old, false; _ = client.Close() })
	preview := func(body string) gjson.Result {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/option/routing/preview", strings.NewReader(body))
		controller.PreviewRoute(c)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "private-")
		require.NotContains(t, w.Body.String(), "test-A")
		require.True(t, gjson.Get(w.Body.String(), "success").Bool(), w.Body.String())
		return gjson.Get(w.Body.String(), "data.route.decision")
	}
	fresh := preview(`{"token_id":1,"model":"gpt-test"}`)
	require.Equal(t, "A", fresh.Get("actual_group").String())
	require.Equal(t, "mapped", fresh.Get("upstream_model").String())
	require.EqualValues(t, 2, fresh.Get("max_attempts").Int())
	restricted := preview(`{"token_id":1,"model":"gpt-test","client":"codex"}`)
	require.Equal(t, "B", restricted.Get("actual_group").String())
	pinned := preview(`{"token_id":1,"model":"gpt-test","session_id":"lock"}`)
	require.True(t, pinned.Get("session_locked").Bool())
	require.EqualValues(t, 2, pinned.Get("channel_id").Int())
	require.EqualValues(t, 1, pinned.Get("max_attempts").Int())
	require.Empty(t, server.Keys())
	var sessions []model.RelaySession
	require.NoError(t, model.DB.Find(&sessions).Error)
	require.Len(t, sessions, 1)
	require.Equal(t, now, sessions[0].LastSeenAt)
}
