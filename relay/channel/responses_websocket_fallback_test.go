package channel_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestResponsesWebSocketForbiddenFallback(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	store := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: store.Addr()})
	oldClient, oldEnabled := common.RDB, common.RedisEnabled
	common.RDB, common.RedisEnabled = client, true
	t.Cleanup(func() {
		common.RDB, common.RedisEnabled = oldClient, oldEnabled
		_ = client.Close()
	})
	for _, kind := range []int{constant.ChannelTypeOpenAI, constant.ChannelTypeAzure, constant.ChannelTypeCodex} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			var gets, posts atomic.Int32
			var session atomic.Value
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "custom", r.Header.Get("X-Upstream-Test"))
				if websocket.IsWebSocketUpgrade(r) {
					if gets.Add(1) <= 2 {
						session.Store(r.Header.Get("Session_id"))
						w.WriteHeader(http.StatusForbidden)
						return
					}
					conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
					if !assert.NoError(t, err) {
						return
					}
					defer conn.Close()
					_, _, err = conn.ReadMessage()
					assert.NoError(t, err)
					assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(completedResponse)))
					return
				}
				posts.Add(1)
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "text/event-stream", r.Header.Get("Accept"))
				assert.Empty(t, r.Header.Get("OpenAI-Beta"))
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				fields := gjson.ParseBytes(body)
				assert.Equal(t, "true", fields.Get("stream").Raw)
				assert.False(t, fields.Get("type").Exists())
				assert.Equal(t, "false", fields.Get("parallel_tool_calls").Raw)
				assert.Equal(t, "9007199254740993", fields.Get("custom.id").Raw)
				if kind == constant.ChannelTypeCodex {
					assert.Equal(t, "Bearer codex-token", r.Header.Get("Authorization"))
					assert.Equal(t, "account-test", r.Header.Get("Chatgpt-Account-Id"))
					assert.Equal(t, "hi", fields.Get("input.0.content").Str)
					assert.NotEmpty(t, session.Load())
					assert.Equal(t, session.Load(), fields.Get("prompt_cache_key").Str)
					assert.Equal(t, "false", fields.Get("store").Raw)
				} else {
					assert.Equal(t, "0", fields.Get("temperature").Raw)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: "+completedResponse+"\n\n")
			}))
			defer server.Close()

			request := func(stream, started, ws bool) {
				t.Helper()
				c, info, a := bridgeTestInfo(t, server.URL, kind, stream)
				info.ChannelId = 10000 + kind
				info.ChannelSetting.RequestBodyCompression = "none"
				if kind == constant.ChannelTypeCodex {
					info.OpenAIAccountID = 9
				}
				c.Request.Header.Set("Accept", "application/json")
				result, err := a.DoRequest(c, info, strings.NewReader(`{"model":"gpt-test","input":"hi","temperature":0,"parallel_tool_calls":false,"prompt_cache_key":"session","custom":{"id":9007199254740993}}`))
				require.NoError(t, err)
				resp := result.(*http.Response)
				require.Equal(t, http.StatusOK, resp.StatusCode)
				require.Equal(t, stream, strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream"))
				usage, apiErr := a.DoResponse(c, resp, info)
				require.Nil(t, apiErr)
				require.Equal(t, 11, usage.(*dto.Usage).TotalTokens)
				require.True(t, info.ChannelOtherSettings.UseResponsesWebSocket)
				require.Equal(t, ws, info.UpstreamTransport == types.RelayTransportWebSocket)
				other := map[string]any{}
				service.AppendRelayTransportInfo(info, other)
				if started {
					require.Equal(t, true, other["ws_sse_fallback_started"])
				} else {
					require.NotContains(t, other, "ws_sse_fallback_started")
				}
				require.NotContains(t, other, "status_code")
			}

			request(false, true, false)
			store.FastForward(299 * time.Second)
			request(true, false, false)
			require.False(t, service.StartResponsesSSEFallback(t.Context(), 10000+kind))
			require.False(t, service.ResponsesSSEFallbackActive(t.Context(), 20000+kind))
			require.EqualValues(t, 1, gets.Load())
			store.FastForward(time.Second)
			request(true, true, false)
			store.FastForward(5 * time.Minute)
			request(false, false, true)
			require.EqualValues(t, 3, gets.Load())
			require.EqualValues(t, 3, posts.Load())
		})
	}
}

func TestResponsesWebSocketForbiddenAfterWriteDoesNotFallback(t *testing.T) {
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if !assert.NoError(t, err) {
			return
		}
		defer conn.Close()
		_, _, err = conn.ReadMessage()
		assert.NoError(t, err)
		assert.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"error","status":403,"error":{"code":"permission_denied","message":"denied"}}`)))
	}))
	defer server.Close()
	c, info, a := bridgeTestInfo(t, server.URL, constant.ChannelTypeOpenAI, true)
	info.ChannelId = 23001
	result, err := a.DoRequest(c, info, strings.NewReader(`{"model":"gpt-test","input":"hi"}`))
	require.NoError(t, err)
	resp := result.(*http.Response)
	defer resp.Body.Close()
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	require.Zero(t, posts.Load())
	require.False(t, service.ResponsesSSEFallbackActive(t.Context(), info.ChannelId))
}
