package relay

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestManagedCodexNativeHandshake(t *testing.T) {
	t.Setenv("CODEX_CLIENT_VERSION", "0.180.0")
	original := websocket.DefaultDialer
	testDialer := *original
	testDialer.Proxy = func(*http.Request) (*url.URL, error) {
		t.Error("managed WS must not use the environment proxy")
		return nil, nil
	}
	websocket.DefaultDialer = &testDialer
	t.Cleanup(func() { websocket.DefaultDialer = original })
	accepted := make(chan http.Header, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{EnableCompression: true}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		accepted <- r.Header.Clone()
	}))
	defer server.Close()
	c, info := newResponsesWebSocketTestContext(t)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
	common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, 55)
	common.SetContextKey(c, constant.ContextKeyChannelKey, `{"access_token":"local","account_id":"test"}`)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{RequestBodyCompression: "none"})
	c.Request.Header.Set("User-Agent", "codex_cli_rs/0.180.0 (Mac OS 15.5; arm64) example")
	c.Request.Header.Set("Session-Id", "root")
	c.Request.Header.Set("Thread-Id", "root")
	c.Request.Header.Set("X-Client-Request-Id", "root")
	c.Request.Header.Set("X-Codex-Installation-Id", "installation")
	c.Request.Header.Set("X-Codex-Routing-Hint", "model=old;tier=priority")
	raw := []byte(`{"type":"response.create","model":"gpt-4o","input":"hi","generate":false,"service_tier":"priority","client_metadata":{"installation_id":"installation","session_id":"root"}}`)
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
	require.NoError(t, err)
	first, apiErr := DialResponsesWebSocketUpstream(c, info, event, raw)
	require.Nil(t, apiErr)
	require.NotNil(t, info.TargetWs)
	defer info.TargetWs.Close()
	h := <-accepted
	require.Contains(t, h.Get("Sec-WebSocket-Extensions"), "permessage-deflate")
	require.True(t, info.ResponsesWebSocketDeflate)
	require.Contains(t, h.Get("User-Agent"), "(Mac OS ")
	require.NotContains(t, h.Get("User-Agent"), "example")
	require.Equal(t, "codex_cli_rs", h.Get("Originator"))
	require.Equal(t, "0.180.0", h.Get("Version"))
	require.Equal(t, "model=gpt-4o", h.Get("X-Codex-Routing-Hint"))
	require.Equal(t, "remote_compaction_v2", h.Get("X-Codex-Beta-Features"))
	require.Equal(t, "responses_websockets=2026-02-06", h.Get("OpenAI-Beta"))
	require.NotEmpty(t, h.Get("X-Client-Request-Id"))
	require.Equal(t, h.Get("Thread-Id"), h.Get("X-Client-Request-Id"))
	require.Equal(t, gjson.GetBytes(first.payload, "client_metadata.session_id").Str, h.Get("session_id"))
	require.Equal(t, gjson.GetBytes(first.payload, "client_metadata.installation_id").Str, h.Get("X-Codex-Installation-Id"))

	common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{
		RequestBodyCompression: "zstd", WebSocketPerMessageDeflate: common.GetPointer(false),
	})
	_, apiErr = DialResponsesWebSocketUpstream(c, info, event, raw)
	require.Nil(t, apiErr)
	defer info.TargetWs.Close()
	require.Empty(t, (<-accepted).Get("Sec-WebSocket-Extensions"))
	require.False(t, info.ResponsesWebSocketDeflate)
}

func TestNativeResponsesWebSocketImageCDN(t *testing.T) {
	t.Setenv("RELAY_IMAGE_CDN_URL", "https://img.test")
	t.Setenv("RELAY_IMAGE_BASE_URL", "https://origin.test")
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64<<10)...)
	cache, err := service.NewRelayImageCache(t.TempDir(), int64(len(png)), time.Minute)
	require.NoError(t, err)
	old := service.RelayAssets
	service.RelayAssets = cache
	t.Cleanup(func() { service.RelayAssets = old; cache.Close() })

	accepted := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{EnableCompression: true}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		accepted <- conn
	}))
	defer server.Close()
	c, info := newResponsesWebSocketTestContext(t)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
	// The test context has already created the connection's RelayInfo.
	info.UserId = 7
	common.SetContextKey(c, constant.ContextKeyUserId, info.UserId)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{
		RequestBodyCompression: "none", ResponsesImageURLs: true,
	})
	image := `[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + base64.StdEncoding.EncodeToString(png) + `"}]}]`
	raw := []byte(`{"type":"response.create","model":"gpt-4o","temperature":0,"input":` + image + `}`)
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
	require.NoError(t, err)
	first, apiErr := DialResponsesWebSocketUpstream(c, info, event, raw)
	require.Nil(t, apiErr)
	defer info.TargetWs.Close()
	provider := <-accepted
	defer provider.Close()
	require.True(t, info.ResponsesWebSocketDeflate)
	s := &responsesWebSocketSession{c: c, connectionInfo: info, upstream: info.TargetWs, round: first.round}
	require.Nil(t, s.writeCreate(first.payload))
	payload := readSteeringFrame(t, provider)
	const path = "input.0.content.0.image_url"
	url := gjson.Get(payload, path).Str
	require.True(t, strings.HasPrefix(url, "https://img.test/relay-images/"))
	require.Equal(t, "0", gjson.Get(payload, "temperature").Raw)
	require.Equal(t, image, string(event.Input))
	wire := common.GetRequestBodyInfo(c, constant.ContextKeyUpstreamRequestBodyInfo)
	require.Equal(t, 1, wire.WSImageURLs)
	require.False(t, wire.WSDeflate)
	require.EqualValues(t, len(payload), *wire.Size)
	s.roundImages.release()

	s.steering = responsesWebSocketSteering{request: event, responseID: "resp_1"}
	require.Nil(t, s.handleSteer([]byte(`{"type":"response.steer","previous_response_id":"resp_1","input":`+image+`}`)))
	require.Equal(t, url, gjson.Get(readSteeringFrame(t, provider), path).Str)
	require.Equal(t, image, string(s.steering.pending[0].Input))
	_, _, ok := cache.Put(8, "image/png", ".png", png, "https://origin.test")
	require.False(t, ok)
	var failed dto.OpenAIResponsesWebSocketServerEvent
	require.NoError(t, common.UnmarshalJsonStr(`{"type":"response.steer.failed","steer":{"previous_response_id":"resp_1"}}`, &failed))
	s.observeSteeringEvent(failed)
	require.Empty(t, s.steering.pending)
	_, release, ok := cache.Put(8, "image/png", ".png", png, "https://origin.test")
	require.True(t, ok)
	release()

	long := []byte(`{"type":"response.create","input":"` + strings.Repeat("x", 40<<10) + `"}`)
	require.Nil(t, s.writeCreate(long))
	require.Equal(t, string(long), readSteeringFrame(t, provider))
	require.True(t, common.GetRequestBodyInfo(c, constant.ContextKeyUpstreamRequestBodyInfo).WSDeflate)
	s.roundImages.release()
}

func TestResponsesWebSocketHandshakeSeparatesParallelThreads(t *testing.T) {
	// A side question shares the prompt prefix, not the execution identity.
	// Keep the main connection open while the second one is established.
	type handshake struct {
		headers http.Header
		conn    *websocket.Conn
	}
	accepted := make(chan handshake, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		accepted <- handshake{r.Header.Clone(), conn}
	}))
	t.Cleanup(server.Close)
	const raw = `{"type":"response.create","model":"gpt-4o","input":"hello","prompt_cache_key":"shared-prefix","generate":false,"temperature":0}`
	for _, thread := range []string{"main", "side", ""} {
		c, info := newResponsesWebSocketTestContext(t)
		client, downstream := responsesWebSocketPair(t)
		info.ClientWs = downstream
		c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", strings.NewReader(raw))
		h := c.Request.Header
		h.Set("Content-Type", "application/json")
		h.Set("Session-Id", "shared-session")
		h.Set("Session_id", "legacy-session")
		if thread != "" {
			h.Set("Thread-Id", thread)
			h.Set("X-Codex-Window-Id", thread+":1")
			h.Set("X-Codex-Turn-Metadata", `{"thread_id":"`+thread+`"}`)
		}
		h.Set("Originator", "client-origin")
		h.Set("Authorization", "Bearer client-token")
		h.Set("Cookie", "not-forwarded")
		h.Set("X-Unlisted", "not-forwarded")
		h.Set("Sec-WebSocket-Key", "client-key")
		h.Set("User-Agent", "omp/19.6.0")
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
		common.SetContextKey(c, constant.ContextKeyChannelHeaderOverride, map[string]any{"Originator": "configured-origin"})
		service.EnsureChannelAffinitySessionKey(c, "gpt-4o", "default")
		merged, applied := service.ApplyChannelAffinityOverrideTemplate(c, map[string]any{
			"operations": []any{
				map[string]any{"mode": "append", "path": "input", "value": "!"},
				map[string]any{"mode": "set_header", "path": "X-Conditional", "value": "matched", "conditions": []any{
					map[string]any{"path": "input", "mode": "full", "value": "hello!"},
				}},
			},
		})
		require.True(t, applied)
		common.SetContextKey(c, constant.ContextKeyChannelParamOverride, merged)
		common.CleanupBodyStorage(c)
		c.Request.Body = http.NoBody
		event, err := dto.ParseOpenAIResponsesWebSocketEvent([]byte(raw))
		require.NoError(t, err)
		first, apiErr := DialResponsesWebSocketUpstream(c, info, event, []byte(raw))
		require.Nil(t, apiErr)
		peer := <-accepted
		done := make(chan error, 1)
		go func() { done <- RunResponsesWebSocket(c, info, first) }()
		t.Cleanup(func() {
			_ = client.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
			_ = peer.conn.Close()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("relay did not exit")
			}
		})
		for _, name := range []string{"Session-Id", "Session_id", "Thread-Id", "X-Codex-Window-Id", "X-Codex-Turn-Metadata", "User-Agent"} {
			require.Equal(t, h.Get(name), peer.headers.Get(name), name)
		}
		require.Equal(t, "configured-origin", peer.headers.Get("Originator"))
		require.Equal(t, "matched", peer.headers.Get("X-Conditional"))
		require.Equal(t, "Bearer upstream-key", peer.headers.Get("Authorization"))
		require.NotEqual(t, "client-key", peer.headers.Get("Sec-WebSocket-Key"))
		require.Empty(t, peer.headers.Get("Cookie"))
		require.Empty(t, peer.headers.Get("X-Unlisted"))
		body := readSteeringFrame(t, peer.conn)
		require.Equal(t, "shared-prefix", gjson.Get(body, "prompt_cache_key").String())
		require.Equal(t, "hello!", gjson.Get(body, "input").String())
		require.Equal(t, "false", gjson.Get(body, "generate").Raw)
		require.Equal(t, "0", gjson.Get(body, "temperature").Raw)
	}
}

func TestResponsesWebSocketHandshakeRetryRebuildsHeaders(t *testing.T) {
	attempts := make(chan http.Header, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts <- r.Header.Clone()
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	c, info := newResponsesWebSocketTestContext(t)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]any{"operations": []any{
		map[string]any{"mode": "set_header", "path": "X-First", "value": "first-channel"},
	}})
	raw := []byte(`{"type":"response.create","model":"gpt-4o","input":[]}`)
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
	require.NoError(t, err)
	_, dialErr := DialResponsesWebSocketUpstream(c, info, event, raw)
	require.NotNil(t, dialErr)
	require.Equal(t, types.ErrorCodeChannelResponsesWebSocketDialFailed, dialErr.GetErrorCode())
	require.Len(t, attempts, 1)
	require.Equal(t, "first-channel", (<-attempts).Get("X-First"))
	info.RetryIndex, info.LastError = 1, dialErr
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]any{})
	common.SetContextKey(c, constant.ContextKeyChannelHeaderOverride, map[string]any{"X-Second": "second-channel"})
	common.SetContextKey(c, constant.ContextKeyChannelKey, "second-key")
	_, dialErr = DialResponsesWebSocketUpstream(c, info, event, raw)
	require.NotNil(t, dialErr)
	require.Equal(t, types.ErrorCodeChannelResponsesWebSocketDialFailed, dialErr.GetErrorCode())
	require.Len(t, attempts, 1)
	headers := <-attempts
	require.Empty(t, headers.Get("X-First"))
	require.Equal(t, "second-channel", headers.Get("X-Second"))
	require.Equal(t, "Bearer second-key", headers.Get("Authorization"))
	require.Nil(t, info.Billing)

	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]any{"operations": []any{
		map[string]any{"mode": "return_error", "value": "blocked before handshake"},
	}})
	_, apiErr := DialResponsesWebSocketUpstream(c, info, event, raw)
	require.NotNil(t, apiErr)
	require.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
	require.Contains(t, apiErr.Error(), "blocked before handshake")
	require.Empty(t, attempts)
}
