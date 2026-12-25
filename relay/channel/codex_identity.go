package channel

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/google/uuid"
	"golang.org/x/net/http/httpguts"
)

var codexIdentityFields = map[string]string{
	// A root thread can also be its own session. Scope references with the
	// same namespace so equal IDs stay equal even in a child thread's metadata.
	"session_id": "session", "session-id": "session", "conversation_id": "session", "conversation-id": "session",
	"x-session-id": "session", "x-conversation-id": "session",
	"thread_id": "session", "thread-id": "session", "x-client-request-id": "session",
	"parent_thread_id": "session", "x-codex-parent-thread-id": "session", "forked_from_thread_id": "session",
	"turn_id": "turn", "turn-id": "turn", "parent_turn_id": "turn", "root_turn_id": "turn",
	"installation_id": "installation", "x-codex-installation-id": "installation",
	"window_id": "window", "x-codex-window-id": "window", "context_window_id": "context_window",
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
		if field == "x-codex-turn-state" {
			var state string
			if common.Unmarshal(data, &state) != nil || !service.OwnsCodexTurnState(info, state) {
				delete(meta, key)
			}
			continue
		}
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
	if state := headers.Get(codexTurnStateHeader); state != "" && service.OwnsCodexTurnState(info, state) {
		headers.Set(codexTurnStateHeader, state)
	} else {
		headers.Del(codexTurnStateHeader)
	}
}

const codexTurnStateHeader = "X-Codex-Turn-State"

func codexRoutingHint(model, tier string) string {
	model = strings.TrimSpace(model)
	if model == "" || strings.ContainsAny(model, ";=") || !httpguts.ValidHeaderFieldValue(model) {
		return ""
	}
	hint := "model=" + model
	tier = strings.ToLower(strings.TrimSpace(tier))
	switch tier {
	case "fast", "priority":
		hint += ";tier=priority"
	case "flex", "ultrafast":
		hint += ";tier=" + tier
	}
	return hint
}

// Managed headers are independent of prompt cache affinity. Server-owned
// identity and routing always use the selected account and effective payload.
func finalizeCodexHeaders(info *relaycommon.RelayInfo, h, inbound http.Header, ws bool) {
	if info.OpenAIAccountID <= 0 {
		return
	}
	service.ApplyCodexClientHeaders(h, inbound)
	h.Del("X-Codex-Routing-Hint")
	if info.RelayMode == relayconstant.RelayModeAlphaSearch {
		scopeCodexHeaders(info, h)
		return
	}
	if info.CodexRoutingHint != "" {
		h.Set("X-Codex-Routing-Hint", info.CodexRoutingHint)
	}
	for _, key := range []string{"Accept-Language", "X-Codex-Installation-Id", "X-Codex-Window-Id", codexTurnHeader, codexTurnStateHeader} {
		if value := inbound.Get(key); value != "" && h.Get(key) == "" {
			h.Set(key, value)
		}
	}
	if ws {
		h.Set("OpenAI-Beta", "responses_websockets=2026-02-06")
		for _, key := range []string{"Session-Id", "Thread-Id", "X-Client-Request-Id", "conversation_id"} {
			if value := inbound.Get(key); value != "" && h.Get(key) == "" {
				h.Set(key, value)
			}
		}
		for _, key := range []string{"Session-Id", "session_id", "conversation_id"} {
			if value := inbound.Get(key); value != "" {
				h.Set("session_id", value)
				break
			}
		}
	} else {
		h.Del("X-Client-Request-Id")
	}
	setCodexBetaFeatures(h, inbound, info.CodexCompactionV2)
	scopeCodexHeaders(info, h)
	if ws && inbound.Get("conversation_id") == "" {
		h.Del("conversation_id")
	}
}

func setCodexBetaFeatures(h, inbound http.Header, compaction bool) {
	const beta = "X-Codex-Beta-Features"
	const compact = "remote_compaction_v2"
	features := h.Values(beta)
	if len(features) == 0 || h.Get(beta) == inbound.Get(beta) {
		features = inbound.Values(beta)
	}
	var tokens []string
	hasCompact := false
	for _, value := range features {
		for _, token := range strings.Split(value, ",") {
			if token = strings.TrimSpace(token); token != "" {
				tokens = append(tokens, token)
				hasCompact = hasCompact || token == compact
			}
		}
	}
	if len(tokens) == 0 || (compaction && !hasCompact) {
		tokens = append(tokens, compact)
	}
	h.Set(beta, strings.Join(tokens, ","))
}
