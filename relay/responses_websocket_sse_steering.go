package relay

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gorilla/websocket"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Only the session loop mutates this state. A running SSE POST cannot accept
// more input, so the bridge queues steers until the provider settles the turn.
type responsesSSESteering struct {
	nextSequence int64
	inserted     bool
	extensions   []byte
	replay       bool
	output       json.RawMessage
	required     []map[string]string
}

func newResponsesSSESteering(round *relaycommon.RelayInfo, payload []byte) responsesSSESteering {
	state := responsesSSESteering{
		extensions: []byte("{}"),
		replay:     round.ResponsesWebSocketWarmup || round.ApiType == constant.APITypeCodex || round.ApiType == constant.APITypeGemini,
	}
	if round.ApiType == constant.APITypeGemini {
		return state
	}
	// Keep unknown Responses options without retaining a second copy of input.
	// Known options are converted again from the original client request.
	known := responsesRequestJSONFields()
	extensions := make(map[string]json.RawMessage)
	gjson.ParseBytes(payload).ForEach(func(key, value gjson.Result) bool {
		if key.Str == "store" && value.Type == gjson.False {
			state.replay = true
		} else if _, ok := known[key.Str]; !ok {
			extensions[key.Str] = json.RawMessage(value.Raw)
		}
		return true
	})
	if len(extensions) > 0 {
		state.extensions, _ = common.Marshal(extensions)
	}
	return state
}

// An unrelated create with the right parent must not consume queued steers.
func (b *responsesSSESteering) hasRequiredInput(input json.RawMessage) bool {
	if len(b.required) == 0 {
		return true
	}
	type key struct{ kind, id string }
	results := make(map[key]bool)
	gjson.ParseBytes(input).ForEach(func(_, item gjson.Result) bool {
		kind := item.Get("type").Str
		id := item.Get("call_id").Str
		if kind == "mcp_approval_response" {
			id = item.Get("approval_request_id").Str
		} else if id == "" {
			id = item.Get("id").Str
		}
		results[key{kind, id}] = true
		return true
	})
	for _, required := range b.required {
		id := required["call_id"]
		if required["type"] == "mcp_approval_response" {
			id = required["approval_request_id"]
		}
		if !results[key{required["type"], id}] {
			return false
		}
	}
	return true
}

func (b *responsesSSESteering) rememberOutput(output gjson.Result) {
	if !output.IsArray() {
		return
	}
	if b.replay {
		b.output = json.RawMessage(output.Raw)
	}
	output.ForEach(func(_, item gjson.Result) bool {
		kind := responsesRequiredInputType(item.Get("type").Str)
		if kind == "" {
			return true
		}
		required := map[string]string{"type": kind}
		if kind == "mcp_approval_response" {
			required["approval_request_id"] = item.Get("id").Str
		} else {
			required["call_id"] = item.Get("call_id").Str
			if required["call_id"] == "" {
				required["call_id"] = item.Get("id").Str
			}
		}
		if name := item.Get("name").Str; name != "" {
			required["name"] = name
		}
		b.required = append(b.required, required)
		return true
	})
}

// Increment sequence numbers only when an inserted bridge event would
// collide with an upstream event. Preserve providers' unnumbered frames.
func (s *responsesWebSocketSession) writeSSEFrame(data []byte) error {
	if seq := gjson.GetBytes(data, "sequence_number"); seq.Type == gjson.Number {
		if s.sse.inserted && seq.Int() < s.sse.nextSequence {
			updated, err := sjson.SetBytes(data, "sequence_number", s.sse.nextSequence)
			if err != nil {
				return err
			}
			data = updated
		} else {
			s.sse.nextSequence = seq.Int()
		}
	}
	s.sse.nextSequence++
	_ = s.client.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return s.client.WriteMessage(websocket.TextMessage, data)
}

func (s *responsesWebSocketSession) writeSSESteer(kind string, steer dto.OpenAIResponsesWebSocketSteer, apiErr *types.NewAPIError) error {
	event := map[string]any{"type": kind, "sequence_number": s.sse.nextSequence}
	if kind != "response.steer.failed" {
		steer.Input = nil
	}
	event["steer"] = steer
	switch kind {
	case "response.steer.pending":
		event["reason"] = "waiting_for_required_input"
		event["required_input"] = s.sse.required
	case "response.steer.failed":
		message := "could not continue the previous response"
		if apiErr != nil {
			message = types.LimitErrorMessageForResponse(apiErr.MaskSensitiveError())
			event["status"] = apiErr.StatusCode
		}
		event["error"] = map[string]string{"code": "successor_creation_failed", "message": message}
	}
	data, err := common.Marshal(event)
	if err != nil {
		return err
	}
	s.sse.inserted = true
	return s.writeSSEFrame(data)
}

func (s *responsesWebSocketSession) failSSESteering(pending []dto.OpenAIResponsesWebSocketSteer, apiErr *types.NewAPIError) error {
	for _, steer := range pending {
		if err := s.writeSSESteer("response.steer.failed", steer, apiErr); err != nil {
			return err
		}
	}
	return nil
}

// Merge before adapter conversion so the POST, sensitive-word checks, token
// estimate and billing expression all see the same steering input exactly once.
func (s *responsesWebSocketSession) mergeSSESteering(event *dto.OpenAIResponsesWebSocketEvent) error {
	if event.Generate != nil && !*event.Generate {
		return errors.New("pending steering requires a generating response.create")
	}
	if !s.sse.hasRequiredInput(event.Input) {
		return errors.New("pending steering requires the requested tool results or approvals")
	}
	parent := s.steering.request
	var history []json.RawMessage
	switch {
	case s.sse.warmupID == "" && len(parent.Conversation) > 0 && common.GetJsonType(parent.Conversation) != "null":
		event.Conversation = parent.Conversation
		event.PreviousResponseID = ""
	case s.sse.replay:
		if s.connectionInfo.OpenAIAccountID > 0 && s.sse.warmupID == "" && !service.OwnsCodexResponse(s.connectionInfo, s.steering.responseID) {
			return errors.New("previous_response_id is not available for this request")
		}
		// Stateless HTTP cannot resolve the WS parent. Keep the original
		// context (including any earlier HTTP parent) and raw output items.
		event.PreviousResponseID = parent.PreviousResponseID
		history = []json.RawMessage{parent.Input, s.sse.output}
	}
	input, err := s.steering.continuationInput(event.Input, history...)
	if err != nil {
		return err
	}
	if int64(len(input)) > constant.ResponsesWebSocketMessageLimit() {
		return errors.New("combined steering input exceeds WebSocket message limit")
	}
	event.Input = input
	return nil
}

// Called after delivering a successful terminal or accepting a late steer.
// Only newly queued steers need pending notifications during client tool work.
func (s *responsesWebSocketSession) advanceSSESteering(queued []dto.OpenAIResponsesWebSocketSteer) error {
	if len(queued) == 0 {
		return nil
	}
	if s.steering.waitingForInput {
		for _, steer := range queued {
			if err := s.writeSSESteer("response.steer.pending", steer, nil); err != nil {
				return err
			}
		}
		return nil
	}
	// startRound deep-copies the request before applying channel overrides.
	event := *s.steering.request
	event.PreviousResponseID = s.steering.responseID
	event.Input, event.Generate = nil, nil
	payload, apiErr := s.startRound(&event, s.sse.extensions, false)
	if apiErr == nil {
		apiErr = s.startSSE(payload)
	}
	if apiErr != nil {
		s.steering.pending = nil
		return s.failSSESteering(queued, apiErr)
	}
	return nil
}
