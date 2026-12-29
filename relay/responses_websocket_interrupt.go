package relay

import (
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/types"
	"github.com/gorilla/websocket"
)

func (s *responsesWebSocketSession) handleInterrupt(data []byte) *types.NewAPIError {
	event, err := dto.ParseOpenAIResponsesWebSocketInterruptEvent(data)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	switch {
	case event.ResponseID != s.steering.responseID:
		return s.replyInterrupt(event.ResponseID, "response_not_active")
	case s.round == nil:
		// Completion won the race. A generic error here would be read by
		// the next create on this socket. Acknowledge the no-op locally.
		return s.replyInterrupt(event.ResponseID, "")
	case s.sse != nil:
		// A streaming POST has no control channel. Keep draining its real
		// terminal and usage instead of fabricating a cancelled response.
		return s.replyInterrupt(event.ResponseID, "interrupt_not_supported")
	}

	// Forward only the validated control fields. The upstream terminal,
	// not the acknowledgement, owns settlement and release of the round.
	payload, err := common.Marshal(event)
	if err != nil {
		return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}
	if _, err := channel.WriteResponsesWebSocketFrame(s.upstream, payload, s.connectionInfo.ResponsesWebSocketDeflate); err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeChannelResponsesWebSocketDialFailed, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	return nil
}

func (s *responsesWebSocketSession) replyInterrupt(id, failure string) *types.NewAPIError {
	reply := map[string]any{"type": "response.interrupt.accepted", "response_id": id}
	if failure != "" {
		reply["type"] = "response.interrupt.failed"
		reply["error"] = map[string]string{"code": failure, "message": "Cannot interrupt this response"}
	}
	if s.sse != nil {
		reply["sequence_number"] = s.sse.nextSequence
	}
	payload, err := common.Marshal(reply)
	if err != nil {
		return types.NewError(err, types.ErrorCodeBadResponse)
	}
	if s.sse != nil {
		s.sse.inserted = true
		err = s.writeSSEFrame(payload)
	} else {
		_ = s.client.SetWriteDeadline(time.Now().Add(10 * time.Second))
		err = s.client.WriteMessage(websocket.TextMessage, payload)
	}
	if err != nil {
		return types.NewError(err, types.ErrorCodeBadResponse)
	}
	return nil
}
