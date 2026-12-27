package relay

import (
	"fmt"
	"github.com/QuantumNous/new-api/pkg/money"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestResponsesWebSocketHandshakeFailures(t *testing.T) {
	for _, status := range []int{200, 204, 400, 404, 405, 426, 501} {
		require.True(t, unsupportedResponsesWebSocketHandshake(status), "status %d", status)
	}
	for _, status := range []int{0, 101, 401, 403, 429, 500, 502, 503} {
		require.False(t, unsupportedResponsesWebSocketHandshake(status), "status %d", status)
	}
}

func TestResponsesWebSocketSSE(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	for _, status := range []int{http.StatusMethodNotAllowed, http.StatusForbidden, 0} {
		t.Run(fmt.Sprintf("handshake=%d", status), func(t *testing.T) {
			auto := status != 0
			s, client, _, db := newSteeringTestSession(t)
			var gets, posts atomic.Int32
			release := make(chan struct{})
			disconnected := make(chan struct{})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					gets.Add(1)
					w.WriteHeader(status)
					return
				}
				n := posts.Add(1)
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "/v1/responses", r.URL.Path)
				assert.Equal(t, "text/event-stream", r.Header.Get("Accept"))
				assert.Equal(t, "Bearer upstream-key", r.Header.Get("Authorization"))
				assert.Equal(t, "test", r.Header.Get("X-Test"))
				assert.Empty(t, r.Header.Get("Upgrade"))
				assert.Empty(t, r.Header.Get("Sec-Websocket-Key"))
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				obj := gjson.ParseBytes(body)
				assert.Equal(t, "upstream-model", obj.Get("model").Str)
				assert.True(t, obj.Get("stream").Bool(), string(body))
				for _, k := range []string{"type", "generate", "stream_id", "client_event_id", "background"} {
					assert.False(t, obj.Get(k).Exists(), k)
				}
				if n == 1 {
					assert.Equal(t, "0", obj.Get("temperature").Raw)
					assert.Equal(t, "false", obj.Get("parallel_tool_calls").Raw)
					assert.Equal(t, "9007199254740993", obj.Get("future_field").Raw)
					if !auto {
						assert.False(t, obj.Get("previous_response_id").Exists())
						assert.Equal(t, "prefix", obj.Get("input.0.content").Str)
						assert.Equal(t, "hello", obj.Get("input.1.content").Str)
					}
				}
				if n == 2 {
					assert.Equal(t, "resp_1", obj.Get("previous_response_id").Str)
					w.WriteHeader(http.StatusTooManyRequests)
					fmt.Fprint(w, `{"error":{"code":"rate_limit_exceeded","message":"wait","type":"rate_limit"}}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, ": ping\n\nevent: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_%d\"}}\n\n", n)
				w.(http.Flusher).Flush()
				switch n {
				case 1:
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				case 3:
					fmt.Fprint(w, "data: {\"type\":\"response.failed\",\"response\":{\"id\":\"resp_3\",\"error\":{\"message\":\"test failure\"}}}\n\n")
					return
				case 4:
					fmt.Fprint(w, "data: {\"type\":\"response.cancelled\",\"response\":{\"id\":\"resp_4\"}}\n\n")
					return
				case 6:
					fmt.Fprint(w, "data: [DONE]\n\n")
					return
				case 7:
					<-r.Context().Done()
					close(disconnected)
					return
				}
				fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n")
				fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"sub2api\":{\"account_id\":3},\"response\":{\"id\":\"resp_%d\",\"usage\":{\"input_tokens\":7,\"output_tokens\":2,\"total_tokens\":9}}}\n\ndata: [DONE]\n\n", n)
			}))
			t.Cleanup(upstream.Close)
			c, info := s.c, s.connectionInfo
			if status == http.StatusForbidden {
				// Isolate this process-local cooldown from other tests.
				common.SetContextKey(c, constant.ContextKeyChannelId, int(time.Now().UnixNano()))
			}
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{RequestBodyCompression: "none"})
			common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]any{"operations": []any{map[string]any{"mode": "set_header", "path": "X-Test", "value": "test"}}})
			if !auto {
				common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{SupportsResponsesWebSocket: common.GetPointer(false), UseResponsesWebSocket: true})
			}
			raw := `{"type":"response.create","model":"gpt-4o","input":"hello","stream":false,"parallel_tool_calls":false,"temperature":0,"generate":true,"stream_id":"a","client_event_id":"b","future_field":9007199254740993}`
			firstRaw := raw
			if !auto {
				firstRaw = `{"type":"response.create","model":"gpt-4o","generate":false,"input":"prefix"}`
			}
			event, err := dto.ParseOpenAIResponsesWebSocketEvent([]byte(firstRaw))
			require.NoError(t, err)
			first, apiErr := DialResponsesWebSocketUpstream(c, info, event, []byte(firstRaw))
			require.Nil(t, apiErr)
			require.Equal(t, types.RelayTransportHTTP, info.UpstreamTransport)
			if status == http.StatusForbidden {
				next, connection := newResponsesWebSocketTestContext(t)
				common.SetContextKey(next, constant.ContextKeyChannelId, info.ChannelId)
				common.SetContextKey(next, constant.ContextKeyChannelBaseUrl, upstream.URL)
				again, err := DialResponsesWebSocketUpstream(next, connection, event, []byte(firstRaw))
				require.Nil(t, err)
				require.Equal(t, types.RelayTransportHTTP, connection.UpstreamTransport)
				require.False(t, again.round.ResponsesSSEFallbackStarted)
				require.EqualValues(t, 1, gets.Load())
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				_ = RunResponsesWebSocket(c, info, first)
			}()
			t.Cleanup(func() {
				_ = client.Close()
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Error("session did not close")
				}
			})
			send := func(data string) {
				t.Helper()
				require.NoError(t, client.WriteMessage(websocket.TextMessage, []byte(data)))
			}
			read := func(kind string) gjson.Result {
				t.Helper()
				event := gjson.Parse(readSteeringFrame(t, client))
				require.Equal(t, kind, event.Get("type").Str, event.Raw)
				require.False(t, event.Get("sub2api").Exists())
				return event
			}
			if !auto {
				read("response.created")
				id := read("response.completed").Get("response.id").Str
				require.NotEmpty(t, id)
				require.Zero(t, posts.Load())
				send(fmt.Sprintf(`{"previous_response_id":%q,`, id) + raw[1:])
			}
			read("response.created")
			send(`{"type":"response.create","input":"overlap"}`)
			require.EqualValues(t, 409, read("error").Get("status").Int())
			send(`{"type":"response.steer","input":"no"}`)
			require.EqualValues(t, 400, read("error").Get("status").Int())
			close(release)
			read("response.output_text.delta")
			read("response.completed")
			send(`{"type":"response.create","previous_response_id":"resp_1","input":"second"}`)
			require.EqualValues(t, 429, read("error").Get("status").Int())
			send(`{"type":"response.create","input":"third"}`)
			read("response.created")
			read("response.failed")
			send(`{"type":"response.create","input":"fourth"}`)
			read("response.created")
			read("response.cancelled")
			send(`{"type":"response.create","input":"fifth"}`)
			read("response.created")
			read("response.output_text.delta")
			read("response.completed")
			send(`{"type":"response.create","input":"truncated"}`)
			read("response.created")
			require.EqualValues(t, 502, read("error").Get("status").Int())
			send(`{"type":"response.create","input":"disconnect"}`)
			read("response.created")
			require.NoError(t, client.Close())
			select {
			case <-disconnected:
			case <-time.After(3 * time.Second):
				t.Fatal("POST was not cancelled")
			}
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("session remained open")
			}
			if auto {
				require.EqualValues(t, 1, gets.Load())
			} else {
				require.Zero(t, gets.Load())
			}
			require.EqualValues(t, 7, posts.Load())
			var logs []model.Log
			require.NoError(t, db.Order("id").Find(&logs).Error)
			require.Len(t, logs, 7)
			require.Equal(t, "user_interrupted", logs[6].Status)
			var charged money.USD
			for i, log := range logs {
				require.Equal(t, status == http.StatusForbidden && i == 0, gjson.Get(log.Other, "ws_sse_fallback_started").Exists())
				require.NotContains(t, log.Content, "403")
				require.False(t, gjson.Get(log.Other, "admin_info.retry_errors").Exists())
				if i == 0 || i == 4 {
					require.Equal(t, "completed", log.Status)
					require.Positive(t, log.Quota)
					require.Equal(t, 7, log.PromptTokens)
					require.Equal(t, 2, log.CompletionTokens)
					require.True(t, gjson.Get(log.Other, "ws").Bool())
					require.False(t, gjson.Get(log.Other, "upstream_ws").Bool())
					charged += log.Quota
				} else {
					require.Zero(t, log.Quota)
					require.NotEqual(t, "in_progress", log.Status)
				}
			}
			require.Eventually(t, func() bool {
				var user model.User
				var token model.Token
				return db.First(&user, 1).Error == nil && db.First(&token, 1).Error == nil && user.Quota == steeringTestQuota-charged && token.RemainQuota == user.Quota
			}, 3*time.Second, 10*time.Millisecond)
		})
	}
}

func TestResponsesWebSocketGeminiSSE(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	s, client, _, db := newSteeringTestSession(t)
	var posts atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "POST", r.Method)
		assert.Contains(t, r.URL.RequestURI(), ":streamGenerateContent?alt=sse")
		assert.Equal(t, "upstream-key", r.Header.Get("x-goog-api-key"))
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, "hello", gjson.GetBytes(body, "contents.0.parts.0.text").Str)
		if posts.Add(1) == 2 {
			assert.Equal(t, "model", gjson.GetBytes(body, "contents.1.role").Str)
			assert.Equal(t, "answer", gjson.GetBytes(body, "contents.1.parts.0.text").Str)
			assert.Equal(t, "More", gjson.GetBytes(body, "contents.2.parts.0.text").Str)
		}
		assert.False(t, gjson.GetBytes(body, "previous_response_id").Exists())
		assert.False(t, gjson.GetBytes(body, "type").Exists())
		assert.False(t, gjson.GetBytes(body, "stream").Exists())
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"candidates":[{"content":{"role":"model","parts":[{"text":"answer"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":2,"totalTokenCount":9}}`)
	}))
	defer upstream.Close()
	common.SetContextKey(s.c, constant.ContextKeyChannelType, constant.ChannelTypeGemini)
	common.SetContextKey(s.c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	raw := []byte(`{"type":"response.create","model":"gpt-4o","input":"hello"}`)
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
	require.NoError(t, err)
	first, apiErr := DialResponsesWebSocketUpstream(s.c, s.connectionInfo, event, raw)
	require.Nil(t, apiErr)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = RunResponsesWebSocket(s.c, s.connectionInfo, first)
	}()
	defer func() {
		_ = client.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("session did not finish")
		}
	}()
	var delta, parentID string
	var accepted bool
	for {
		frame := gjson.Parse(readSteeringFrame(t, client))
		switch frame.Get("type").Str {
		case "response.steer.accepted":
			require.Equal(t, parentID, frame.Get("steer.previous_response_id").Str)
			accepted = true
		case "response.output_text.delta":
			delta += frame.Get("delta").Str
		case "error", "response.failed", "response.steer.failed":
			t.Fatal(frame.Raw)
		case "response.completed":
			require.Equal(t, "answer", delta)
			if parentID == "" {
				parentID = frame.Get("response.id").Str
				require.NotEmpty(t, parentID)
				steer := fmt.Sprintf(`{"type":"response.steer","previous_response_id":%q,"input":"More"}`, parentID)
				require.NoError(t, client.WriteMessage(websocket.TextMessage, []byte(steer)))
				delta = ""
				continue
			}
			require.True(t, accepted)
			require.NotEqual(t, parentID, frame.Get("response.id").Str)
			require.EqualValues(t, 2, posts.Load())
			var log model.Log
			require.NoError(t, db.First(&log).Error)
			require.Equal(t, 7, log.PromptTokens)
			require.Equal(t, 2, log.CompletionTokens)
			return
		}
	}
}
