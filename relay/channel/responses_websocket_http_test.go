package channel_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/codex"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const completedResponse = `{"type":"response.completed","response":{"id":"resp_test","object":"response","model":"gpt-test","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]}],"usage":{"input_tokens":9,"output_tokens":2,"total_tokens":11,"input_tokens_details":{"cached_tokens":3}},"custom_field":9007199254740993}}`

func bridgeTestInfo(t *testing.T, baseURL string, channelType int, stream bool) (*gin.Context, *relaycommon.RelayInfo, channel.Adaptor) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	t.Cleanup(cancel)
	c.Request = c.Request.WithContext(ctx)
	c.Request.Header.Set("Content-Type", "application/json")
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: channelType, ChannelBaseUrl: baseURL, ApiKey: "upstream-key",
			ChannelOtherSettings: dto.ChannelOtherSettings{UseResponsesWebSocket: true},
			HeadersOverride:      map[string]any{"X-Upstream-Test": "custom"},
			UpstreamModelName:    "gpt-test",
		},
		RelayMode: relayconstant.RelayModeResponses, RequestURLPath: "/v1/responses", IsStream: stream,
		RelayFormat: types.RelayFormatOpenAIResponses, Transport: types.RelayTransportHTTP,
	}
	var adaptor channel.Adaptor = &openai.Adaptor{}
	if channelType == constant.ChannelTypeCodex {
		adaptor = &codex.Adaptor{}
		info.ApiKey = `{"access_token":"codex-token","account_id":"account-test"}`
	}
	adaptor.Init(info)
	return c, info, adaptor
}

func TestUpstreamWebSocketSettingIndependentOfClientCapability(t *testing.T) {
	_, info, _ := bridgeTestInfo(t, "https://example.test", constant.ChannelTypeOpenAI, true)
	require.True(t, channel.UseResponsesWebSocket(info))
	info.ChannelOtherSettings.SupportsResponsesWebSocket = common.GetPointer(false)
	require.True(t, channel.UseResponsesWebSocket(info))
	require.True(t, channel.SupportsResponsesWebSocketUpstream(constant.ChannelTypeOpenAI))
	require.True(t, channel.SupportsResponsesWebSocketUpstream(constant.ChannelTypeAzure))
	require.True(t, channel.SupportsResponsesWebSocketUpstream(constant.ChannelTypeCodex))
	require.False(t, channel.SupportsResponsesWebSocketUpstream(constant.ChannelTypeAnthropic))
}

func TestResponsesWebSocketHTTPBridge(t *testing.T) {
	for _, channelType := range []int{constant.ChannelTypeOpenAI, constant.ChannelTypeAzure, constant.ChannelTypeCodex} {
		for _, stream := range []bool{false, true} {
			t.Run(common.Interface2String(channelType)+"/stream="+common.Interface2String(stream), func(t *testing.T) {
				receivedSize := make(chan int, 1)
				upgrader := websocket.Upgrader{}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					assert.Equal(t, "GET", r.Method)
					assert.Equal(t, "custom", r.Header.Get("X-Upstream-Test"))
					switch channelType {
					case constant.ChannelTypeAzure:
						assert.Equal(t, "/openai/v1/responses", r.URL.Path)
						assert.Equal(t, "preview", r.URL.Query().Get("api-version"))
						assert.Equal(t, "upstream-key", r.Header.Get("api-key"))
					case constant.ChannelTypeCodex:
						assert.Equal(t, "/backend-api/codex/responses", r.URL.Path)
						assert.Equal(t, "Bearer codex-token", r.Header.Get("Authorization"))
						assert.Equal(t, "account-test", r.Header.Get("chatgpt-account-id"))
					default:
						assert.Equal(t, "/v1/responses", r.URL.Path)
						assert.Equal(t, "Bearer upstream-key", r.Header.Get("Authorization"))
					}
					conn, err := upgrader.Upgrade(w, r, nil)
					if !assert.NoError(t, err) {
						return
					}
					defer conn.Close()
					_, payload, err := conn.ReadMessage()
					if !assert.NoError(t, err) {
						return
					}
					assert.Equal(t, "response.create", gjson.GetBytes(payload, "type").String())
					receivedSize <- len(payload)
					assert.False(t, gjson.GetBytes(payload, "stream").Exists())
					assert.False(t, gjson.GetBytes(payload, "background").Exists())
					assert.False(t, gjson.GetBytes(payload, "stream_options").Exists())
					assert.Equal(t, "0", gjson.GetBytes(payload, "temperature").Raw)
					assert.Equal(t, "false", gjson.GetBytes(payload, "store").Raw)
					assert.Equal(t, "false", gjson.GetBytes(payload, "parallel_tool_calls").Raw)
					assert.Equal(t, "9007199254740993", gjson.GetBytes(payload, "custom.id").Raw)
					assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte("{\n\"type\":\"response.created\",\n\"response\":{\"id\":\"resp_test\"}\n}")))
					assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.output_text.delta","delta":"hello"}`)))
					terminal := strings.Replace(completedResponse, `"type":`, `"sub2api":{"account_id":7,"seven_day_window_id":"final"},"type":`, 1)
					if stream {
						terminal = strings.Replace(terminal, "response.completed", "response.done", 1)
					}
					assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(terminal)))
					// The bridge must terminate on the terminal event, not wait for EOF.
					_, _, _ = conn.ReadMessage()
				}))
				defer server.Close()
				c, info, adaptor := bridgeTestInfo(t, server.URL, channelType, stream)
				upstream, err := adaptor.DoRequest(c, info, strings.NewReader(`{"model":"gpt-test","input":"hi","stream":true,"stream_options":{},"background":false,"temperature":0,"store":false,"parallel_tool_calls":false,"custom":{"id":9007199254740993}}`))
				require.NoError(t, err)
				resp := upstream.(*http.Response)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				usage, apiErr := adaptor.DoResponse(c, resp, info)
				require.Nil(t, apiErr)
				require.Equal(t, 11, usage.(*dto.Usage).TotalTokens)
				accountID, windowID := info.UpstreamWindow()
				require.EqualValues(t, 7, accountID)
				require.Equal(t, "final", windowID)
				require.Equal(t, 3, usage.(*dto.Usage).PromptTokensDetails.CachedTokens)
				require.Equal(t, types.RelayTransportHTTP, info.Transport)
				require.Equal(t, types.RelayTransportWebSocket, info.UpstreamTransport)
				require.Equal(t, server.URL, info.ChannelBaseUrl)
				bodyInfo := common.GetRequestBodyInfo(c, constant.ContextKeyUpstreamRequestBodyInfo)
				require.NotNil(t, bodyInfo)
				require.EqualValues(t, <-receivedSize, *bodyInfo.Size)
				require.Equal(t, "identity", bodyInfo.Encoding)
			})
		}
	}
}

func TestResponsesWebSocketHTTPBridgeRestoresOutput(t *testing.T) {
	const reasoning = `{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"sealed"}`
	const message = `{"type":"message","id":"msg_1","role":"assistant","phase":"final_answer","content":[{"type":"output_text","text":"hello"}]}`
	const call = `{"type":"function_call","call_id":"call_1","name":"lookup","arguments":{"id":9007199254740993,"limit":0}}`
	const image = `{"type":"image_generation_call","quality":"high","size":"1024x1024","result":"aW1hZ2U="}`
	const restored = "[" + reasoning + "," + message + "," + call + "," + image + "]"
	const original = `[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"authoritative"}]}]`
	for _, tc := range []struct {
		name, terminal, output, want string
		stream                       bool
	}{
		{"sse", "response.completed", `"output":[],`, restored, true},
		{"json", "response.completed", `"output":[],`, restored, false},
		{"alias", "response.done", `"output":null,`, restored, true},
		{"missing", "response.completed", "", restored, false},
		{"incomplete", "response.incomplete", `"output":[],`, restored, true},
		{"preserve", "response.completed", `"output":` + original + ",", original, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := []string{
				`{"type":"response.created","response":{"id":"resp_1","output":[]}}`,
				`{"type":"response.output_item.done","output_index":2,"item":` + call + `}`,
				`{"type":"response.output_item.done","output_index":0,"item":` + reasoning + `}`,
				`{"type":"response.output_text.delta","output_index":1,"delta":"hello"}`,
				`{"type":"response.output_item.done","output_index":1,"item":` + message + `}`,
				`{"type":"response.output_item.done","output_index":2,"item":` + call + `}`,
				`{"type":"response.output_item.done","output_index":3,"item":` + image + `}`,
				`{"type":"` + tc.terminal + `","sub2api":{"account_id":7},"response":{"id":"resp_1",` + tc.output + `"extra":9007199254740993,"usage":{"input_tokens":9,"output_tokens":2,"total_tokens":11}}}`,
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
				if !assert.NoError(t, err) {
					return
				}
				defer conn.Close()
				if _, _, err := conn.ReadMessage(); !assert.NoError(t, err) {
					return
				}
				for _, frame := range frames {
					if !assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(frame))) {
						return
					}
				}
			}))
			defer server.Close()
			ctx, info, adaptor := bridgeTestInfo(t, server.URL, constant.ChannelTypeOpenAI, tc.stream)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = ctx.Request
			upstream, err := adaptor.DoRequest(c, info, strings.NewReader(start))
			require.NoError(t, err)
			usage, apiErr := adaptor.DoResponse(c, upstream.(*http.Response), info)
			require.Nil(t, apiErr)
			require.Equal(t, 11, usage.(*dto.Usage).TotalTokens)
			body := recorder.Body.String()
			require.NotContains(t, body, `"sub2api"`)
			if tc.stream {
				var events []string
				for _, line := range strings.Split(body, "\n") {
					if data, ok := strings.CutPrefix(line, "data: "); ok {
						events = append(events, data)
					}
				}
				require.Len(t, events, len(frames))
				require.Equal(t, frames[:len(frames)-1], events[:len(events)-1])
				last := events[len(events)-1]
				require.Equal(t, strings.Replace(tc.terminal, "response.done", "response.completed", 1), gjson.Get(last, "type").Str)
				body = gjson.Get(last, "response").Raw
			}
			require.Equal(t, "9007199254740993", gjson.Get(body, "extra").Raw)
			require.Equal(t, tc.want, gjson.Get(body, "output").Raw)
			require.Equal(t, tc.want == restored, c.GetBool("image_generation_call"))
		})
	}
}

func TestResponsesWebSocketHTTPBridgeLeavesOtherRequestsOnHTTP(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	for _, scenario := range []string{"disabled", "compact", "unsupported-channel"} {
		t.Run(scenario, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodPost, r.Method)
				assert.False(t, websocket.IsWebSocketUpgrade(r))
				w.Header().Set("X-Sub2API-Account-ID", "17")
				w.Header().Set("X-Sub2API-7d-Window-ID", "http-week")
				_, _ = w.Write([]byte(`{"id":"http-response"}`))
			}))
			defer server.Close()
			c, info, adaptor := bridgeTestInfo(t, server.URL, constant.ChannelTypeOpenAI, false)
			switch scenario {
			case "disabled":
				info.ChannelOtherSettings.UseResponsesWebSocket = false
			case "compact":
				info.RelayMode = relayconstant.RelayModeResponsesCompact
				info.RequestURLPath += "/compact"
			case "unsupported-channel":
				info.ChannelType = constant.ChannelTypeOpenRouter
			}
			upstream, err := adaptor.DoRequest(c, info, strings.NewReader(`{"model":"gpt-test"}`))
			require.NoError(t, err)
			resp := upstream.(*http.Response)
			defer resp.Body.Close()
			require.Equal(t, http.StatusOK, resp.StatusCode)
			require.Empty(t, resp.Header.Get("X-Sub2API-7d-Window-ID"))
			accountID, windowID := info.UpstreamWindow()
			require.EqualValues(t, 17, accountID)
			require.Equal(t, "http-week", windowID)
		})
	}
}

func TestResponsesWebSocketHTTPBridgeErrors(t *testing.T) {
	for _, scenario := range []string{"handshake", "first-error", "later-error", "failed", "disconnect", "binary", "invalid-json", "missing-response", "incomplete", "cancelled", "canceled"} {
		t.Run(scenario, func(t *testing.T) {
			upgrader := websocket.Upgrader{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if scenario == "handshake" {
					w.Header().Set("Retry-After", "3")
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte(`{"error":{"type":"rate_limit_error","message":"busy"}}`))
					return
				}
				conn, err := upgrader.Upgrade(w, r, nil)
				if !assert.NoError(t, err) {
					return
				}
				defer conn.Close()
				if _, _, err = conn.ReadMessage(); !assert.NoError(t, err) {
					return
				}
				if scenario != "first-error" {
					_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.created"}`))
				}
				switch scenario {
				case "cancelled", "canceled":
					_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.`+scenario+`"}`))
				case "first-error", "later-error":
					_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"error","status":429,"error":{"code":"rate_limit_exceeded","message":"busy"}}`))
				case "failed":
					_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.failed","response":{"error":{"code":"server_error","message":"failed"}}}`))
				case "binary":
					_ = conn.WriteMessage(websocket.BinaryMessage, []byte(`{}`))
				case "invalid-json":
					_ = conn.WriteMessage(websocket.TextMessage, []byte(`not-json`))
				case "missing-response":
					_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.completed"}`))
				case "incomplete":
					_ = conn.WriteMessage(websocket.TextMessage, []byte(strings.ReplaceAll(completedResponse, "completed", "incomplete")))
				}
			}))
			defer server.Close()
			c, info, adaptor := bridgeTestInfo(t, server.URL, constant.ChannelTypeOpenAI, true)
			upstream, err := adaptor.DoRequest(c, info, strings.NewReader(`{"model":"gpt-test"}`))
			require.NoError(t, err)
			resp := upstream.(*http.Response)
			defer resp.Body.Close()
			if scenario == "handshake" || scenario == "first-error" {
				require.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
				if scenario == "handshake" {
					require.Equal(t, "3", resp.Header.Get("Retry-After"))
				}
				return
			}
			usage, apiErr := adaptor.DoResponse(c, resp, info)
			if scenario == "incomplete" {
				require.Nil(t, apiErr)
				require.Equal(t, 11, usage.(*dto.Usage).TotalTokens)
			} else {
				require.NotNil(t, apiErr)
				require.True(t, types.IsSkipRetryError(apiErr), "must not replay a partially sent stream")
			}
		})
	}
}

func TestResponsesWebSocketHTTPBridgeCancellation(t *testing.T) {
	for _, action := range []string{"cancel-before-first", "cancel-body", "close-body"} {
		t.Run(action, func(t *testing.T) {
			ready := make(chan struct{})
			disconnected := make(chan struct{})
			upgrader := websocket.Upgrader{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := upgrader.Upgrade(w, r, nil)
				if !assert.NoError(t, err) {
					return
				}
				defer conn.Close()
				defer close(disconnected)
				if _, _, err = conn.ReadMessage(); !assert.NoError(t, err) {
					return
				}
				if action != "cancel-before-first" {
					_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.created"}`))
				}
				close(ready)
				_, _, _ = conn.ReadMessage()
			}))
			defer server.Close()
			c, info, adaptor := bridgeTestInfo(t, server.URL, constant.ChannelTypeOpenAI, true)
			ctx, cancel := context.WithCancel(c.Request.Context())
			defer cancel()
			c.Request = c.Request.WithContext(ctx)
			done := make(chan error, 1)
			if action == "cancel-before-first" {
				go func() { _, err := adaptor.DoRequest(c, info, strings.NewReader(`{}`)); done <- err }()
				<-ready
				cancel()
			} else {
				upstream, err := adaptor.DoRequest(c, info, strings.NewReader(`{}`))
				require.NoError(t, err)
				body := upstream.(*http.Response).Body
				defer body.Close()
				go func() { _, err := io.ReadAll(body); done <- err }()
				if action == "close-body" {
					_ = body.Close()
				} else {
					cancel()
				}
			}
			select {
			case err := <-done:
				require.Error(t, err)
			case <-time.After(2 * time.Second):
				t.Fatal("read was not interrupted")
			}
			select {
			case <-disconnected:
			case <-time.After(2 * time.Second):
				t.Fatal("upstream connection leaked")
			}
		})
	}
}

func TestResponsesWebSocketHTTPBridgeRejectsBackground(t *testing.T) {
	c, info, adaptor := bridgeTestInfo(t, "http://unused.invalid", constant.ChannelTypeOpenAI, true)
	upstream, err := adaptor.DoRequest(c, info, strings.NewReader(`{"background":true}`))
	require.NoError(t, err)
	resp := upstream.(*http.Response)
	defer resp.Body.Close()
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestManagedCodexBridgeMeteredFailure(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		if _, _, err = conn.ReadMessage(); err != nil {
			t.Error(err)
			return
		}
		for _, frame := range []string{
			`{"type":"response.in_progress","usage":{"input_tokens":25,"output_tokens":5}}`,
			`{"type":"response.failed","response":{"error":{"message":"failed","code":"server_error"}}}`,
		} {
			if err = conn.WriteMessage(websocket.TextMessage, []byte(frame)); err != nil {
				t.Error(err)
				return
			}
		}
	}))
	defer up.Close()
	for _, stream := range []bool{true, false} {
		c, info, a := bridgeTestInfo(t, up.URL, constant.ChannelTypeCodex, stream)
		info.OpenAIAccountID = 7
		resp, err := channel.DoApiRequest(a, c, info, strings.NewReader(`{"model":"gpt-test","input":"hi"}`))
		require.NoError(t, err)
		if stream {
			_, apiErr := a.DoResponse(c, resp, info)
			require.NotNil(t, apiErr)
		} else {
			require.Equal(t, 502, resp.StatusCode)
			resp.Body.Close()
		}
		require.NotNil(t, info.CodexInterruptedUsage)
		require.Equal(t, 30, info.CodexInterruptedUsage.TotalTokens)
	}
}
