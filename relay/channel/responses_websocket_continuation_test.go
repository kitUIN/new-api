package channel_test

import (
	"context"
	"encoding/base64"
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
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type observedRound struct {
	socket               int32
	lite                 string
	size, items          int
	parent, last         string
	metadata, extensions string
	imageURL             string
}

type wsUpstream struct {
	url      string
	observed chan observedRound
}

func newWSUpstream(t *testing.T, mode string) *wsUpstream {
	t.Helper()
	u := &wsUpstream{observed: make(chan observedRound, 32)}
	var connections, requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := http.Header{}
		if mode == "frames" {
			header.Set("X-Responses-WebSocket-Turn-Metadata", "client_metadata")
		}
		if mode == "limit" {
			header.Set(constant.ResponsesWebSocketLimitHeader, "64")
		}
		if mode == "images" {
			header.Set(constant.ResponsesWebSocketLimitHeader, "1024")
		}
		conn, err := (&websocket.Upgrader{EnableCompression: mode == "compress"}).Upgrade(w, r, header)
		if err != nil {
			return
		}
		defer conn.Close()
		socket := connections.Add(1)
		for {
			_, payload, err := conn.ReadMessage()
			if err != nil {
				return
			}
			seq := requests.Add(1)
			root := gjson.ParseBytes(payload)
			input := root.Get("input").Array()
			obs := observedRound{socket: socket, size: len(payload), items: len(input), parent: root.Get("previous_response_id").Str}
			obs.metadata = root.Get("client_metadata.x-codex-turn-metadata").Str
			obs.lite = root.Get("client_metadata." + constant.ResponsesLiteMetadataKey).Str
			obs.extensions = r.Header.Get("Sec-WebSocket-Extensions")
			if len(input) > 0 {
				obs.last = strings.Clone(input[len(input)-1].Get("content").Str)
				if mode == "images" || mode == "reject" {
					obs.imageURL = input[0].Get("content.0.image_url").Str
				} else if mode == "tool-images" {
					obs.imageURL = input[0].Get("output.0.image_url").Str
				}
			}
			u.observed <- obs
			if seq == 2 && (mode == "reject" || mode == "late-error") {
				if mode == "late-error" {
					_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.created"}`))
				}
				_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"error","status":400,"error":{"code":"previous_response_not_found","message":"gone"}}`))
				return
			}
			if seq == 2 && mode == "disconnect" {
				return
			}
			terminal := strings.Replace(completedResponse, "resp_test", fmt.Sprintf("resp_%d", seq), 1)
			if obs.parent != "" {
				terminal = strings.Replace(terminal, `"model":`, `"previous_response_id":"`+obs.parent+`","model":`, 1)
			}
			if mode == "incomplete" {
				terminal = strings.ReplaceAll(terminal, "completed", "incomplete")
			}
			if mode == "codex" && seq == 1 {
				terminal = `{"type":"response.completed","response":{"id":"resp_1","output":[{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"sealed","status":"completed"},{"type":"function_call","status":"completed","id":"fc_1","call_id":"call_1","name":"test","arguments":"{}"}],"usage":{"input_tokens":9,"output_tokens":2,"total_tokens":11}}}`
			}
			if mode == "codex-metadata" && seq == 1 {
				terminal = `{"type":"response.completed","response":{"id":"resp_1","output":[
					{"type":"reasoning","encrypted_content":"sealed","summary":[],"metadata":{"tag":1}},
					{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}],"metadata":{"tag":1}},
					{"type":"custom_tool_call","call_id":"call_1","name":"test","input":"value","metadata":{"tag":1},"internal_chat_message_metadata_passthrough":{"tag":1}}
				],"usage":{"input_tokens":9,"output_tokens":2,"total_tokens":11}}}`
			}
			if mode == "tools" && seq == 1 {
				terminal = `{"type":"response.completed","response":{"id":"resp_1","output":[{"type":"function_call","status":"completed","id":"fc_1","call_id":"call_1","name":"test","arguments":"{}"}],"usage":{"input_tokens":9,"output_tokens":2,"total_tokens":11}}}`
			}
			_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.created"}`))
			if mode == "empty-output" && seq == 1 {
				item := gjson.Get(terminal, "response.output.0").Raw
				_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.output_item.done","output_index":0,"item":`+item+`}`))
				terminal = strings.Replace(terminal, "["+item+"]", "[]", 1)
			}
			if err = conn.WriteMessage(websocket.TextMessage, []byte(terminal)); err != nil || mode == "stale" {
				return
			}
		}
	}))
	t.Cleanup(server.Close)
	u.url = server.URL
	return u
}

func (u *wsUpstream) request(t *testing.T, input string, stream bool, configure func(*gin.Context, *relaycommon.RelayInfo)) (*http.Response, *gin.Context, *relaycommon.RelayInfo, error) {
	t.Helper()
	c, info, adaptor := bridgeTestInfo(t, u.url, constant.ChannelTypeOpenAI, stream)
	info.UserId, info.TokenId, info.ChannelId = 1, 2, 3
	// Legacy channels opt into the upstream transport without a reuse flag.
	info.ChannelOtherSettings.SupportsResponsesWebSocket = common.GetPointer(false)
	if configure != nil {
		configure(c, info)
	}
	upstream, err := adaptor.DoRequest(c, info, strings.NewReader(input))
	if err != nil {
		return nil, c, info, err
	}
	return upstream.(*http.Response), c, info, nil
}

func (u *wsUpstream) round(t *testing.T, input string, stream bool, configure func(*gin.Context, *relaycommon.RelayInfo)) observedRound {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel() // ending one HTTP request must not cancel the next lease
	resp, c, info, err := u.request(t, input, stream, func(c *gin.Context, info *relaycommon.RelayInfo) {
		c.Request = c.Request.WithContext(ctx)
		if configure != nil {
			configure(c, info)
		}
	})
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, 200, resp.StatusCode)
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, types.RelayTransportHTTP, info.Transport)
	require.Equal(t, types.RelayTransportWebSocket, info.UpstreamTransport)
	if stream {
		require.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))
		require.Contains(t, string(data), `data: {"type":"response.`)
	} else {
		require.Equal(t, "application/json", resp.Header.Get("Content-Type"))
	}
	require.Contains(t, string(data), `"total_tokens":11`)
	if !strings.Contains(input, "previous_response_id") {
		require.NotContains(t, string(data), `"previous_response_id":"resp_`)
	}
	obs := <-u.observed
	wire := common.GetRequestBodyInfo(c, constant.ContextKeyUpstreamRequestBodyInfo)
	require.EqualValues(t, obs.size, *wire.Size)
	require.Equal(t, obs.parent != "", wire.WSReused)
	require.Equal(t, obs.parent != "" && !strings.Contains(input, "previous_response_id"), wire.WSDelta)
	return obs
}

const (
	user     = `{"role":"user","content":"question"}`
	answer   = `{"role":"assistant","content":"hello"}`
	more     = `{"role":"user","content":"continue"}`
	start    = `{"model":"gpt-test","store":false,"input":[` + user + `]}`
	follow   = `{"model":"gpt-test","store":false,"input":[` + user + `,` + answer + `,` + more + `]}`
	explicit = `{"model":"gpt-test","store":false,"previous_response_id":"resp_1","input":[` + more + `]}`
)

func TestResponsesWebSocketLargeSSEContinuation(t *testing.T) {
	if testing.Short() {
		t.Skip("large image replay")
	}
	u := newWSUpstream(t, "")
	image := `{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + strings.Repeat("A", 20<<20) + `"}]}`
	first := u.round(t, strings.Replace(start, user, image, 1), true, nil)
	second := u.round(t, strings.Replace(follow, user, image, 1), true, nil)
	third := u.round(t, strings.Replace(strings.Replace(follow, user, image, 1), more, more+`,`+answer+`,`+more, 1), true, nil)
	t.Logf("upstream bytes: %d -> %d -> %d", first.size, second.size, third.size)
	require.Greater(t, first.size, 20<<20)
	for i, round := range []observedRound{second, third} {
		require.Equal(t, first.socket, round.socket)
		require.Less(t, round.size, 256)
		require.Equal(t, 1, round.items)
		require.Equal(t, fmt.Sprintf("resp_%d", i+1), round.parent)
		require.Equal(t, "continue", round.last)
	}
}

func TestResponsesWebSocketRestoredOutputContinuation(t *testing.T) {
	for _, stream := range []bool{true, false} {
		u := newWSUpstream(t, "empty-output")
		first := u.round(t, start, stream, nil)
		second := u.round(t, follow, stream, nil)
		require.Equal(t, first.socket, second.socket)
		require.Equal(t, "resp_1", second.parent)
		require.Equal(t, 1, second.items)
		require.Equal(t, "continue", second.last)
	}
}

func TestResponsesWebSocketContinuationIsolation(t *testing.T) {
	for _, tc := range []struct {
		name, mode, body string
		change           func(*gin.Context, *relaycommon.RelayInfo)
	}{
		{"history", "", strings.Replace(follow, "question", "different", 1), nil},
		{"output", "", strings.Replace(follow, "hello", "other", 1), nil},
		{"no-answer", "", strings.Replace(follow, answer+`,`, "", 1), nil},
		{"settings", "", strings.Replace(follow, `"store":false`, `"store":true`, 1), nil},
		{"token", "", follow, func(_ *gin.Context, i *relaycommon.RelayInfo) { i.TokenId++ }},
		{"user", "", follow, func(_ *gin.Context, i *relaycommon.RelayInfo) { i.UserId++ }},
		{"channel", "", follow, func(_ *gin.Context, i *relaycommon.RelayInfo) { i.ChannelId++ }},
		{"group", "", follow, func(_ *gin.Context, i *relaycommon.RelayInfo) { i.UsingGroup = "other" }},
		{"model", "", strings.Replace(follow, "gpt-test", "gpt-2", 1), nil},
		{"credential", "", follow, func(_ *gin.Context, i *relaycommon.RelayInfo) { i.ApiKey = "changed" }},
		{"headers", "", follow, func(_ *gin.Context, i *relaycommon.RelayInfo) { i.HeadersOverride["X-Upstream-Test"] = "other" }},
		{"session", "", follow, func(c *gin.Context, _ *relaycommon.RelayInfo) { c.Request.Header.Set("Session_id", "new") }},
		{"session-dash", "", follow, func(c *gin.Context, _ *relaycommon.RelayInfo) { c.Request.Header.Set("Session-Id", "new") }},
		{"thread", "", follow, func(c *gin.Context, _ *relaycommon.RelayInfo) { c.Request.Header.Set("Thread-Id", "new") }},
		{"window", "", follow, func(c *gin.Context, _ *relaycommon.RelayInfo) { c.Request.Header.Set("X-Codex-Window-Id", "new") }},
		{"disabled", "", follow, func(_ *gin.Context, i *relaycommon.RelayInfo) {
			i.ChannelOtherSettings.ReuseResponsesWebSocket = common.GetPointer(false)
		}},
		{"stale", "stale", follow, nil},
		{"incomplete", "incomplete", follow, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := newWSUpstream(t, tc.mode)
			first := u.round(t, start, false, nil)
			second := u.round(t, tc.body, false, tc.change)
			require.NotEqual(t, first.socket, second.socket)
			require.Empty(t, second.parent)
			require.Equal(t, len(gjson.Get(tc.body, "input").Array()), second.items)
		})
	}
}

func TestResponsesWebSocketExplicitAndToolContinuation(t *testing.T) {
	u := newWSUpstream(t, "")
	first := u.round(t, start, false, nil)
	second := u.round(t, explicit, false, nil)
	require.Equal(t, first.socket, second.socket)
	require.Equal(t, "resp_1", second.parent)
	u = newWSUpstream(t, "tools")
	first = u.round(t, start, true, nil)
	second = u.round(t, strings.Replace(follow, answer+`,`+more, `{"type":"function_call","call_id":"call_1","name":"test","arguments":"{}"},{"type":"function_call_output","call_id":"call_1","output":"ok"}`, 1), true, nil)
	require.Equal(t, first.socket, second.socket)
	require.Equal(t, 1, second.items)
	require.Equal(t, "resp_1", second.parent)
}

func TestResponsesWebSocketContinuationRecovery(t *testing.T) {
	for _, mode := range []string{"reject", "explicit", "late-error", "disconnect", "limit"} {
		t.Run(mode, func(t *testing.T) {
			serverMode := mode
			if mode == "explicit" {
				serverMode = "reject"
			}
			u := newWSUpstream(t, serverMode)
			if mode != "limit" {
				u.round(t, start, true, nil)
			}
			input := follow
			if mode == "explicit" {
				input = explicit
			}
			resp, c, _, err := u.request(t, input, true, nil)
			if mode == "disconnect" {
				require.Error(t, err)
				require.True(t, types.IsSkipRetryError(err.(*types.NewAPIError)))
				return
			}
			require.NoError(t, err)
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			if mode == "limit" {
				require.Equal(t, 413, resp.StatusCode)
				require.Empty(t, u.observed)
				return
			}
			require.Equal(t, "resp_1", (<-u.observed).parent)
			switch mode {
			case "reject":
				wire := common.GetRequestBodyInfo(c, constant.ContextKeyUpstreamRequestBodyInfo)
				require.Equal(t, "rejected", wire.WSMissReason)
				require.NotNil(t, wire.WSPreflightMS)
				require.NotNil(t, wire.WSDialMS)
				require.Zero(t, wire.WSInputSaved)
				require.False(t, wire.WSDelta)
				require.Contains(t, string(body), "response.completed")
				full := <-u.observed
				require.Equal(t, 3, full.items)
				require.Empty(t, full.parent)
				require.EqualValues(t, 2, full.socket)
			case "explicit":
				require.Equal(t, 400, resp.StatusCode)
			case "late-error":
				require.Contains(t, string(body), "previous_response_not_found")
			}
			require.Empty(t, u.observed)
		})
	}
}

func TestResponsesWebSocketLeaseExclusiveAndAbandonedBody(t *testing.T) {
	u := newWSUpstream(t, "")
	first := u.round(t, start, true, nil)
	// Keep the second stream open after its first frame. Another HTTP request
	// must not write into that socket or read the pending response.
	resp, _, _, err := u.request(t, follow, true, nil)
	require.NoError(t, err)
	defer resp.Body.Close()
	inFlight := <-u.observed
	require.Equal(t, first.socket, inFlight.socket)
	branch := u.round(t, follow, true, nil)
	require.NotEqual(t, first.socket, branch.socket)
	require.Empty(t, branch.parent)
	require.NoError(t, resp.Body.Close())
	after := u.round(t, follow, true, nil)
	require.NotEqual(t, first.socket, after.socket)
	require.Empty(t, after.parent)
}

func TestResponsesWebSocketCodexReplay(t *testing.T) {
	const reasoning = `{"encrypted_content":"sealed","type":"reasoning","summary":[]},`
	const call = `{"call_id":"call_1","name":"test","arguments":"{}","type":"function_call"}`
	const tool = `{"type":"function_call_output","call_id":"call_1","output":"ok"}`
	for _, tc := range []struct {
		name, replay, thread, lane string
		delta                      bool
	}{
		{"codex", reasoning, "main", "turn", true},
		{"other-thread", reasoning, "child", "turn", false},
		{"memory", reasoning, "main", "memory", false},
		{"altered-cipher", strings.Replace(reasoning, "sealed", "tampered", 1), "main", "turn", false},
		{"missing-reasoning", "", "main", "turn", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := newWSUpstream(t, "codex")
			send := func(body, thread, lane, id string) observedRound {
				meta := fmt.Sprintf(`{"thread_id":%q,"request_kind":%q,"turn_id":%q,"session_id":"shared"}`, thread, lane, id)
				body = strings.Replace(body, `"model":`, fmt.Sprintf(`"client_metadata":{"x-codex-turn-metadata":%q,"traceparent":%q},"model":`, meta, id), 1)
				resp, _, _, err := u.request(t, body, true, func(c *gin.Context, i *relaycommon.RelayInfo) {
					c.Request.Header.Set("X-Codex-Turn-Metadata", meta)
					i.HeadersOverride["X-Codex-Turn-Metadata"] = meta
				})
				require.NoError(t, err)
				defer resp.Body.Close()
				_, err = io.Copy(io.Discard, resp.Body)
				require.NoError(t, err)
				observed := <-u.observed
				require.Equal(t, meta, observed.metadata)
				return observed
			}
			first := send(start, "main", "turn", "one")
			second := send(strings.Replace(follow, answer+`,`+more, tc.replay+call+`,`+tool, 1), tc.thread, tc.lane, "two")
			if tc.delta {
				require.Equal(t, first.socket, second.socket)
				require.Equal(t, "resp_1", second.parent)
				require.Equal(t, 1, second.items)
			} else {
				require.Empty(t, second.parent)
				require.GreaterOrEqual(t, second.items, 3)
				if tc.name == "missing-reasoning" {
					require.Equal(t, first.socket, second.socket)
				} else {
					require.NotEqual(t, first.socket, second.socket)
				}
			}
		})
	}
}

func (u *wsUpstream) traced(t *testing.T, input string, configure func(*gin.Context, *relaycommon.RelayInfo)) (observedRound, *common.RequestBodyInfo) {
	t.Helper()
	resp, c, _, err := u.request(t, input, true, configure)
	require.NoError(t, err)
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	wire := common.GetRequestBodyInfo(c, constant.ContextKeyUpstreamRequestBodyInfo)
	require.NotNil(t, wire)
	return <-u.observed, wire
}

func TestManagedCodexOutputMetadataReplay(t *testing.T) {
	const initial = `{"model":"gpt-test","input":[{"role":"developer","content":"rules"},` + user + `]}`
	const result = `{"type":"custom_tool_call_output","call_id":"call_1","output":"ok"}`
	const replay = `{"type":"reasoning","encrypted_content":"sealed"},` + answer +
		`,{"type":"custom_tool_call","call_id":"call_1","name":"test","input":"value","internal_chat_message_metadata_passthrough":{"tag":2}}`
	const echoed = `{"type":"reasoning","encrypted_content":"sealed","metadata":{"tag":1}},` +
		`{"role":"assistant","content":"hello","metadata":{"tag":1}},` +
		`{"type":"custom_tool_call","call_id":"call_1","name":"test","input":"value","metadata":{"tag":1}}`
	for _, tc := range []struct {
		name, items    string
		managed, delta bool
	}{
		{"omitted server metadata", replay, true, true},
		{"echoed metadata", echoed, true, true},
		{"other provider", replay, false, false},
		{"different ciphertext", strings.Replace(replay, "sealed", "other", 1), true, false},
		{"added summary", strings.Replace(replay, `"sealed"`, `"sealed","summary":[{"type":"summary_text","text":"other"}]`, 1), true, false},
		{"different text", strings.Replace(replay, "hello", "other", 1), true, false},
		{"different tool input", strings.Replace(replay, "value", "other", 1), true, false},
		{"different call ID", strings.Replace(replay, "call_1", "call_2", 1), true, false},
		{"changed metadata", strings.Replace(echoed, `"tag":1`, `"tag":2`, 1), true, false},
		{"unknown extension", strings.Replace(replay, `"name"`, `"extra":true,"name"`, 1), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := newWSUpstream(t, "codex-metadata")
			cfg := func(c *gin.Context, i *relaycommon.RelayInfo) {
				c.Request.Header.Set("Thread-Id", "test-thread")
				if tc.managed {
					i.OpenAIAccountID = 7
				}
			}
			first, _ := u.traced(t, initial, cfg)
			body := strings.Replace(initial, user, user+","+tc.items+","+result, 1)
			second, wire := u.traced(t, body, cfg)
			require.Equal(t, tc.delta, wire.WSDelta)
			if !tc.delta {
				require.Equal(t, "history", wire.WSMissReason)
				require.Empty(t, second.parent)
				require.Equal(t, 6, second.items)
				return
			}
			require.Equal(t, first.socket, second.socket)
			require.Equal(t, "resp_1", second.parent)
			require.Equal(t, 1, second.items)
			third, wire := u.traced(t, strings.Replace(body, result, result+","+answer+","+more, 1), cfg)
			require.True(t, wire.WSDelta)
			require.Equal(t, "resp_2", third.parent)
			require.Equal(t, 1, third.items)
		})
	}
}

func TestResponsesLiteTurnHeaderProjection(t *testing.T) {
	u := newWSUpstream(t, "frames")
	configure := func(turn string) func(*gin.Context, *relaycommon.RelayInfo) {
		return func(c *gin.Context, i *relaycommon.RelayInfo) {
			metadata := fmt.Sprintf(`{"thread_id":"a","turn_id":%q}`, turn)
			c.Request.Header.Set("X-Codex-Turn-Metadata", metadata)
			i.HeadersOverride["X-Codex-Turn-Metadata"] = metadata
			i.HeadersOverride[constant.ResponsesLiteHeader] = "true"
		}
	}
	first := u.round(t, start, true, configure("one"))
	second := u.round(t, follow, true, configure("two"))
	require.Equal(t, first.socket, second.socket)
	require.Equal(t, "true", first.lite)
	require.Equal(t, "true", second.lite)
	require.Equal(t, "two", gjson.Get(second.metadata, "turn_id").Str)
	require.Equal(t, "resp_1", second.parent)
}

func TestResponsesWebSocketTurnHeaderProjection(t *testing.T) {
	for _, mode := range []string{"frames", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			u := newWSUpstream(t, mode)
			header := func(turn int) string { return fmt.Sprintf(`{"thread_id":"a","turn_id":"%d","window_id":"w"}`, turn) }
			configure := func(turn int) func(*gin.Context, *relaycommon.RelayInfo) {
				return func(c *gin.Context, i *relaycommon.RelayInfo) {
					c.Request.Header.Set("X-Codex-Turn-Metadata", header(turn))
					i.HeadersOverride["X-Codex-Turn-Metadata"] = header(turn)
				}
			}
			first, w := u.traced(t, start, configure(1))
			require.Empty(t, first.metadata)
			require.NotNil(t, w.WSDialMS)
			second, w := u.traced(t, follow, configure(2))
			if mode == "frames" {
				require.Equal(t, first.socket, second.socket)
				require.Equal(t, header(2), second.metadata)
				require.Equal(t, 1, second.items)
				require.Nil(t, w.WSDialMS)
				require.NotNil(t, w.WSPreflightMS)
				require.True(t, w.WSDelta)
				require.Positive(t, w.WSInputSaved)
			} else {
				require.NotEqual(t, first.socket, second.socket)
				require.Empty(t, second.metadata)
				require.Equal(t, "headers", w.WSMissReason)
			}
		})
	}
}

func TestResponsesWebSocketCompressionAndTelemetry(t *testing.T) {
	image := `{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + strings.Repeat("x", 256<<10) + `"}]}`
	for _, tc := range []struct {
		mode, setting     string
		enabled           *bool
		offer, compressed bool
	}{
		{"compress", "none", nil, true, true},
		{"compress", "zstd", common.GetPointer(false), false, false},
		{"compress", "gzip", common.GetPointer(true), true, true},
		{"unavailable", "gzip", nil, true, false},
	} {
		t.Run(tc.setting, func(t *testing.T) {
			u := newWSUpstream(t, tc.mode)
			cfg := func(_ *gin.Context, i *relaycommon.RelayInfo) {
				i.ChannelSetting.RequestBodyCompression = tc.setting
				i.ChannelSetting.WebSocketPerMessageDeflate = tc.enabled
			}
			first, w := u.traced(t, strings.Replace(start, user, image, 1), cfg)
			require.Equal(t, tc.offer, strings.Contains(first.extensions, "permessage-deflate"))
			require.Equal(t, tc.compressed, w.WSDeflate)
			require.EqualValues(t, first.size, *w.Size)
			require.NotNil(t, w.WSDialMS)
			next, w := u.traced(t, strings.Replace(follow, user, image, 1), cfg)
			require.Equal(t, first.socket, next.socket)
			require.True(t, w.WSReused)
			require.True(t, w.WSDelta)
			require.Greater(t, w.WSInputSaved, int64(256<<10))
			require.False(t, w.WSDeflate)
			require.Empty(t, w.WSMissReason)
			require.Less(t, next.size, 256)
		})
	}
}

func TestResponsesWebSocketImageCDN(t *testing.T) {
	t.Setenv("RELAY_IMAGE_BASE_URL", "https://origin.test")
	t.Setenv("RELAY_IMAGE_CDN_URL", "https://img.test")
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64<<10)...)
	cache, err := service.NewRelayImageCache(t.TempDir(), int64(len(png)), time.Minute)
	require.NoError(t, err)
	old := service.RelayAssets
	service.RelayAssets = cache
	t.Cleanup(func() { service.RelayAssets = old; cache.Close() })
	image := `{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + base64.StdEncoding.EncodeToString(png) + `"}]}`
	initial := strings.Replace(start, user, image, 1)
	replay := strings.Replace(follow, user, image, 1)
	enable := func(_ *gin.Context, i *relaycommon.RelayInfo) {
		i.ChannelSetting.ResponsesImageURLs = true
		i.ChannelSetting.WebSocketPerMessageDeflate = common.GetPointer(false)
	}
	checkURL := func(t *testing.T, url string) {
		t.Helper()
		require.True(t, strings.HasPrefix(url, "https://img.test/relay-images/"))
		w := httptest.NewRecorder()
		cache.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, png, w.Body.Bytes())
	}
	t.Run("rewrite before message limit and retain original prefix", func(t *testing.T) {
		u := newWSUpstream(t, "images")
		first, wire := u.traced(t, initial, enable)
		checkURL(t, first.imageURL)
		require.Less(t, first.size, 1024)
		require.Equal(t, 1, wire.WSImageURLs)
		require.False(t, wire.WSDeflate)
		second, wire := u.traced(t, replay, enable)
		require.Equal(t, first.socket, second.socket)
		require.Equal(t, "resp_1", second.parent)
		require.Equal(t, 1, second.items)
		require.Zero(t, wire.WSImageURLs)
		require.True(t, wire.WSDelta)
		next := strings.Replace(replay, more, more+`,`+answer+`,`+image, 1)
		third, wire := u.traced(t, next, enable)
		require.Equal(t, "resp_2", third.parent)
		require.True(t, wire.WSDelta)
		checkURL(t, third.imageURL)
		require.Equal(t, 1, wire.WSImageURLs)
	})
	t.Run("custom tool image in delta", func(t *testing.T) {
		u := newWSUpstream(t, "tool-images")
		u.traced(t, start, enable)
		result := strings.Replace(image, `"role":"user","content"`, `"type":"custom_tool_call_output","call_id":"c1","output"`, 1)
		second, wire := u.traced(t, strings.Replace(follow, more, result, 1), enable)
		require.Equal(t, "resp_1", second.parent)
		require.True(t, wire.WSDelta)
		require.Equal(t, 1, wire.WSImageURLs)
		checkURL(t, second.imageURL)
	})
	t.Run("full resend after synthetic ID rejection", func(t *testing.T) {
		u := newWSUpstream(t, "reject")
		u.traced(t, initial, enable)
		delta, wire := u.traced(t, replay, enable)
		require.Equal(t, "resp_1", delta.parent)
		full := <-u.observed
		require.Empty(t, full.parent)
		checkURL(t, full.imageURL)
		require.Equal(t, 1, wire.WSImageURLs)
		require.Equal(t, "rejected", wire.WSMissReason)
	})
	t.Run("disable and close", func(t *testing.T) {
		u := newWSUpstream(t, "compress")
		first, wire := u.traced(t, initial, nil)
		require.Greater(t, first.size, len(png))
		require.Zero(t, wire.WSImageURLs)
		require.True(t, wire.WSDeflate)
		resp, c, _, err := u.request(t, initial, true, func(_ *gin.Context, i *relaycommon.RelayInfo) {
			i.ChannelSetting.ResponsesImageURLs = true
		})
		require.NoError(t, err)
		defer resp.Body.Close()
		wire = common.GetRequestBodyInfo(c, constant.ContextKeyUpstreamRequestBodyInfo)
		require.Equal(t, 1, wire.WSImageURLs)
		require.False(t, wire.WSDeflate)
		// A competing user can evict the image only after the SSE response closes.
		_, _, ok := cache.Put(2, "image/png", ".png", png, "https://origin.test")
		require.False(t, ok)
		require.NoError(t, resp.Body.Close())
		_, release, ok := cache.Put(2, "image/png", ".png", png, "https://origin.test")
		require.True(t, ok)
		release()
	})
}

func TestResponsesWebSocketMissReason(t *testing.T) {
	for _, tc := range []struct {
		reason, body string
		cfg          func(*gin.Context, *relaycommon.RelayInfo)
	}{
		{"scope", follow, func(c *gin.Context, _ *relaycommon.RelayInfo) { c.Request.Header.Set("Thread-Id", "another") }},
		{"scope", follow, func(_ *gin.Context, i *relaycommon.RelayInfo) {
			i.ChannelSetting.WebSocketPerMessageDeflate = common.GetPointer(false)
		}},
		{"scope", follow, func(_ *gin.Context, i *relaycommon.RelayInfo) { i.ChannelSetting.ResponsesImageURLs = true }},
		{"scope", follow, func(_ *gin.Context, i *relaycommon.RelayInfo) { i.OpenAIAccountID = 7 }},
		{"headers", follow, func(_ *gin.Context, i *relaycommon.RelayInfo) { i.HeadersOverride["X-Upstream-Test"] = "another" }},
		{"options", strings.Replace(follow, `"store":false`, `"store":true`, 1), nil},
		{"history", strings.Replace(follow, "hello", "modified", 1), nil},
		{"previous_id", strings.Replace(explicit, "resp_1", "resp_other", 1), nil},
		{"disabled", follow, func(_ *gin.Context, i *relaycommon.RelayInfo) {
			i.ChannelOtherSettings.ReuseResponsesWebSocket = common.GetPointer(false)
		}},
		{"unsupported", `{"model":"gpt-test","input":"hi"}`, nil},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			u := newWSUpstream(t, "")
			u.traced(t, start, nil)
			next, w := u.traced(t, tc.body, tc.cfg)
			require.Equal(t, tc.reason, w.WSMissReason)
			require.False(t, w.WSReused)
			require.NotNil(t, w.WSDialMS)
			require.Zero(t, w.WSInputSaved)
			if tc.reason == "previous_id" {
				require.Equal(t, "resp_other", next.parent)
			} else {
				require.Empty(t, next.parent)
			}
		})
	}
}

func TestResponsesWebSocketParkedPeerClose(t *testing.T) {
	closed := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			closed <- err
			return
		}
		defer conn.Close()
		if _, _, err = conn.ReadMessage(); err != nil {
			closed <- err
			return
		}
		if err = conn.WriteMessage(websocket.TextMessage, []byte(completedResponse)); err != nil {
			closed <- err
			return
		}
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "idle connection replaced"), time.Now().Add(time.Second))
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, _, err = conn.ReadMessage()
		closed <- err
	}))
	defer srv.Close()
	u := wsUpstream{url: srv.URL}
	resp, _, _, err := u.request(t, start, true, nil)
	require.NoError(t, err)
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	select {
	case err = <-closed:
		require.True(t, websocket.IsCloseError(err, websocket.CloseNormalClosure), "%v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("idle socket did not answer close")
	}
}

func TestResponsesWebSocketConvertedChatTools(t *testing.T) {
	convert := func(extra string) string {
		var req dto.GeneralOpenAIRequest
		require.NoError(t, common.UnmarshalJsonStr(`{"model":"gpt-test","messages":[{"role":"user","content":"q"}`+extra+`]}`, &req))
		converted, err := service.ChatCompletionsRequestToResponsesRequest(&req)
		require.NoError(t, err)
		raw, err := common.Marshal(converted)
		require.NoError(t, err)
		return string(raw)
	}
	const replay = `,{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"test","arguments":"{}"}}]},{"role":"tool","tool_call_id":"call_1","content":"ok"}`
	cfg := func(_ *gin.Context, i *relaycommon.RelayInfo) { i.RelayFormat = types.RelayFormatOpenAI }
	for _, mode := range []string{"tools", "codex", "modified"} {
		t.Run(mode, func(t *testing.T) {
			upstream := mode
			body := replay
			if mode == "modified" {
				upstream = "codex"
				body = strings.ReplaceAll(body, "call_1", "call_2")
			}
			u := newWSUpstream(t, upstream)
			first, _ := u.traced(t, convert(""), cfg)
			second, w := u.traced(t, convert(body), cfg)
			switch mode {
			case "tools":
				require.Equal(t, first.socket, second.socket)
				require.True(t, w.WSDelta)
				require.Equal(t, 1, second.items)
				require.Equal(t, "resp_1", second.parent)
			case "codex":
				require.Equal(t, first.socket, second.socket)
				require.True(t, w.WSReused)
				require.Equal(t, "missing_reasoning", w.WSMissReason)
				require.Empty(t, second.parent)
				require.Equal(t, 4, second.items)
			case "modified":
				require.NotEqual(t, first.socket, second.socket)
				require.Empty(t, second.parent)
				require.False(t, w.WSReused)
			}
		})
	}
}
