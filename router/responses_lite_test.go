package router

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const liteTestQuota = money.Dollar

func newLiteRouter(t *testing.T, upstream http.HandlerFunc, ch model.Channel) *gin.Engine {
	t.Helper()
	setupRelayRouterTestDB(t)
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	db := model.DB
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.BillingOperation{}, &model.UsageJournal{}, &model.Log{}, &model.RelaySession{}, &model.PerfMetricBucket{}))
	oldRatios := ratio_setting.TokenPricesSnapshot()
	t.Cleanup(func() { ratio_setting.PublishTokenPrices(oldRatios) })
	ratio_setting.PublishTokenPrices(ratio_setting.TokenCatalog{"gpt-4o": {Input: 2, Output: 8}})
	user := model.User{
		Username: "lite", Status: common.UserStatusEnabled, Group: "default", Quota: liteTestQuota,
		Setting: `{"billing_preference":"wallet_only","quota_warning_threshold":-1}`,
	}
	require.NoError(t, db.Create(&user).Error)
	key := model.Token{UserId: user.Id, Key: "litetestkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: liteTestQuota}
	require.NoError(t, db.Create(&key).Error)
	server := parallelResponsesServer(t, upstream)
	ch.BaseURL, ch.Name, ch.Group, ch.Models, ch.Status = &server.URL, "lite", "default", "gpt-4o", common.ChannelStatusEnabled
	if ch.Type == 0 {
		ch.Type, ch.Key = constant.ChannelTypeOpenAI, "upstream-key"
	}
	require.NoError(t, db.Create(&ch).Error)
	require.NoError(t, db.Create(&model.Ability{ChannelId: ch.Id, Group: ch.Group, Model: ch.Models, Enabled: true}).Error)
	engine := gin.New()
	engine.Use(middleware.RequestId())
	SetRelayRouter(engine)
	return engine
}

func litePost(engine *gin.Engine, path, body, header string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer litetestkey")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Codex-Turn-Metadata", `{"thread_id":"t"}`)
	if header != "" {
		req.Header.Set("X-OpenAI-Internal-Codex-Responses-Lite", header)
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}

const liteRequest = `{"model":"gpt-4o","input":[{"type":"additional_tools","role":"developer","tools":[{"type":"namespace","name":"collaboration"}]},{"role":"user","content":"hello"}],"tools":["exec",{"type":"tool_search"}],"reasoning":{"context":"all_turns"},"parallel_tool_calls":false,"client_metadata":{"custom":9007199254740993}}`
const liteResponse = `{"id":"resp_lite","status":"completed","output":[],"tools":["exec",{"type":"tool_search"}],"usage":{"input_tokens":16,"output_tokens":4,"total_tokens":20}}`

func TestResponsesLiteHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, path, header, expected string
		channel                      model.Channel
	}{
		{"regular", "/v1/responses", "false", "", model.Channel{}},
		{"header", "/v1/responses", "TRUE", "true", model.Channel{}},
		{"alias", "/v1/responses/lite", "", "true", model.Channel{}},
		{"override", "/v1/responses/lite", "", "false", model.Channel{HeaderOverride: common.GetPointer(`{"X-OpenAI-Internal-Codex-Responses-Lite":"false"}`)}},
		{"delete", "/v1/responses", "true", "", model.Channel{ParamOverride: common.GetPointer(`{"operations":[{"mode":"delete_header","path":"X-OpenAI-Internal-Codex-Responses-Lite"}]}`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := newLiteRouter(t, func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/responses?x=1", r.URL.RequestURI())
				assert.Equal(t, tc.expected, r.Header.Get(constant.ResponsesLiteHeader))
				assert.Equal(t, "Bearer upstream-key", r.Header.Get("Authorization"))
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Equal(t, "all_turns", gjson.GetBytes(body, "reasoning.context").Str)
				assert.Equal(t, "false", gjson.GetBytes(body, "parallel_tool_calls").Raw)
				assert.Equal(t, "collaboration", gjson.GetBytes(body, "input.0.tools.0.name").Str)
				assert.Equal(t, "exec", gjson.GetBytes(body, "tools.0").Str)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, liteResponse)
			}, tc.channel)
			rec := litePost(engine, tc.path+"?x=1", liteRequest, tc.header)
			require.Equal(t, 200, rec.Code, rec.Body.String())
			require.JSONEq(t, liteResponse, rec.Body.String())
			var log model.Log
			require.NoError(t, model.DB.Where("type = ?", model.LogTypeConsume).First(&log).Error)
			require.Equal(t, tc.path, gjson.Get(log.Other, "request_path").Str)
			require.Equal(t, 16, log.PromptTokens)
			require.Equal(t, 4, log.CompletionTokens)
		})
	}
}

func TestResponsesLiteWebSocket(t *testing.T) {
	for _, tc := range []struct {
		name, path, header string
		native             bool
	}{
		{"sse bridge", "/v1/responses", "true", false},
		{"ws alias", "/v1/responses/lite", "", true},
		{"ws frame", "/v1/responses", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := newLiteRouter(t, func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/responses", r.URL.Path)
				conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
				if !assert.NoError(t, err) {
					return
				}
				defer conn.Close()
				_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
				_, frame, err := conn.ReadMessage()
				if !assert.NoError(t, err) {
					return
				}
				assert.Equal(t, "response.create", gjson.GetBytes(frame, "type").Str)
				assert.Equal(t, "true", gjson.GetBytes(frame, "client_metadata.ws_request_header_x_openai_internal_codex_responses_lite").Str)
				assert.Equal(t, "9007199254740993", gjson.GetBytes(frame, "client_metadata.custom").Raw)
				assert.Equal(t, "all_turns", gjson.GetBytes(frame, "reasoning.context").Str)
				assert.Equal(t, "collaboration", gjson.GetBytes(frame, "input.0.tools.0.name").Str)
				assert.Equal(t, "false", gjson.GetBytes(frame, "parallel_tool_calls").Raw)
				assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.completed","response":`+liteResponse+`}`)))
				_, _, _ = conn.ReadMessage()
			}, model.Channel{OtherSettings: `{"use_responses_websocket":true,"reuse_responses_websocket":false}`})
			if !tc.native {
				rec := litePost(engine, tc.path, `{"stream":true,`+liteRequest[1:], tc.header)
				require.Equal(t, 200, rec.Code, rec.Body.String())
				require.Contains(t, rec.Body.String(), "response.completed")
				return
			}
			gateway := parallelResponsesServer(t, engine)
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(gateway.URL, "http")+tc.path, http.Header{"Authorization": {"Bearer litetestkey"}})
			require.NoError(t, err)
			defer ws.Close()
			_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
			body := `{"type":"response.create",` + liteRequest[1:]
			if tc.path == "/v1/responses" {
				body = strings.Replace(body, `"custom":`, `"ws_request_header_x_openai_internal_codex_responses_lite":"true","custom":`, 1)
			}
			require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(body)))
			_, data, err := ws.ReadMessage()
			require.NoError(t, err)
			require.Equal(t, "response.completed", gjson.GetBytes(data, "type").Str, string(data))
			_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		})
	}
}

func TestResponsesWebSocketSSEBridge(t *testing.T) {
	for _, tc := range []struct {
		name, settings, path, expectedPath string
		channelType                        int
	}{
		{"auto", "", "/v1/responses", "/v1/responses", constant.ChannelTypeOpenAI},
		{"disabled with upstream WS for POST", `{"supports_responses_websocket":false,"use_responses_websocket":true}`, "/v1/responses/lite", "/v1/responses", constant.ChannelTypeOpenAI},
		{"Azure", "", "/v1/responses", "/openai/v1/responses", constant.ChannelTypeAzure},
		{"Codex", "", "/v1/responses", "/backend-api/codex/responses", constant.ChannelTypeCodex},
		{"SSE adapter", "", "/v1/responses", "/api/v2/apps/protocols/compatible-mode/v1/responses", constant.ChannelTypeAli},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := make(chan string, 8)
			key := "upstream-key"
			if tc.channelType == constant.ChannelTypeCodex {
				key = `{"access_token":"upstream-key","account_id":"test"}`
			}
			engine := newLiteRouter(t, func(w http.ResponseWriter, r *http.Request) {
				requests <- r.Method
				assert.Equal(t, tc.expectedPath, r.URL.Path)
				if tc.channelType == constant.ChannelTypeAzure {
					assert.Equal(t, "upstream-key", r.Header.Get("api-key"))
					assert.Equal(t, "preview", r.URL.Query().Get("api-version"))
				} else {
					assert.Equal(t, "Bearer upstream-key", r.Header.Get("Authorization"))
				}
				if r.Method == http.MethodGet {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				assert.Equal(t, "text/event-stream", r.Header.Get("Accept"))
				assert.Empty(t, r.Header.Get("Upgrade"))
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Equal(t, "true", gjson.GetBytes(body, "stream").Raw)
				assert.False(t, gjson.GetBytes(body, "type").Exists())
				if tc.channelType == constant.ChannelTypeOpenAI {
					if tc.path == "/v1/responses/lite" || gjson.GetBytes(body, "input").Str == "first" {
						assert.Equal(t, "true", r.Header.Get(constant.ResponsesLiteHeader))
					} else {
						assert.Empty(t, r.Header.Get(constant.ResponsesLiteHeader))
					}
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":"+liteResponse+"}\n\n")
			}, model.Channel{Type: tc.channelType, Key: key, OtherSettings: tc.settings})
			gateway := parallelResponsesServer(t, engine)
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(gateway.URL, "http")+tc.path, http.Header{"Authorization": {"Bearer litetestkey"}})
			require.NoError(t, err)
			defer ws.Close()
			_ = ws.SetReadDeadline(time.Now().Add(6 * time.Second))
			for _, raw := range []string{
				`{"type":"response.create","model":"gpt-4o","input":"first","client_metadata":{"ws_request_header_x_openai_internal_codex_responses_lite":"true"}}`,
				`{"type":"response.create","input":"second"}`,
			} {
				require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(raw)))
				message, data, err := ws.ReadMessage()
				require.NoError(t, err)
				require.Equal(t, websocket.TextMessage, message)
				require.JSONEq(t, `{"type":"response.completed","response":`+liteResponse+`}`, string(data))
			}
			if tc.settings == "" && tc.channelType != constant.ChannelTypeAli {
				require.Len(t, requests, 3)
				require.Equal(t, "GET", <-requests)
			}
			require.Len(t, requests, 2)
			require.Equal(t, "POST", <-requests)
			require.Equal(t, "POST", <-requests)
			var logs []model.Log
			require.NoError(t, model.DB.Order("id").Find(&logs).Error)
			require.Len(t, logs, 2)
			require.NotEqual(t, logs[0].RequestId, logs[1].RequestId)
			for _, log := range logs {
				require.Equal(t, "completed", log.Status)
				require.Equal(t, 16, log.PromptTokens)
				require.Equal(t, 4, log.CompletionTokens)
				require.True(t, gjson.Get(log.Other, "ws").Bool())
				require.False(t, gjson.Get(log.Other, "upstream_ws").Bool())
			}
		})
	}
}

func TestAlphaSearchBilling(t *testing.T) {
	const request = `{"model":"gpt-4o","id":"search_1","commands":{"search_query":[{"q":"news"},{"q":"events"}]},"settings":{"external_web_access":false,"limit":0},"prompt_cache_key":"ignored","store":false,"sequence":9007199254740993}`
	const result = `{"output":"answer","encrypted_output":"cipher","results":[{"ref_id":"turn0search0"}]}`
	for _, tc := range []struct {
		name                   string
		upstreamStatus, status int
		response               string
		codex, disabled        bool
	}{
		{"sub2api", 200, 200, result, false, false},
		{"codex", 200, 200, result, true, false},
		{"upstream failure", 400, 400, `{"error":{"message":"bad search","type":"invalid_request_error"}}`, false, false},
		{"error envelope", 200, 502, `{"error":{"message":"failed"}}`, false, false},
		{"disabled", 0, 403, "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch := model.Channel{OtherSettings: `{"use_responses_websocket":true}`, ModelMapping: common.GetPointer(`{"gpt-4o":"mapped"}`)}
			path, auth := "/v1/alpha/search", "Bearer upstream-key"
			if tc.codex {
				ch.Type, ch.Key = constant.ChannelTypeCodex, `{"access_token":"test-codex","account_id":"test-account"}`
				path, auth = "/backend-api/codex/alpha/search", "Bearer test-codex"
			}
			if tc.disabled {
				ch.OtherSettings = `{"disable_responses_web_search_tool":true}`
			}
			engine := newLiteRouter(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.disabled {
					t.Error("disabled search reached upstream")
					w.WriteHeader(500)
					return
				}
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, path+"?version=1", r.URL.RequestURI())
				assert.Equal(t, auth, r.Header.Get("Authorization"))
				assert.Equal(t, `{"thread_id":"t"}`, r.Header.Get("X-Codex-Turn-Metadata"))
				assert.Empty(t, r.Header.Get("OpenAI-Beta"))
				assert.Empty(t, r.Header.Get(constant.ResponsesLiteHeader))
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Equal(t, "mapped", gjson.GetBytes(body, "model").Str)
				assert.Equal(t, "events", gjson.GetBytes(body, "commands.search_query.1.q").Str)
				assert.Equal(t, "false", gjson.GetBytes(body, "settings.external_web_access").Raw)
				assert.Equal(t, "0", gjson.GetBytes(body, "settings.limit").Raw)
				assert.Equal(t, "9007199254740993", gjson.GetBytes(body, "sequence").Raw)
				assert.False(t, gjson.GetBytes(body, "store").Exists())
				assert.False(t, gjson.GetBytes(body, "prompt_cache_key").Exists())
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.upstreamStatus)
				_, _ = io.WriteString(w, tc.response)
			}, ch)
			rec := litePost(engine, "/v1/alpha/search?version=1", request, "true")
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			var logs []model.Log
			require.NoError(t, model.DB.Where("type = ?", model.LogTypeConsume).Find(&logs).Error)
			var charged money.USD
			if tc.status == 200 {
				require.Equal(t, result, rec.Body.String())
				require.Len(t, logs, 1)
				price := operation_setting.GetWebSearchPricePerThousand("gpt-4o", "medium")
				charged = money.USD(price * 1e6)
				require.Positive(t, charged)
				require.EqualValues(t, charged, logs[0].Quota)
				require.Zero(t, logs[0].PromptTokens)
				require.Zero(t, logs[0].CompletionTokens)
				require.EqualValues(t, 1, gjson.Get(logs[0].Other, "web_search_call_count").Int())
				require.Equal(t, price, gjson.Get(logs[0].Other, "web_search_price").Float())
			} else {
				require.Empty(t, logs)
			}
			require.Eventually(t, func() bool {
				var user model.User
				var token model.Token
				return model.DB.First(&user).Error == nil && model.DB.First(&token).Error == nil &&
					user.Quota == liteTestQuota-charged && token.RemainQuota == liteTestQuota-charged
			}, 3*time.Second, 10*time.Millisecond)
		})
	}
}
