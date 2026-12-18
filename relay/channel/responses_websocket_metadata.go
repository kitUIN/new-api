package channel

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/tidwall/gjson"
)

const wsFrameMetadataHeader = "X-Responses-WebSocket-Turn-Metadata"
const codexTurnHeader = "X-Codex-Turn-Metadata"
const codexTurnField = "x-codex-turn-metadata"

// Each response.create must identify Lite even on a reused connection.
// With no header, native clients control the marker independently per turn.
func ApplyResponsesLiteMetadata(fields map[string]json.RawMessage) error {
	var metadata map[string]json.RawMessage
	if raw := fields["client_metadata"]; len(raw) > 0 && common.Unmarshal(raw, &metadata) != nil {
		return errors.New("Responses Lite requires client_metadata to be an object")
	}
	if metadata == nil {
		metadata = make(map[string]json.RawMessage)
	}
	metadata[constant.ResponsesLiteMetadataKey] = json.RawMessage(`"true"`)
	encoded, err := common.Marshal(metadata)
	if err != nil {
		return err
	}
	fields["client_metadata"] = encoded
	return nil
}

// Only telemetry may vary within a thread. Unknown fields, lane, client identity,
// session, installation and window IDs are all part of the lease key. Malformed
// metadata is opaque. Never write this comparison-only value back to the wire.
func wsTurnKey(raw string) (string, bool) {
	if raw == "" || len(raw) > 64<<10 {
		return raw, false
	}
	var m map[string]json.RawMessage
	if common.UnmarshalJsonStr(raw, &m) != nil || !wsStringID(m["thread_id"]) {
		return raw, false
	}
	delete(m, "turn_id")
	delete(m, "traceparent")
	delete(m, "tracestate")
	normalized, err := common.Marshal(m)
	if err != nil {
		return raw, false
	}
	return string(normalized), true
}

func wsStringID(raw json.RawMessage) bool {
	var s string
	return common.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) != ""
}

// A new handshake cannot be applied to an existing socket. Allow turn-only
// changes only when the current frame carries the same, fresh metadata. All
// other headers (including custom overrides) must match exactly.
func wsLeaseMetadata(headers http.Header, raw json.RawMessage) (http.Header, json.RawMessage, bool) {
	if raw == nil {
		if values := headers.Values(codexTurnHeader); len(values) == 1 {
			if key, ok := wsTurnKey(values[0]); ok {
				headers = headers.Clone()
				headers.Set(codexTurnHeader, key)
				return headers, nil, true
			}
		}
		return headers, nil, false
	}
	var m map[string]json.RawMessage
	if common.Unmarshal(raw, &m) != nil || m == nil {
		return headers, raw, false
	}
	var embedded string
	_ = common.Unmarshal(m[codexTurnField], &embedded)
	key, thread := wsTurnKey(embedded)
	if thread {
		if values := headers.Values(codexTurnHeader); len(values) == 1 && values[0] == embedded {
			headers = headers.Clone()
			headers.Set(codexTurnHeader, key)
		}
		m[codexTurnField], _ = common.Marshal(key)
	}
	delete(m, "traceparent")
	delete(m, "tracestate")
	if thread || wsStringID(m["thread_id"]) {
		thread = true
		delete(m, "turn_id")
	}
	normalized, err := common.Marshal(m)
	if err != nil {
		return headers, raw, false
	}
	return headers, normalized, thread
}

// Normalize only the server decorations of an encrypted reasoning replay.
// Unencrypted items, ciphertext, non-empty summaries and all unknown fields
// remain significant; an item must never vanish from the delta proof.
func wsNormalizeReasoning(m map[string]json.RawMessage) {
	for _, key := range []string{"summary", "content"} {
		switch string(m[key]) {
		case "[]", "null":
			delete(m, key)
		}
	}
}

func wsIsSealedReasoning(item gjson.Result) bool {
	return item.Get("type").Str == "reasoning" && item.Get("encrypted_content").Str != ""
}

// A header-only Codex client has no per-turn field. Only a peer explicitly
// accepting that projection may reuse a handshake whose turn ID has changed.
// Use the final, allowed upstream header, never the unfiltered client header.
func marshalWSFrame(fields map[string]json.RawMessage, cached *idleResponsesSocket, headers http.Header) ([]byte, error) {
	if fields["client_metadata"] == nil {
		// Leave header-only clients header-only for lease matching. Project
		// both headers together when a cached socket accepts turn metadata.
		var metadata map[string]string
		if cached != nil && cached.frameMetadata {
			if values := headers.Values(codexTurnHeader); len(values) == 1 {
				if _, ok := wsTurnKey(values[0]); ok {
					metadata = map[string]string{codexTurnField: values[0]}
				}
			}
		}
		if strings.EqualFold(strings.TrimSpace(headers.Get(constant.ResponsesLiteHeader)), "true") {
			if metadata == nil {
				metadata = make(map[string]string)
			}
			metadata[constant.ResponsesLiteMetadataKey] = "true"
		}
		if metadata != nil {
			fields["client_metadata"], _ = common.Marshal(metadata)
			defer delete(fields, "client_metadata")
		}
	}
	return common.Marshal(fields)
}
