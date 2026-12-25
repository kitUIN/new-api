package relay

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
	"gorm.io/gorm"
)

// Control each POST independently so the parent stays live while the client
// waits for acknowledgements. No sleeps or ordering assumptions across sockets.
type sseSteeringTest struct {
	t      *testing.T
	client *websocket.Conn
	db     *gorm.DB
	posts  chan gjson.Result
	events chan string
}

func newSSESteeringTest(t *testing.T, raw string, auto bool) *sseSteeringTest {
	t.Helper()
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	s, client, _, db := newSteeringTestSession(t)
	h := &sseSteeringTest{t: t, client: client, db: db, posts: make(chan gjson.Result), events: make(chan string)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			assert.True(t, auto)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		select {
		case h.posts <- gjson.ParseBytes(body):
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for {
			select {
			case data := <-h.events:
				if data == "429" {
					w.WriteHeader(http.StatusTooManyRequests)
					fmt.Fprint(w, `{"error":{"code":"rate_limit_exceeded","message":"wait"}}`)
					return
				}
				fmt.Fprintf(w, "data: %s\n\n", data)
				w.(http.Flusher).Flush()
				switch gjson.Get(data, "type").Str {
				case "response.completed", "response.incomplete", "response.cancelled", "response.failed":
					return
				}
			case <-r.Context().Done():
				return
			}
		}
	}))
	t.Cleanup(server.Close)
	common.SetContextKey(s.c, constant.ContextKeyChannelBaseUrl, server.URL)
	common.SetContextKey(s.c, constant.ContextKeyChannelSetting, dto.ChannelSettings{RequestBodyCompression: "none"})
	common.SetContextKey(s.c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{
		SupportsResponsesWebSocket: common.GetPointer(auto), UseResponsesWebSocket: true,
	})
	event, err := dto.ParseOpenAIResponsesWebSocketEvent([]byte(raw))
	require.NoError(t, err)
	first, apiErr := DialResponsesWebSocketUpstream(s.c, s.connectionInfo, event, []byte(raw))
	require.Nil(t, apiErr)
	require.Equal(t, types.RelayTransportHTTP, s.connectionInfo.UpstreamTransport)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = RunResponsesWebSocket(s.c, s.connectionInfo, first)
	}()
	t.Cleanup(func() {
		_ = client.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("SSE session did not stop")
		}
	})
	return h
}

func (h *sseSteeringTest) post() gjson.Result {
	h.t.Helper()
	select {
	case body := <-h.posts:
		require.True(h.t, body.Get("stream").Bool(), body.Raw)
		require.Equal(h.t, "upstream-model", body.Get("model").Str)
		require.False(h.t, body.Get("type").Exists())
		return body
	case <-time.After(3 * time.Second):
		h.t.Fatal("missing upstream POST")
		return gjson.Result{}
	}
}

func (h *sseSteeringTest) emit(data string) {
	h.t.Helper()
	select {
	case h.events <- data:
	case <-time.After(3 * time.Second):
		h.t.Fatal("no active upstream POST")
	}
}

func (h *sseSteeringTest) send(data string) {
	h.t.Helper()
	require.NoError(h.t, h.client.WriteMessage(websocket.TextMessage, []byte(data)))
}

func (h *sseSteeringTest) read(kind string) gjson.Result {
	h.t.Helper()
	event := gjson.Parse(readSteeringFrame(h.t, h.client))
	require.Equal(h.t, kind, event.Get("type").Str, event.Raw)
	return event
}

func (h *sseSteeringTest) startParent() {
	h.t.Helper()
	h.post()
	h.emit(`{"type":"response.created","sequence_number":0,"response":{"id":"resp_1"}}`)
	h.read("response.created")
}

func (h *sseSteeringTest) steer(input string) string {
	h.t.Helper()
	h.send(fmt.Sprintf(`{"type":"response.steer","previous_response_id":"resp_1","input":%s}`, input))
	ack := h.read("response.steer.accepted")
	require.Equal(h.t, "resp_1", ack.Get("steer.previous_response_id").Str)
	require.NotEmpty(h.t, ack.Get("steer.id").Str)
	require.False(h.t, ack.Get("steer.input").Exists())
	return ack.Get("steer.id").Str
}

const sseSteeringParent = `{"type":"response.create","model":"gpt-4o","input":"hello","instructions":"Be brief","temperature":0,"parallel_tool_calls":false,"future_field":9007199254740993}`
const sseSteeringCompleted = `{"type":"response.completed","sequence_number":1,"response":{"id":"resp_1","usage":{"input_tokens":7,"output_tokens":2,"total_tokens":9}}}`

func TestResponsesWebSocketSSESteeringAutomatic(t *testing.T) {
	h := newSSESteeringTest(t, sseSteeringParent, true)
	h.startParent()
	h.send(`{"type":"response.steer","previous_response_id":"stale","input":"skip"}`)
	require.EqualValues(t, 400, h.read("error").Get("status").Int())
	first := h.steer(`"Go"`)
	second := h.steer(`[{"role":"user","content":[{"type":"input_text","text":"Tests"}]}]`)
	require.NotEqual(t, first, second)
	h.send(`{"type":"response.create","input":"overlap"}`)
	require.EqualValues(t, 409, h.read("error").Get("status").Int())
	h.emit(sseSteeringCompleted)
	require.EqualValues(t, 3, h.read("response.completed").Get("sequence_number").Int())
	body := h.post()
	require.Equal(t, "resp_1", body.Get("previous_response_id").Str)
	require.Equal(t, "Be brief", body.Get("instructions").Str)
	require.Equal(t, "0", body.Get("temperature").Raw)
	require.Equal(t, "false", body.Get("parallel_tool_calls").Raw)
	require.Equal(t, "9007199254740993", body.Get("future_field").Raw)
	require.JSONEq(t, `[{"role":"user","content":"Go"},{"role":"user","content":[{"type":"input_text","text":"Tests"}]}]`, body.Get("input").Raw)
	h.emit(`{"type":"response.created","response":{"id":"resp_2"}}`)
	h.read("response.created")
	h.emit(`{"type":"response.completed","response":{"id":"resp_2","usage":{"input_tokens":14,"output_tokens":3,"total_tokens":17}}}`)
	h.read("response.completed")
	var logs []model.Log
	require.NoError(t, h.db.Order("id").Find(&logs).Error)
	require.Len(t, logs, 2)
	for i, log := range logs {
		require.Equal(t, fmt.Sprintf("request-test-%d", i+1), log.RequestId)
		require.Equal(t, "completed", log.Status)
		require.Equal(t, 7*(i+1), log.PromptTokens)
		require.Equal(t, 2+i, log.CompletionTokens)
		require.Positive(t, log.Quota)
	}
	var user model.User
	var token model.Token
	require.NoError(t, h.db.First(&user, 1).Error)
	require.NoError(t, h.db.First(&token, 1).Error)
	require.Equal(t, steeringTestQuota-logs[0].Quota-logs[1].Quota, user.Quota)
	require.EqualValues(t, user.Quota, token.RemainQuota)
}

func TestResponsesWebSocketSSESteeringToolInput(t *testing.T) {
	h := newSSESteeringTest(t, `{"type":"response.create","model":"gpt-4o","store":false,"input":"hello","instructions":"original"}`, false)
	h.startParent()
	id := h.steer(`"Add tests"`)
	h.emit(`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{}"}}`)
	h.read("response.output_item.done")
	h.emit(sseSteeringCompleted)
	h.read("response.completed")
	pending := h.read("response.steer.pending")
	require.Equal(t, id, pending.Get("steer.id").Str)
	require.Equal(t, "waiting_for_required_input", pending.Get("reason").Str)
	require.JSONEq(t, `[{"type":"function_call_output","call_id":"call_1","name":"lookup"}]`, pending.Get("required_input").Raw)
	late := h.steer(`"Document"`)
	require.Equal(t, late, h.read("response.steer.pending").Get("steer.id").Str)
	h.send(`{"type":"response.create","previous_response_id":"wrong","input":[]}`)
	require.EqualValues(t, 400, h.read("error").Get("status").Int())
	h.send(`{"type":"response.create","previous_response_id":"resp_1","input":[{"type":"function_call_output","call_id":"different","output":"ok"}]}`)
	require.EqualValues(t, 400, h.read("error").Get("status").Int())
	h.send(`{"type":"response.create","previous_response_id":"resp_1","instructions":"updated","input":[{"type":"function_call_output","call_id":"call_1","output":"ok"}]}`)
	body := h.post()
	require.Equal(t, "updated", body.Get("instructions").Str)
	require.False(t, body.Get("previous_response_id").Exists())
	require.JSONEq(t, `[{"role":"user","content":"hello"},{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{}"},{"role":"user","content":"Add tests"},{"role":"user","content":"Document"},{"type":"function_call_output","call_id":"call_1","output":"ok"}]`, body.Get("input").Raw)
	h.emit(`{"type":"response.completed","response":{"id":"resp_2","usage":{"input_tokens":12,"output_tokens":2,"total_tokens":14}}}`)
	h.read("response.completed")
}

func TestResponsesWebSocketSSESteeringStateless(t *testing.T) {
	h := newSSESteeringTest(t, `{"type":"response.create","model":"gpt-4o","store":false,"input":"hello"}`, false)
	h.startParent()
	h.steer(`"Add code"`)
	h.emit(`{"type":"response.output_text.delta","delta":"Answer"}`)
	h.read("response.output_text.delta")
	h.emit(`{"type":"response.incomplete","response":{"id":"resp_1","output":[],"usage":{"input_tokens":7,"output_tokens":2,"total_tokens":9}}}`)
	require.Equal(t, "[]", h.read("response.incomplete").Get("response.output").Raw)
	body := h.post()
	require.False(t, body.Get("previous_response_id").Exists())
	require.Equal(t, "false", body.Get("store").Raw)
	require.Equal(t, "hello", body.Get("input.0.content").Str)
	require.Equal(t, "assistant", body.Get("input.1.role").Str)
	require.Equal(t, "Answer", body.Get("input.1.content.0.text").Str)
	require.Equal(t, "Add code", body.Get("input.2.content").Str)
	h.emit(`{"type":"response.created","response":{"id":"resp_2"}}`)
	h.read("response.created")
	h.send(`{"type":"response.steer","previous_response_id":"resp_1","input":"stale"}`)
	require.EqualValues(t, 400, h.read("error").Get("status").Int())
	h.emit(`{"type":"response.completed","response":{"id":"resp_2","usage":{"input_tokens":12,"output_tokens":2,"total_tokens":14}}}`)
	h.read("response.completed")
}

func TestResponsesWebSocketSSESteeringSizeLimit(t *testing.T) {
	old := constant.ResponsesWebSocketMaxMessageMB
	constant.ResponsesWebSocketMaxMessageMB = 1
	t.Cleanup(func() { constant.ResponsesWebSocketMaxMessageMB = old })
	s := &responsesWebSocketSession{
		sse: &responsesSSEBridge{responsesSSESteering: responsesSSESteering{replay: true}},
		steering: responsesWebSocketSteering{
			request: &dto.OpenAIResponsesWebSocketEvent{},
			pending: []dto.OpenAIResponsesWebSocketSteer{{Input: []byte(`"more"`)}},
		},
	}
	s.c, s.connectionInfo = newResponsesWebSocketTestContext(t)
	s.connectionInfo.InitChannelMeta(s.c)
	s.steering.request.Input = []byte(`"` + strings.Repeat("x", (1<<20)-10) + `"`)
	require.ErrorContains(t, s.mergeSSESteering(&dto.OpenAIResponsesWebSocketEvent{}), "exceeds WebSocket message limit")
}

func TestResponsesWebSocketSSESteeringApproval(t *testing.T) {
	h := newSSESteeringTest(t, sseSteeringParent, false)
	h.startParent()
	h.steer(`"Verify"`)
	h.emit(`{"type":"response.completed","response":{"id":"resp_1","output":[{"type":"mcp_approval_request","id":"approve_1"}],"usage":{"input_tokens":7,"output_tokens":2,"total_tokens":9}}}`)
	h.read("response.completed")
	require.JSONEq(t, `[{"type":"mcp_approval_response","approval_request_id":"approve_1"}]`, h.read("response.steer.pending").Get("required_input").Raw)
	h.send(`{"type":"response.create","previous_response_id":"resp_1","input":[{"type":"mcp_approval_response","approval_request_id":"approve_1","approve":false}]}`)
	body := h.post()
	require.Equal(t, "resp_1", body.Get("previous_response_id").Str)
	require.False(t, body.Get("instructions").Exists())
	require.JSONEq(t, `[{"role":"user","content":"Verify"},{"type":"mcp_approval_response","approval_request_id":"approve_1","approve":false}]`, body.Get("input").Raw)
	h.emit(`{"type":"response.completed","response":{"id":"resp_2","usage":{"input_tokens":12,"output_tokens":2,"total_tokens":14}}}`)
	h.read("response.completed")
}

func TestResponsesWebSocketSSESteeringWarmup(t *testing.T) {
	h := newSSESteeringTest(t, `{"type":"response.create","model":"gpt-4o","generate":false,"input":"prefix","previous_response_id":"earlier"}`, false)
	id := h.read("response.created").Get("response.id").Str
	h.read("response.completed")
	h.send(fmt.Sprintf(`{"type":"response.steer","previous_response_id":%q,"input":"more"}`, id))
	h.read("response.steer.accepted")
	body := h.post()
	require.Equal(t, "earlier", body.Get("previous_response_id").Str)
	require.JSONEq(t, `[{"role":"user","content":"prefix"},{"role":"user","content":"more"}]`, body.Get("input").Raw)
	h.emit(sseSteeringCompleted)
	h.read("response.completed")
	var count int64
	require.NoError(t, h.db.Model(&model.Log{}).Where("type = ?", model.LogTypeConsume).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestResponsesWebSocketSSESteeringFailures(t *testing.T) {
	for _, failure := range []string{"parent", "quota", "post"} {
		t.Run(failure, func(t *testing.T) {
			h := newSSESteeringTest(t, sseSteeringParent, false)
			h.startParent()
			var id string
			if failure == "parent" {
				id = h.steer(`"More"`)
				h.emit(`{"type":"response.cancelled","response":{"id":"resp_1"}}`)
				h.read("response.cancelled")
			} else {
				h.emit(sseSteeringCompleted)
				h.read("response.completed")
				if failure == "quota" {
					require.NoError(t, h.db.Model(&model.User{}).Where("id = 1").Update("quota", 0).Error)
				}
				id = h.steer(`"More"`)
				if failure == "post" {
					h.post()
					h.emit("429")
				}
			}
			failed := h.read("response.steer.failed")
			require.Equal(t, id, failed.Get("steer.id").Str)
			require.Equal(t, "More", failed.Get("steer.input").Str)
			require.Equal(t, "successor_creation_failed", failed.Get("error.code").Str)
			if failure == "quota" {
				require.EqualValues(t, 403, failed.Get("status").Int())
				require.NoError(t, h.db.Model(&model.User{}).Where("id = 1").Update("quota", steeringTestQuota).Error)
			}
			if failure == "post" {
				require.EqualValues(t, 429, failed.Get("status").Int())
			}
			h.send(`{"type":"response.create","input":"fresh"}`)
			require.Equal(t, "fresh", h.post().Get("input").Str)
			h.emit(sseSteeringCompleted)
			h.read("response.completed")
		})
	}
}
