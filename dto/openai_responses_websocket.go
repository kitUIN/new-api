package dto

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

const (
	OpenAIResponsesWebSocketEventTypeCreate    = "response.create"
	OpenAIResponsesWebSocketEventTypeSteer     = "response.steer"
	OpenAIResponsesWebSocketEventTypeInterrupt = "response.interrupt"
)

var ErrResponsesWebSocketCreateRequired = fmt.Errorf("event type must be %q", OpenAIResponsesWebSocketEventTypeCreate)
var ErrResponsesWebSocketCreateTimeout = fmt.Errorf("timed out waiting for the complete first %s event. Reconnect and resend the request", OpenAIResponsesWebSocketEventTypeCreate)

// Interrupts control one response on the existing connection. Never merge
// request parameters, model overrides or input into this frame.
type OpenAIResponsesWebSocketInterruptEvent struct {
	Type       string `json:"type"`
	ResponseID string `json:"response_id"`
	Mode       string `json:"mode"`
}

func ParseOpenAIResponsesWebSocketInterruptEvent(data []byte) (*OpenAIResponsesWebSocketInterruptEvent, error) {
	var fields map[string]string
	if err := common.Unmarshal(data, &fields); err != nil {
		return nil, fmt.Errorf("invalid interrupt event: %w", err)
	}
	if len(fields) != 3 || fields["type"] != OpenAIResponsesWebSocketEventTypeInterrupt ||
		strings.TrimSpace(fields["response_id"]) == "" || fields["mode"] != "discard_partial_items" {
		return nil, fmt.Errorf("interrupt requires only type, response_id and mode discard_partial_items")
	}
	return &OpenAIResponsesWebSocketInterruptEvent{
		Type: fields["type"], ResponseID: fields["response_id"], Mode: fields["mode"],
	}, nil
}

// Steering is a control event, not a new create request. In particular, it
// must not acquire a model, stream_id or channel parameter overrides.
type OpenAIResponsesWebSocketSteerEvent struct {
	Type               string          `json:"type"`
	PreviousResponseID string          `json:"previous_response_id"`
	Input              json.RawMessage `json:"input"`
}

type OpenAIResponsesWebSocketSteer struct {
	ID                 string          `json:"id,omitempty"`
	PreviousResponseID string          `json:"previous_response_id"`
	Input              json.RawMessage `json:"input,omitempty"`
}

type OpenAIResponsesWebSocketServerEvent struct {
	ResponsesStreamResponse
	Steer  *OpenAIResponsesWebSocketSteer `json:"steer,omitempty"`
	Reason string                         `json:"reason,omitempty"`
}

func ParseOpenAIResponsesWebSocketSteerEvent(data []byte) (*OpenAIResponsesWebSocketSteerEvent, error) {
	var fields map[string]json.RawMessage
	if err := common.Unmarshal(data, &fields); err != nil {
		return nil, fmt.Errorf("invalid response.steer event: %w", err)
	}
	for key := range fields {
		if key != "type" && key != "previous_response_id" && key != "input" {
			return nil, fmt.Errorf("response.steer does not support field %q", key)
		}
	}
	var event OpenAIResponsesWebSocketSteerEvent
	if err := common.Unmarshal(data, &event); err != nil {
		return nil, fmt.Errorf("invalid response.steer event: %w", err)
	}
	if event.Type != OpenAIResponsesWebSocketEventTypeSteer || strings.TrimSpace(event.PreviousResponseID) == "" {
		return nil, fmt.Errorf("response.steer requires type and previous_response_id")
	}
	if _, err := ResponsesWebSocketInputItems(event.Input); err != nil {
		return nil, err
	}
	if common.GetJsonType(event.Input) == "array" {
		var messages []map[string]json.RawMessage
		if err := common.Unmarshal(event.Input, &messages); err != nil || len(messages) == 0 {
			return nil, fmt.Errorf("response.steer input must be a string or a nonempty array of user messages")
		}
		for _, message := range messages {
			for key := range message {
				if key != "type" && key != "role" && key != "content" {
					return nil, fmt.Errorf("response.steer message does not support field %q", key)
				}
			}
			var role, messageType string
			_ = common.Unmarshal(message["role"], &role)
			if rawType, ok := message["type"]; ok {
				if err := common.Unmarshal(rawType, &messageType); err != nil || messageType != "message" {
					return nil, fmt.Errorf("response.steer input only supports user messages")
				}
			}
			if role != "user" {
				return nil, fmt.Errorf("response.steer input only supports user messages")
			}
			switch common.GetJsonType(message["content"]) {
			case "string":
			case "array":
				var parts []struct {
					Type string `json:"type"`
				}
				if err := common.Unmarshal(message["content"], &parts); err != nil {
					return nil, fmt.Errorf("invalid response.steer message content")
				}
				for _, part := range parts {
					if part.Type != "input_text" && part.Type != "input_image" && part.Type != "input_file" {
						return nil, fmt.Errorf("unsupported response.steer content type %q", part.Type)
					}
				}
			default:
				return nil, fmt.Errorf("response.steer message content must be a string or an array")
			}
		}
	}
	return &event, nil
}

// ResponsesWebSocketInputItems normalizes steering for billing and SSE
// continuation. Native WS providers already hold the accepted input.
func ResponsesWebSocketInputItems(input json.RawMessage) ([]json.RawMessage, error) {
	return ResponsesInputItems(input)
}

// OpenAIResponsesWebSocketEvent is a Responses request plus the WebSocket
// envelope fields. Pointer scalars preserve explicit false and zero values.
type OpenAIResponsesWebSocketEvent struct {
	OpenAIResponsesRequest
	Type     string  `json:"type"`
	Generate *bool   `json:"generate,omitempty"`
	StreamID *string `json:"stream_id,omitempty"`
}

func ParseOpenAIResponsesWebSocketEvent(data []byte) (*OpenAIResponsesWebSocketEvent, error) {
	var event OpenAIResponsesWebSocketEvent
	if err := common.Unmarshal(data, &event); err != nil {
		return nil, fmt.Errorf("invalid response.create event: %w", err)
	}
	if strings.TrimSpace(event.Type) != OpenAIResponsesWebSocketEventTypeCreate {
		return nil, ErrResponsesWebSocketCreateRequired
	}
	return &event, nil
}

func HasOpenAIResponsesWebSocketBackground(data []byte) (bool, error) {
	var envelope map[string]json.RawMessage
	if err := common.Unmarshal(data, &envelope); err != nil {
		return false, err
	}
	raw, ok := envelope["background"]
	if !ok {
		return false, nil
	}
	var background bool
	if err := common.Unmarshal(raw, &background); err != nil {
		return false, fmt.Errorf("background must be a boolean")
	}
	return true, nil
}

type OpenAIResponsesWebSocketErrorEvent struct {
	Type   string `json:"type"`
	Status int    `json:"status"`
	Error  struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func NewOpenAIResponsesWebSocketErrorEvent(status int, code, message string) OpenAIResponsesWebSocketErrorEvent {
	event := OpenAIResponsesWebSocketErrorEvent{Type: "error", Status: status}
	event.Error.Code = code
	event.Error.Message = message
	return event
}
