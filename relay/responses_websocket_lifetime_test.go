package relay

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

func newTestWebSocketStart(t *testing.T, s *responsesWebSocketSession) *ResponsesWebSocketStart {
	t.Helper()
	raw := []byte(`{"type":"response.create","model":"gpt-4o","input":"Hello"}`)
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
	require.NoError(t, err)
	start, apiErr := prepareResponsesWebSocketStart(s.c, s.connectionInfo, event, raw)
	require.Nil(t, apiErr)
	return start
}

func runResponsesWebSocketLifetimeTest(t *testing.T, s *responsesWebSocketSession, reconnect, lifetime <-chan time.Time) <-chan error {
	t.Helper()
	first := newTestWebSocketStart(t, s)
	finished := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		defer close(finished)
		result <- runResponsesWebSocket(s.c, s.connectionInfo, first, reconnect, lifetime)
	}()
	t.Cleanup(func() {
		_ = s.client.Close()
		_ = s.upstream.Close()
		select {
		case <-finished:
		case <-time.After(3 * time.Second):
			t.Error("WebSocket relay did not stop")
		}
	})
	return result
}

func triggerResponsesWebSocketTimer(t *testing.T, timer chan<- time.Time) {
	t.Helper()
	select {
	case timer <- time.Now():
	case <-time.After(3 * time.Second):
		t.Fatal("WebSocket relay did not receive timer")
	}
}

func requireResponsesWebSocketClose(t *testing.T, conn *websocket.Conn, code int) {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(3*time.Second)))
	_, payload, err := conn.ReadMessage()
	require.True(t, websocket.IsCloseError(err, code), "wanted close %d, got payload %s, error %v", code, payload, err)
}

func requireResponsesWebSocketFinished(t *testing.T, result <-chan error) {
	t.Helper()
	select {
	case err := <-result:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("WebSocket relay kept an expired connection open")
	}
}

func relayLifetimeEvent(t *testing.T, provider, client *websocket.Conn, event string) {
	t.Helper()
	require.NoError(t, provider.WriteMessage(websocket.TextMessage, []byte(event)))
	require.JSONEq(t, event, readSteeringFrame(t, client))
}

func TestResponsesWebSocketRenewsSessionOnClientTurn(t *testing.T) {
	s, client, provider, db := newSteeringTestSession(t)
	require.NoError(t, db.AutoMigrate(&model.RelaySession{}))
	s.c.Request.Header.Set("Session_id", t.Name())
	_, err := service.PrepareRelaySession(s.c, s.connectionModel)
	require.NoError(t, err)
	require.NoError(t, service.ClaimRelaySessionRoute(s.c))
	result := runResponsesWebSocketLifetimeTest(t, s, nil, nil)
	readSteeringFrame(t, provider)
	relayLifetimeEvent(t, provider, client, `{"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":20,"output_tokens":3,"total_tokens":23}}}`)

	// Simulate a recent administrator change while the connection stays open.
	now := time.Now().Unix()
	require.NoError(t, db.Model(&model.RelaySession{}).Where("session_key = ?", t.Name()).
		Updates(map[string]any{"last_seen_at": now - 600, "last_channel_id": 2}).Error)
	require.NoError(t, client.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.create","input":"Next"}`)))
	readSteeringFrame(t, provider)
	relayLifetimeEvent(t, provider, client, `{"type":"response.completed","response":{"id":"resp_2","usage":{"input_tokens":10,"output_tokens":3,"total_tokens":13}}}`)
	var stored model.RelaySession
	require.NoError(t, db.First(&stored, "session_key = ?", t.Name()).Error)
	require.GreaterOrEqual(t, stored.LastSeenAt, now)
	require.Equal(t, 2, stored.LastChannelID)
	require.NoError(t, provider.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseServiceRestart, ""), time.Now().Add(time.Second)))
	requireResponsesWebSocketFinished(t, result)
}

func TestResponsesWebSocketExpiredConnectionRequestsReconnect(t *testing.T) {
	for _, tc := range []struct {
		name, event string
		started     bool
		idle        bool
	}{
		{"code", `{"type":"error","status":400,"error":{"code":"websocket_connection_limit_reached","message":"Connection expired"}}`, false, false},
		{"legacy message", `{"type":"error","status":400,"error":{"message":"Responses websocket connection limit reached (60 minutes). Create a new websocket connection to continue."}}`, false, false},
		{"top level message", `{"type":"error","status":400,"message":"Responses websocket connection limit reached (60 minutes). Create a new websocket connection to continue."}`, false, false},
		{"generation started", `{"type":"error","status":400,"error":{"code":"websocket_connection_limit_reached"}}`, true, false},
		{"idle", `{"type":"error","status":400,"error":{"code":"websocket_connection_limit_reached"}}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, client, provider, db := newSteeringTestSession(t)
			// Exercise refunds with both dividend and ordinary wallet funding.
			require.NoError(t, db.Model(&model.User{}).Where("id = ?", 1).Update("dividend_quota", money.USD(100)).Error)
			result := runResponsesWebSocketLifetimeTest(t, s, nil, nil)
			readSteeringFrame(t, provider)
			relayLifetimeEvent(t, provider, client, `{"type":"response.created","response":{"id":"resp_1"}}`)
			relayLifetimeEvent(t, provider, client, `{"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":20,"output_tokens":3,"total_tokens":23}}}`)
			var settled model.User
			var settledToken model.Token
			require.NoError(t, db.First(&settled, 1).Error)
			require.NoError(t, db.First(&settledToken, 1).Error)
			if !tc.idle {
				require.NoError(t, client.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.create","input":"Next"}`)))
				readSteeringFrame(t, provider)
				if tc.started {
					relayLifetimeEvent(t, provider, client, `{"type":"response.created","response":{"id":"resp_2"}}`)
					relayLifetimeEvent(t, provider, client, `{"type":"response.output_text.delta","delta":"Partial output"}`)
				}
			}
			require.NoError(t, provider.WriteMessage(websocket.TextMessage, []byte(tc.event)))
			// No 400 error or replayed request may precede either close frame.
			requireResponsesWebSocketClose(t, client, websocket.CloseServiceRestart)
			requireResponsesWebSocketClose(t, provider, websocket.CloseNormalClosure)
			requireResponsesWebSocketFinished(t, result)
			require.Eventually(t, func() bool {
				var user model.User
				var token model.Token
				return db.First(&user, 1).Error == nil && db.First(&token, 1).Error == nil &&
					user.Quota == settled.Quota && user.DividendQuota == settled.DividendQuota &&
					user.UsedQuota == settled.UsedQuota && token.RemainQuota == settledToken.RemainQuota &&
					token.UsedQuota == settledToken.UsedQuota
			}, 3*time.Second, 10*time.Millisecond)
			var logs []model.Log
			require.NoError(t, db.Order("id").Find(&logs).Error)
			require.Equal(t, model.LogTypeConsume, logs[0].Type)
			require.Positive(t, logs[0].Quota)
			if tc.idle {
				require.Len(t, logs, 1)
			} else {
				require.Len(t, logs, 2)
				require.Equal(t, model.LogTypeError, logs[1].Type)
				require.Zero(t, logs[1].Quota)
			}
		})
	}
}

func TestResponsesWebSocketRenewalWaitsForRound(t *testing.T) {
	for _, idle := range []bool{false, true} {
		name := "generating"
		if idle {
			name = "idle"
		}
		t.Run(name, func(t *testing.T) {
			s, client, provider, db := newSteeringTestSession(t)
			reconnect := make(chan time.Time)
			result := runResponsesWebSocketLifetimeTest(t, s, reconnect, nil)
			readSteeringFrame(t, provider)
			relayLifetimeEvent(t, provider, client, `{"type":"response.created","response":{"id":"resp_1"}}`)
			if !idle {
				triggerResponsesWebSocketTimer(t, reconnect)
				// The renewal deadline cannot interrupt the active generation.
				relayLifetimeEvent(t, provider, client, `{"type":"response.output_text.delta","delta":"Still generating"}`)
			}
			relayLifetimeEvent(t, provider, client, `{"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":20,"output_tokens":3,"total_tokens":23}}}`)
			if idle {
				triggerResponsesWebSocketTimer(t, reconnect)
			}
			requireResponsesWebSocketClose(t, client, websocket.CloseServiceRestart)
			requireResponsesWebSocketClose(t, provider, websocket.CloseNormalClosure)
			requireResponsesWebSocketFinished(t, result)
			assertSteeringBilling(t, db, []int{20}, []int{3})
		})
	}
}

func TestResponsesWebSocketRenewalPreservesSteeringAndToolResults(t *testing.T) {
	s, client, provider, db := newSteeringTestSession(t)
	reconnect := make(chan time.Time)
	result := runResponsesWebSocketLifetimeTest(t, s, reconnect, nil)
	readSteeringFrame(t, provider)
	relayLifetimeEvent(t, provider, client, `{"type":"response.created","response":{"id":"resp_1"}}`)
	steer := `{"type":"response.steer","previous_response_id":"resp_1","input":"More work"}`
	require.NoError(t, client.WriteMessage(websocket.TextMessage, []byte(steer)))
	require.JSONEq(t, steer, readSteeringFrame(t, provider))
	relayLifetimeEvent(t, provider, client, `{"type":"response.steer.accepted","steer":{"id":"steer_1","previous_response_id":"resp_1"}}`)
	triggerResponsesWebSocketTimer(t, reconnect)
	relayLifetimeEvent(t, provider, client, `{"type":"response.incomplete","response":{"id":"resp_1","incomplete_details":{"reason":"steered"},"usage":{"input_tokens":20,"output_tokens":3,"total_tokens":23}}}`)
	// An accepted steer can start its successor after the parent has completed.
	relayLifetimeEvent(t, provider, client, `{"type":"response.created","response":{"id":"resp_2","previous_response_id":"resp_1"}}`)
	relayLifetimeEvent(t, provider, client, `{"type":"response.completed","response":{"id":"resp_2","output":[{"type":"function_call","call_id":"call_1","name":"tool","arguments":"{}"}],"usage":{"input_tokens":30,"output_tokens":4,"total_tokens":34}}}`)
	// The completed response still needs its tool result on the old connection.
	require.NoError(t, client.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.create","previous_response_id":"resp_2","input":[{"type":"function_call_output","call_id":"call_1","output":"done"}]}`)))
	require.Contains(t, readSteeringFrame(t, provider), `"function_call_output"`)
	relayLifetimeEvent(t, provider, client, `{"type":"response.created","response":{"id":"resp_3"}}`)
	relayLifetimeEvent(t, provider, client, `{"type":"response.completed","response":{"id":"resp_3","usage":{"input_tokens":40,"output_tokens":5,"total_tokens":45}}}`)
	requireResponsesWebSocketClose(t, client, websocket.CloseServiceRestart)
	requireResponsesWebSocketClose(t, provider, websocket.CloseNormalClosure)
	requireResponsesWebSocketFinished(t, result)
	assertSteeringBilling(t, db, []int{20, 30, 40}, []int{3, 4, 5})
}

func TestResponsesWebSocketHardLifetimeRefundsActiveRound(t *testing.T) {
	s, client, provider, db := newSteeringTestSession(t)
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", 1).Update("dividend_quota", money.USD(100)).Error)
	lifetime := make(chan time.Time)
	result := runResponsesWebSocketLifetimeTest(t, s, nil, lifetime)
	readSteeringFrame(t, provider)
	relayLifetimeEvent(t, provider, client, `{"type":"response.created","response":{"id":"resp_1"}}`)
	triggerResponsesWebSocketTimer(t, lifetime)
	requireResponsesWebSocketClose(t, client, websocket.CloseServiceRestart)
	requireResponsesWebSocketClose(t, provider, websocket.CloseNormalClosure)
	requireResponsesWebSocketFinished(t, result)
	require.Eventually(t, func() bool {
		var user model.User
		var token model.Token
		return db.First(&user, 1).Error == nil && db.First(&token, 1).Error == nil &&
			user.Quota == steeringTestQuota && user.DividendQuota == 100 && token.RemainQuota == steeringTestQuota
	}, 3*time.Second, 10*time.Millisecond)
	var log model.Log
	require.NoError(t, db.First(&log).Error)
	require.Equal(t, "stream_interrupted", log.Status)
	require.Zero(t, log.Quota)
}

func TestResponsesWebSocketOrdinaryErrorsRemainUsable(t *testing.T) {
	s, client, provider, db := newSteeringTestSession(t)
	startSteeringTestRound(t, s, client, provider)
	sendSteeringUpstreamEvent(t, s, client, `{"type":"error","status":400,"error":{"code":"invalid_request","message":"Invalid input"}}`)
	// A generic connection limit must not be mistaken for the lifetime limit.
	sendSteeringUpstreamEvent(t, s, client, `{"type":"error","status":429,"error":{"code":"rate_limit_exceeded","message":"Responses websocket connection limit reached: too many concurrent connections"}}`)
	require.Nil(t, s.handleClientFrame(websocket.TextMessage, []byte(`{"type":"response.create","model":"gpt-4o","generate":false,"input":[]}`)))
	require.Contains(t, readSteeringFrame(t, provider), `"generate":false`)
	s.refundRound()
	require.Eventually(t, func() bool {
		var user model.User
		var token model.Token
		return db.First(&user, 1).Error == nil && db.First(&token, 1).Error == nil &&
			user.Quota == steeringTestQuota && token.RemainQuota == steeringTestQuota
	}, 3*time.Second, 10*time.Millisecond)
}

func TestResponsesWebSocketUpstreamRetryCloseRefundsWithout502(t *testing.T) {
	for _, tc := range []struct {
		name   string
		code   int
		reason string
	}{
		{"restart", websocket.CloseServiceRestart, "internal restart details"},
		{"preemption", websocket.CloseTryAgainLater, "session preempted by a newer connection"},
		{"busy", websocket.CloseTryAgainLater, "internal load details"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, client, provider, db := newSteeringTestSession(t)
			result := runResponsesWebSocketLifetimeTest(t, s, nil, nil)
			readSteeringFrame(t, provider)
			relayLifetimeEvent(t, provider, client, `{"type":"response.created","response":{"id":"resp_1"}}`)
			require.NoError(t, writeWebSocketClose(provider, tc.code, tc.reason))
			// A synthetic error event before the close would make this read succeed.
			require.NoError(t, client.SetReadDeadline(time.Now().Add(3*time.Second)))
			_, _, err := client.ReadMessage()
			var closed *websocket.CloseError
			require.ErrorAs(t, err, &closed)
			require.Equal(t, tc.code, closed.Code)
			require.NotContains(t, closed.Text, "internal")
			if tc.name == "preemption" {
				require.Equal(t, tc.reason, closed.Text)
			}
			requireResponsesWebSocketFinished(t, result)
			require.Eventually(t, func() bool {
				var user model.User
				var token model.Token
				return db.First(&user, 1).Error == nil && db.First(&token, 1).Error == nil &&
					user.Quota == steeringTestQuota && token.RemainQuota == steeringTestQuota
			}, 3*time.Second, 10*time.Millisecond)
			var logs []model.Log
			require.NoError(t, db.Find(&logs).Error)
			require.Len(t, logs, 1)
			require.Equal(t, "stream_interrupted", logs[0].Status)
			require.Zero(t, logs[0].Quota)
		})
	}
}
