package channel_test

import (
	"context"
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
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type observedRound struct {
	socket       int32
	size, items  int
	parent, last string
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
		if mode == "limit" {
			header.Set(constant.ResponsesWebSocketLimitHeader, "64")
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, header)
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
			if len(input) > 0 {
				obs.last = strings.Clone(input[len(input)-1].Get("content").Str)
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
			if mode == "tools" && seq == 1 {
				terminal = `{"type":"response.completed","response":{"id":"resp_1","output":[{"type":"function_call","status":"completed","id":"fc_1","call_id":"call_1","name":"test","arguments":"{}"}],"usage":{"input_tokens":9,"output_tokens":2,"total_tokens":11}}}`
			}
			_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.created"}`))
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
			resp, _, _, err := u.request(t, input, true, nil)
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
