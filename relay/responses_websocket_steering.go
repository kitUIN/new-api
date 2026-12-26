package relay

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/types"
)

// Only the current (or most recently completed) response can be steered on
// this single-active-response relay. Keep its original request settings for
// automatic successors, without retaining the entire conversation history.
type responsesWebSocketSteering struct {
	request         *dto.OpenAIResponsesWebSocketEvent
	reasoningEffort string
	autoEffort      bool
	responseID      string
	pending         []dto.OpenAIResponsesWebSocketSteer
	images          wsImageLeases // One per pending native steer, including nil for text.
	waitingForInput bool
}

func (s *responsesWebSocketSession) handleSteer(data []byte) *types.NewAPIError {
	event, err := dto.ParseOpenAIResponsesWebSocketSteerEvent(data)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	if s.steering.request == nil || event.PreviousResponseID != s.steering.responseID {
		return types.NewErrorWithStatusCode(errors.New("response.steer must target the latest response.created on this connection"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	// Bound unacknowledged submissions as well as accepted input. The upstream
	// may enforce a smaller limit and return response.steer.failed normally.
	pendingBytes := len(event.Input)
	for _, pending := range s.steering.pending {
		pendingBytes += len(pending.Input)
	}
	if len(s.steering.pending) >= 128 || int64(pendingBytes) > constant.ResponsesWebSocketMessageLimit() {
		return types.NewErrorWithStatusCode(errors.New("too much pending steering input on this connection"), types.ErrorCodeInvalidRequest, http.StatusTooManyRequests, types.ErrOptionWithSkipRetry())
	}
	request := &dto.OpenAIResponsesRequest{Input: event.Input}
	if apiErr := checkResponsesWebSocketSensitive(s.c, request.GetTokenCountMeta()); apiErr != nil {
		return apiErr
	}
	steer := dto.OpenAIResponsesWebSocketSteer{
		PreviousResponseID: event.PreviousResponseID,
		Input:              event.Input,
	}
	if s.sse != nil {
		steer.ID = "steer_" + common.GetUUID()
		if err := s.writeSSESteer("response.steer.accepted", steer, nil); err != nil {
			return types.NewError(err, types.ErrorCodeBadResponse)
		}
		s.steering.pending = append(s.steering.pending, steer)
		// A steer can race the terminal frame, or arrive during client tool work.
		if s.round == nil {
			if err := s.advanceSSESteering([]dto.OpenAIResponsesWebSocketSteer{steer}); err != nil {
				return types.NewError(err, types.ErrorCodeBadResponse)
			}
		}
		return nil
	}
	payload, release, _ := channel.RewriteResponsesWebSocketImages(s.connectionInfo, data)
	if _, err := channel.WriteResponsesWebSocketFrame(s.upstream, payload, s.connectionInfo.ResponsesWebSocketDeflate); err != nil {
		if release != nil {
			release()
		}
		return types.NewErrorWithStatusCode(err, types.ErrorCodeChannelResponsesWebSocketDialFailed, http.StatusBadGateway)
	}
	s.steering.pending = append(s.steering.pending, steer)
	s.steering.images = append(s.steering.images, release)
	return nil
}

func (s *responsesWebSocketSession) observeSteeringEvent(event dto.OpenAIResponsesWebSocketServerEvent) {
	if event.Steer == nil || event.Steer.PreviousResponseID != s.steering.responseID {
		return
	}
	switch event.Type {
	case "response.steer.accepted":
		if event.Steer.ID == "" {
			return
		}
		for _, pending := range s.steering.pending {
			if pending.ID == event.Steer.ID {
				return
			}
		}
		for i := range s.steering.pending {
			if s.steering.pending[i].ID == "" {
				s.steering.pending[i].ID = event.Steer.ID
				return
			}
		}
	case "response.steer.pending":
		if event.Reason == "waiting_for_required_input" {
			s.steering.waitingForInput = true
		}
	case "response.steer.failed":
		for i, pending := range s.steering.pending {
			if pending.ID == event.Steer.ID {
				// Pre-acceptance failures have no ID; acknowledgements for
				// submissions to the same response arrive in submission order.
				if release := s.steering.images[i]; release != nil {
					release()
				}
				s.steering.images = slices.Delete(s.steering.images, i, i+1)
				s.steering.pending = slices.Delete(s.steering.pending, i, i+1)
				return
			}
		}
	}
}

func (s *responsesWebSocketSteering) continuationInput(extra json.RawMessage, history ...json.RawMessage) (json.RawMessage, error) {
	var input []json.RawMessage
	for _, raw := range history {
		if len(raw) == 0 || common.GetJsonType(raw) == "null" {
			continue
		}
		items, err := dto.ResponsesInputItems(raw)
		if err != nil {
			return nil, err
		}
		input = append(input, items...)
	}
	for _, pending := range s.pending {
		items, err := dto.ResponsesWebSocketInputItems(pending.Input)
		if err != nil {
			return nil, err
		}
		input = append(input, items...)
	}
	if len(extra) > 0 {
		items, err := dto.ResponsesWebSocketInputItems(extra)
		if err != nil {
			return nil, err
		}
		input = append(input, items...)
	}
	return common.Marshal(input)
}

func (s *responsesWebSocketSession) observeResponseCreated(event dto.ResponsesStreamResponse) *types.NewAPIError {
	if event.Type != "response.created" || event.Response == nil || event.Response.ID == "" {
		return nil
	}
	if s.round != nil {
		if s.steering.responseID != "" && s.steering.responseID != event.Response.ID {
			return types.NewError(errors.New("upstream started overlapping Responses WebSocket responses"), types.ErrorCodeBadResponse)
		}
	} else {
		if s.steering.request == nil || len(s.steering.pending) == 0 {
			return types.NewError(errors.New("upstream started an unexpected Responses WebSocket response"), types.ErrorCodeBadResponse)
		}
		var parentID string
		_ = common.Unmarshal(event.Response.PreviousResponseID, &parentID)
		if parentID != "" && parentID != s.steering.responseID {
			return types.NewError(errors.New("upstream steering continuation has an unexpected previous_response_id"), types.ErrorCodeBadResponse)
		}
		request, err := common.DeepCopy(s.steering.request)
		if err != nil {
			return types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
		}
		request.PreviousResponseID = s.steering.responseID
		request.Generate = nil
		request.Input, err = s.steering.continuationInput(nil)
		if err != nil {
			return types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
		}
		raw, err := common.Marshal(request)
		if err != nil {
			return types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
		}
		// The server has already created the successor: initialize a fresh
		// billing session, never send a second response.create upstream. If
		// admission fails, the caller closes both sockets immediately.
		if _, apiErr := s.startRound(request, raw, false); apiErr != nil {
			return apiErr
		}
		// No new request is sent for an automatic successor. Its measurable
		// upstream interval starts when we admit response.created locally.
		s.round.MarkUpstreamRequestStart()
	}
	s.steering.responseID = event.Response.ID
	return nil
}

func responsesWebSocketNeedsClientInput(response *dto.OpenAIResponsesResponse) bool {
	if response == nil {
		return false
	}
	for _, item := range response.Output {
		if responsesRequiredInputType(item.Type) != "" {
			return true
		}
	}
	return false
}

func responsesRequiredInputType(kind string) string {
	switch kind {
	case "function_call", "custom_tool_call", "computer_call", "local_shell_call", "shell_call", "apply_patch_call":
		return kind + "_output"
	case "mcp_approval_request":
		return "mcp_approval_response"
	}
	return ""
}
