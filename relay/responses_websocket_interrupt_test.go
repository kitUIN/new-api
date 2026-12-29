package relay

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const interruptFirstResponse = `{"type":"response.interrupt","response_id":"resp_1","mode":"discard_partial_items"}`

func TestResponsesWebSocketLateInterruptBeforeNextCreate(t *testing.T) {
	s, client, provider, db := newSteeringTestSession(t)
	result := runResponsesWebSocketLifetimeTest(t, s, nil, nil)
	readSteeringFrame(t, provider)
	relayLifetimeEvent(t, provider, client, `{"type":"response.created","response":{"id":"resp_1"}}`)
	relayLifetimeEvent(t, provider, client, sseSteeringCompleted)

	// A client may send the interrupt before it consumes the terminal, then
	// reuse the socket immediately. Neither peer should see a stray error.
	require.NoError(t, client.WriteMessage(websocket.TextMessage, []byte(interruptFirstResponse)))
	require.NoError(t, client.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.create","previous_response_id":"resp_1","input":"Next"}`)))
	ack := gjson.Parse(readSteeringFrame(t, client))
	require.Equal(t, "response.interrupt.accepted", ack.Get("type").Str, ack.Raw)
	require.Equal(t, "resp_1", ack.Get("response_id").Str)
	next := gjson.Parse(readSteeringFrame(t, provider))
	require.Equal(t, "response.create", next.Get("type").Str)
	require.Equal(t, "resp_1", next.Get("previous_response_id").Str)
	relayLifetimeEvent(t, provider, client, `{"type":"response.created","response":{"id":"resp_2"}}`)
	relayLifetimeEvent(t, provider, client, `{"type":"response.completed","response":{"id":"resp_2","usage":{"input_tokens":10,"output_tokens":3,"total_tokens":13}}}`)
	require.NoError(t, provider.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseServiceRestart, ""), time.Now().Add(time.Second)))
	requireResponsesWebSocketFinished(t, result)
	assertSteeringBilling(t, db, []int{7, 10}, []int{2, 3})
}

func TestResponsesWebSocketInterruptDuringGeneration(t *testing.T) {
	s, client, provider, db := newSteeringTestSession(t)
	startSteeringTestRound(t, s, client, provider)
	round := s.round
	require.Nil(t, s.handleClientFrame(websocket.TextMessage, []byte(interruptFirstResponse)))
	require.JSONEq(t, interruptFirstResponse, readSteeringFrame(t, provider))
	sendSteeringUpstreamEvent(t, s, client, `{"type":"response.interrupt.accepted","response_id":"resp_1"}`)
	require.Same(t, round, s.round)
	require.Empty(t, s.steering.pending)
	conflict := s.handleClientFrame(websocket.TextMessage, []byte(`{"type":"response.create","input":"overlap"}`))
	require.NotNil(t, conflict)
	require.Equal(t, http.StatusConflict, conflict.StatusCode)
	sendSteeringUpstreamEvent(t, s, client, `{"type":"response.incomplete","response":{"id":"resp_1","incomplete_details":{"reason":"interrupted"},"usage":{"input_tokens":20,"output_tokens":3,"total_tokens":23}}}`)
	require.Nil(t, s.round)
	assertSteeringBilling(t, db, []int{20}, []int{3})
}

func TestResponsesWebSocketInterruptWrongTargetAndUpstreamRejection(t *testing.T) {
	s, client, provider, db := newSteeringTestSession(t)
	startSteeringTestRound(t, s, client, provider)
	round := s.round
	require.Nil(t, s.handleClientFrame(websocket.TextMessage, []byte(`{"type":"response.interrupt","response_id":"other","mode":"discard_partial_items"}`)))
	failure := gjson.Parse(readSteeringFrame(t, client))
	require.Equal(t, "response.interrupt.failed", failure.Get("type").Str)
	require.Equal(t, "other", failure.Get("response_id").Str)
	require.Nil(t, s.handleClientFrame(websocket.TextMessage, []byte(interruptFirstResponse)))
	require.JSONEq(t, interruptFirstResponse, readSteeringFrame(t, provider))
	sendSteeringUpstreamEvent(t, s, client, `{"type":"response.interrupt.failed","response_id":"resp_1","error":{"code":"too_late"}}`)
	require.Same(t, round, s.round)
	sendSteeringUpstreamEvent(t, s, client, sseSteeringCompleted)
	assertSteeringBilling(t, db, []int{7}, []int{2})
}

func TestResponsesWebSocketSSEInterruptDoesNotCancelBilling(t *testing.T) {
	h := newSSESteeringTest(t, sseSteeringParent, false)
	h.startParent()
	h.send(interruptFirstResponse)
	failed := h.read("response.interrupt.failed")
	require.Equal(t, "resp_1", failed.Get("response_id").Str)
	h.emit(sseSteeringCompleted)
	require.EqualValues(t, 2, h.read("response.completed").Get("sequence_number").Int())
	h.send(interruptFirstResponse)
	require.Equal(t, "resp_1", h.read("response.interrupt.accepted").Get("response_id").Str)
	h.send(`{"type":"response.create","input":"next"}`)
	require.Equal(t, "next", h.post().Get("input").Str)
	h.emit(`{"type":"response.completed","response":{"id":"resp_2","usage":{"input_tokens":10,"output_tokens":3,"total_tokens":13}}}`)
	h.read("response.completed")
	var logs []model.Log
	require.NoError(t, h.db.Order("id").Find(&logs).Error)
	require.Len(t, logs, 2)
	for _, log := range logs {
		require.Equal(t, model.LogTypeConsume, log.Type)
		require.Positive(t, log.Quota)
	}
}

func TestResponsesWebSocketCreateDiagnosticPreservesOnlyLocalEventName(t *testing.T) {
	c, _ := newResponsesWebSocketTestContext(t)
	c.Set(common.RequestIdKey, "request-test")
	client, server := responsesWebSocketPair(t)
	_, err := dto.ParseOpenAIResponsesWebSocketEvent([]byte(interruptFirstResponse))
	require.NoError(t, WriteResponsesWebSocketError(c, server, 400, "invalid_request", err))
	require.Equal(t, `event type must be "response.create" (request id: request-test)`, gjson.Get(readSteeringFrame(t, client), "error.message").Str)
	require.NoError(t, WriteResponsesWebSocketError(c, server, 400, "invalid_request", errors.New("failed at https://private.example.org/path")))
	require.NotContains(t, readSteeringFrame(t, client), "private.example.org")
}
