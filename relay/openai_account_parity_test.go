package relay

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel/codex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestManagedCodexTerminalParity(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	const delta = `data: {"type":"response.output_text.delta","delta":"partial","output_index":0,"content_index":0}

`
	const done = `data: {"type":"response.done","response":{"id":"resp_1","object":"response","model":"gpt-5","output":[],"tools":[{"type":"web_search_preview"}],"usage":{"input_tokens":120,"output_tokens":7,"total_tokens":127,"input_tokens_details":{"cached_tokens":100},"output_tokens_details":{"reasoning_tokens":4}}}}

`
	const searches = `data: {"type":"response.output_item.done","output_index":1,"item":{"type":"web_search_call","id":"ws_1","status":"completed"}}

data: {"type":"response.output_item.done","output_index":2,"item":{"type":"web_search_call","id":"ws_2","status":"completed"}}

`
	for _, tc := range []struct {
		name, wire string
		calls      int
	}{
		{"empty output", delta + done, 0},
		{"two searches", delta + searches + done, 2},
		{"truncated", delta, -1},
		{"failed after output", delta + `data: {"type":"response.failed","response":{"error":{"code":"upstream_failed","message":"failed"}}}`, -1},
		{"malformed terminal", delta + `data: {"type":"response.completed"}`, -1},
		{"cancelled", delta + `data: {"type":"response.cancelled"}`, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.wire)
			}))
			defer upstream.Close()
			for _, chat := range []bool{true, false} {
				for _, stream := range []bool{true, false} {
					t.Run(fmt.Sprintf("chat=%t/stream=%t", chat, stream), func(t *testing.T) {
						path := "/v1/responses"
						if chat {
							path = "/v1/chat/completions"
						}
						rec := httptest.NewRecorder()
						c, _ := gin.CreateTestContext(rec)
						c.Request = httptest.NewRequest(http.MethodPost, path, nil)
						common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
						common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, 3)
						common.SetContextKey(c, constant.ContextKeyChannelKey, `{"access_token":"local","account_id":"test"}`)
						common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
						common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-5")
						a := &codex.Adaptor{}
						var usage *dto.Usage
						var apiErr *types.NewAPIError
						var info *relaycommon.RelayInfo
						if chat {
							request := &dto.GeneralOpenAIRequest{Model: "gpt-5", Stream: &stream, Messages: []dto.Message{{Role: "user", Content: "Hi"}}}
							info = relaycommon.GenRelayInfoOpenAI(c, request)
							info.InitChannelMeta(c)
							usage, apiErr = chatCompletionsViaResponses(c, info, a, request)
						} else {
							req := &dto.OpenAIResponsesRequest{Model: "gpt-5", Stream: &stream, Input: []byte(`"Hi"`), Tools: []byte(`[{"type":"web_search_preview"}]`)}
							info = relaycommon.GenRelayInfoResponses(c, req)
							info.InitChannelMeta(c)
							raw, err := common.Marshal(req)
							require.NoError(t, err)
							result, err := a.DoRequest(c, info, strings.NewReader(string(raw)))
							if err != nil {
								require.ErrorAs(t, err, &apiErr)
							} else {
								var u any
								u, apiErr = a.DoResponse(c, result.(*http.Response), info)
								usage, _ = u.(*dto.Usage)
							}
						}
						data := rec.Body.String()
						if tc.calls < 0 {
							require.NotNil(t, apiErr)
							require.True(t, types.IsSkipRetryError(apiErr))
							require.NotContains(t, data, "[DONE]")
							require.NotContains(t, data, `"finish_reason":"stop"`)
							return
						}
						require.Nil(t, apiErr)
						require.NotNil(t, usage)
						require.Equal(t, 127, usage.TotalTokens)
						require.Equal(t, 100, usage.PromptTokensDetails.CachedTokens)
						require.Equal(t, 4, usage.CompletionTokenDetails.ReasoningTokens)
						require.Contains(t, data, "partial")
						if !chat && stream {
							require.Contains(t, data, `"text":"partial"`)
						}
						if !chat && !stream {
							require.Equal(t, "partial", gjson.Get(data, "output.0.content.0.text").Str)
						}
						if !chat || tc.calls > 0 {
							require.Equal(t, tc.calls, info.ResponsesUsageInfo.BuiltInTools[dto.BuildInToolWebSearchPreview].CallCount)
						}
					})
				}
			}
		})
	}
}

func TestManagedCodexResponsesWireFields(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	sent := make(chan []byte, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		sent <- raw
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"stop before billing"}}`)
	}))
	defer upstream.Close()
	const body = `{"model":"gpt-6.3-astra","input":[{"type":"message","role":"developer","content":"rules"},{"role":"user","content":"hello"}],
		"stream":true,"store":false,"service_tier":"priority","reasoning":{"effort":"xhigh"},"parallel_tool_calls":false,
		"prompt_cache_options":{"ttl":"12h","extra":9007199254740993},"request_country":null,"access_programs":{"example":false},
		"stream_options":{"reasoning_summary_delivery":"sequential_cutoff","include_usage":true,"include_obfuscation":true}}`
	for _, tc := range []struct {
		name                               string
		ws, passthrough, allowTier, manual bool
		mode                               dto.ServiceTierMode
		wantTier                           string
	}{
		{name: "http"},
		{name: "http priority", allowTier: true, wantTier: "priority"},
		{name: "http passthrough", passthrough: true, wantTier: "priority"},
		{name: "raw http disabled", passthrough: true, mode: dto.ServiceTierDisabled},
		{name: "raw http ultrafast", passthrough: true, mode: dto.ServiceTierUltrafast, wantTier: "ultrafast"},
		{name: "http fast", mode: dto.ServiceTierFast, wantTier: "priority"},
		{name: "ws", ws: true},
		{name: "ws ultrafast", ws: true, mode: dto.ServiceTierUltrafast, wantTier: "ultrafast"},
		{name: "ws fast", ws: true, mode: dto.ServiceTierFast, wantTier: "priority"},
		{name: "manual key", manual: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, connection := newResponsesWebSocketTestContext(t)
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-6.3-astra")
			common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
			if !tc.manual {
				common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, 3)
			}
			common.SetContextKey(c, constant.ContextKeyChannelKey, `{"access_token":"local","account_id":"test"}`)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: tc.passthrough, RequestBodyCompression: "none"})
			common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{AllowServiceTier: tc.allowTier, ServiceTierMode: tc.mode})
			if tc.mode.IsForced() && !tc.passthrough {
				common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]any{"service_tier": "flex"})
			}
			var got []byte
			if tc.ws {
				raw := []byte(`{"type":"response.create","generate":false,` + body[1:])
				event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
				require.NoError(t, err)
				_, payload, apiErr := prepareResponsesWebSocketRound(c, connection, event, raw, 1)
				require.Nil(t, apiErr)
				got = payload
				require.Equal(t, "false", gjson.GetBytes(got, "generate").Raw)
			} else {
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
				defer common.CleanupBodyStorage(c)
				var request dto.OpenAIResponsesRequest
				require.NoError(t, common.UnmarshalJsonStr(body, &request))
				apiErr := ResponsesHelper(c, relaycommon.GenRelayInfoResponses(c, &request))
				require.NotNil(t, apiErr)
				require.Equal(t, http.StatusBadRequest, apiErr.UpstreamStatusCode)
				require.Len(t, sent, 1)
				got = <-sent
			}
			out := gjson.ParseBytes(got)
			require.Equal(t, tc.wantTier != "", out.Get("service_tier").Exists())
			require.Equal(t, tc.wantTier, out.Get("service_tier").Str)
			require.JSONEq(t, gjson.Get(body, "input").Raw, out.Get("input").Raw)
			if tc.manual {
				require.Equal(t, `""`, out.Get("instructions").Raw)
				for _, key := range []string{"prompt_cache_options", "request_country", "access_programs", "stream_options.reasoning_summary_delivery"} {
					require.False(t, out.Get(key).Exists(), key)
				}
				return
			}
			require.False(t, out.Get("instructions").Exists())
			require.Equal(t, "true", out.Get("stream").Raw)
			require.Equal(t, "false", out.Get("store").Raw)
			require.Equal(t, "false", out.Get("parallel_tool_calls").Raw)
			require.Equal(t, "xhigh", out.Get("reasoning.effort").Str)
			require.Equal(t, "12h", out.Get("prompt_cache_options.ttl").Str)
			require.Equal(t, "9007199254740993", out.Get("prompt_cache_options.extra").Raw)
			require.Equal(t, "null", out.Get("request_country").Raw)
			require.Equal(t, "false", out.Get("access_programs.example").Raw)
			require.JSONEq(t, `{"reasoning_summary_delivery":"sequential_cutoff"}`, out.Get("stream_options").Raw)
		})
	}
}

func TestManagedCodexCompactRequest(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	type capture struct {
		headers http.Header
		body    []byte
	}
	sent := make(chan capture, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sent <- capture{r.Header.Clone(), raw}
		// Stop before the quota settlement step. Only the serialized request matters.
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"test"}}`)
	}))
	defer upstream.Close()
	const raw = `{"model":"gpt-5","input":"hi","tools":[{"type":"function","name":"clock"}],"text":{"verbosity":"low"},"parallel_tool_calls":false,"previous_response_id":"resp_1","store":true,"stream":true}`
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses/compact", strings.NewReader(raw))
	c.Request.Header.Set("Accept", "*/*")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
	common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, 3)
	common.SetContextKey(c, constant.ContextKeyChannelKey, `{"access_token":"local","account_id":"test"}`)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-5")
	var req dto.OpenAIResponsesCompactionRequest
	require.NoError(t, common.UnmarshalJsonStr(raw, &req))
	c.Set("id", 12)
	c.Set("token_id", 42)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
	info := relaycommon.GenRelayInfoResponsesCompaction(c, &req)
	info.InitChannelMeta(c)
	service.BindCodexResponse(info, "resp_1")
	apiErr := ResponsesHelper(c, info)
	require.NotNil(t, apiErr)
	require.Equal(t, http.StatusBadRequest, apiErr.UpstreamStatusCode)
	require.Len(t, sent, 1)
	got := <-sent
	require.Equal(t, "application/json", got.headers.Get("Accept"))
	require.Empty(t, got.headers.Get("OpenAI-Beta"))
	require.Equal(t, "clock", gjson.GetBytes(got.body, "tools.0.name").Str)
	require.Equal(t, "false", gjson.GetBytes(got.body, "parallel_tool_calls").Raw)
	require.Equal(t, "low", gjson.GetBytes(got.body, "text.verbosity").Str)
	require.Equal(t, "resp_1", gjson.GetBytes(got.body, "previous_response_id").Str)
	require.False(t, gjson.GetBytes(got.body, "stream").Exists())
	require.False(t, gjson.GetBytes(got.body, "store").Exists())
}

func TestManagedCodexNativeWSTermination(t *testing.T) {
	for _, kind := range []string{"response.cancelled", "response.canceled", "response.error"} {
		t.Run(kind, func(t *testing.T) {
			c, info := newResponsesWebSocketTestContext(t)
			s := &responsesWebSocketSession{c: c, connectionInfo: info, state: responsesWebSocketStateGenerating, round: &relaycommon.RelayInfo{}}
			s.steering.responseID = "active"
			s.handleUpstreamEvent(dto.ResponsesStreamResponse{Type: kind, Response: &dto.OpenAIResponsesResponse{ID: "stale"}})
			require.NotNil(t, s.round)
			s.handleUpstreamEvent(dto.ResponsesStreamResponse{Type: kind})
			require.Nil(t, s.round)
			require.Equal(t, responsesWebSocketStateIdle, s.state)
			require.Equal(t, responsesWebSocketStateIdle, info.ResponsesWebSocketState)
			require.Empty(t, s.steering.responseID)
		})
	}
}
