package channel

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/google/uuid"
)

var codexIdentityFields = map[string]string{
	"session_id": "session", "session-id": "session", "conversation_id": "session", "conversation-id": "session",
	"x-session-id": "session", "x-conversation-id": "session",
	"thread_id": "thread", "thread-id": "thread", "turn_id": "turn", "turn-id": "turn",
	"installation_id": "installation", "x-codex-installation-id": "installation",
	"window_id": "window", "x-codex-window-id": "window", "x-client-request-id": "request",
}

// Use the stable local account ID, never a rotating access token. Transform
// only the outbound copy, after routing and header overrides are resolved.
func codexScopedID(info *relaycommon.RelayInfo, kind, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	key := fmt.Sprintf("codex/v1/%d/%d/%d/%s/%s", info.UserId, info.TokenId, info.OpenAIAccountID, kind, value)
	return uuid.NewHash(sha256.New(), uuid.NameSpaceURL, []byte(key), 8).String()
}

func scopeCodexMetadata(info *relaycommon.RelayInfo, raw []byte, nested bool) ([]byte, error) {
	var meta map[string]json.RawMessage
	if err := common.Unmarshal(raw, &meta); err != nil || meta == nil {
		return nil, fmt.Errorf("invalid Codex metadata")
	}
	for key, data := range meta {
		field := strings.ToLower(key)
		kind := codexIdentityFields[field]
		if kind == "" && (nested || field != codexTurnField) {
			continue
		}
		if common.GetJsonType(data) == "null" {
			continue
		}
		var value string
		if common.Unmarshal(data, &value) != nil {
			return nil, fmt.Errorf("invalid Codex metadata field %s", field)
		}
		if kind != "" {
			value = codexScopedID(info, kind, value)
		} else if value != "" {
			inner, err := scopeCodexMetadata(info, []byte(value), true)
			if err != nil {
				return nil, err
			}
			value = string(inner)
		}
		meta[key], _ = common.Marshal(value)
	}
	return common.Marshal(meta)
}

func scopeCodexHeaders(info *relaycommon.RelayInfo, headers http.Header) {
	if info.OpenAIAccountID == 0 {
		return
	}
	for field, kind := range codexIdentityFields {
		if raw := headers.Get(field); raw != "" {
			headers.Set(field, codexScopedID(info, kind, raw))
		}
	}
	if info.CodexSessionID != "" {
		for _, field := range []string{"session_id", "conversation_id"} {
			if headers.Get(field) == "" {
				headers.Set(field, info.CodexSessionID)
			}
		}
	}
	if raw := headers.Get(codexTurnHeader); raw != "" {
		if scoped, err := scopeCodexMetadata(info, []byte(raw), true); err == nil {
			headers.Set(codexTurnHeader, string(scoped))
		} else {
			headers.Del(codexTurnHeader)
		}
	}
	// The opaque upstream state cannot be attributed to the selected account.
	headers.Del("X-Codex-Turn-State")
}
