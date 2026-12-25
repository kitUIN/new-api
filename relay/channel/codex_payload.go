package channel

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel/codexprompts"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func normalizeCodexPayload(fields map[string]json.RawMessage, info *relaycommon.RelayInfo, ws, lite bool) error {
	compact := info.RelayMode == relayconstant.RelayModeResponsesCompact
	meta := fields["client_metadata"]
	modelName := gjson.ParseBytes(fields["model"]).Str
	// Read from the final outbound payload, after model mapping, tier policy and
	// channel parameter overrides. The original client hint may be stale.
	tier := strings.ToLower(strings.TrimSpace(gjson.ParseBytes(fields["service_tier"]).Str))
	if tier == "fast" {
		tier = "priority"
	}
	switch tier {
	case "priority", "flex", "ultrafast", "auto", "default", "scale":
		fields["service_tier"], _ = common.Marshal(tier)
	}
	info.CodexRoutingHint = codexRoutingHint(modelName, tier)
	info.CodexCompactionV2 = (&dto.OpenAIResponsesRequest{Input: fields["input"]}).HasCompactionTrigger()
	info.CodexSessionID = ""
	if strings.EqualFold(modelName, "gpt-5.3-codex-spark") {
		tools, removed, err := dto.FilterOpenAIResponsesImageGenerationTools(fields["tools"])
		if err != nil {
			return err
		}
		if removed {
			if len(tools) == 0 {
				delete(fields, "tools")
			} else {
				fields["tools"] = tools
			}
			if gjson.GetBytes(fields["tool_choice"], "type").Str == "image_generation" {
				delete(fields, "tool_choice")
			}
		}
	}
	if key := gjson.ParseBytes(fields["prompt_cache_key"]).Str; key != "" {
		info.CodexSessionID = codexScopedID(info, "session", key)
		fields["prompt_cache_key"], _ = common.Marshal(info.CodexSessionID)
	}
	if compact {
		if raw := fields["instructions"]; len(raw) == 0 || common.GetJsonType(raw) == "null" {
			fields["instructions"] = json.RawMessage(`""`)
		}
		for key := range fields {
			switch key {
			case "model", "instructions", "input", "tools", "parallel_tool_calls", "reasoning", "service_tier", "text", "previous_response_id":
			default:
				delete(fields, key)
			}
		}
		if len(gjson.ParseBytes(fields["tools"]).Array()) == 0 {
			delete(fields, "parallel_tool_calls")
		}
	} else {
		// Codex streams on both HTTP and response.create. The client's
		// response format is selected independently using info.IsStream.
		fields["stream"] = json.RawMessage("true")
		fields["store"] = json.RawMessage("false")
		if common.GetJsonType(fields["instructions"]) == "null" {
			delete(fields, "instructions")
		}
		// Only the Codex summary delivery option belongs on this upstream.
		if gjson.GetBytes(fields["stream_options"], "reasoning_summary_delivery").Str == "sequential_cutoff" {
			fields["stream_options"] = json.RawMessage(`{"reasoning_summary_delivery":"sequential_cutoff"}`)
		} else {
			delete(fields, "stream_options")
		}
		if len(meta) > 0 && common.GetJsonType(meta) != "null" {
			scoped, err := scopeCodexMetadata(info, meta, false)
			if err != nil {
				return err
			}
			fields["client_metadata"] = scoped
			if ws && strings.EqualFold(gjson.GetBytes(meta, constant.ResponsesLiteMetadataKey).Str, "true") {
				lite = true
			}
		}
		if lite {
			if err := normalizeCodexLite(fields); err != nil {
				return err
			}
		}
		if r := gjson.ParseBytes(fields["reasoning"]); r.IsObject() && len(r.Map()) != 0 {
			var include []string
			if raw := fields["include"]; len(raw) > 0 && common.Unmarshal(raw, &include) != nil {
				return errors.New("invalid Responses include")
			}
			if !slices.Contains(include, "reasoning.encrypted_content") {
				fields["include"], _ = common.Marshal(append(include, "reasoning.encrypted_content"))
			}
		}
	}
	hasParent := gjson.ParseBytes(fields["previous_response_id"]).Str != ""
	previous := !compact && !ws && hasParent
	instructions := gjson.ParseBytes(fields["instructions"])
	warmup := ws && gjson.ParseBytes(fields["generate"]).Type == gjson.False
	standalone := !compact && !warmup && !gjson.ParseBytes(fields["conversation"]).Exists()
	moveInstructions := standalone && instructions.Type == gjson.String && strings.TrimSpace(instructions.Str) != "" &&
		!(ws && hasParent) &&
		!common.UsesTurnScopedResponsesInstructions(modelName)
	// A full, unprefixed user request needs the model's base prompt. Do not
	// synthesize instructions for a warm-up, continuation or a custom policy.
	base := ""
	if standalone && !hasParent && (instructions.Type == gjson.Null || (instructions.Type == gjson.String && strings.TrimSpace(instructions.Str) == "")) {
		base = missingCodexBase(modelName, fields["input"])
	}
	if base == "" && !previous && !moveInstructions && !bytes.Contains(fields["input"], []byte("system")) && !bytes.Contains(fields["input"], []byte("internal_chat_message_metadata_passthrough")) && !bytes.Contains(fields["input"], []byte(`\u`)) {
		return nil
	}
	var input []json.RawMessage
	if err := common.Unmarshal(fields["input"], &input); err != nil {
		return errors.New("invalid Codex input")
	}
	changed, history := false, false
	for i, item := range input {
		role := gjson.GetBytes(item, "role").Str
		kind := gjson.GetBytes(item, "type").Str
		if role == "assistant" || strings.HasSuffix(kind, "_call") || kind == "compaction" {
			history = true
		}
		if gjson.GetBytes(item, "internal_chat_message_metadata_passthrough").Exists() {
			item, _ = sjson.DeleteBytes(item, "internal_chat_message_metadata_passthrough")
			changed = true
		}
		if role == "system" {
			item, _ = sjson.SetBytes(item, "role", "developer")
			if kind == "" {
				item, _ = sjson.SetBytes(item, "type", "message")
			}
			if text := gjson.GetBytes(item, "content"); text.Type == gjson.String {
				parts, _ := common.Marshal([]map[string]string{{"type": "input_text", "text": text.Str}})
				item, _ = sjson.SetRawBytes(item, "content", parts)
			}
			changed = true
		}
		input[i] = item
	}
	// Stateless OAuth HTTP cannot resolve a parent. Never silently discard the
	// only reference to prior turns when the client sent just a delta.
	if previous {
		if !history {
			return errors.New("Codex HTTP requires full history for previous_response_id; send the full input or use Responses WebSocket")
		}
		delete(fields, "previous_response_id")
	}
	if moveInstructions || base != "" {
		// Keep leading configuration/tool metadata ahead of developer guidance.
		at := 0
		for at < len(input) {
			t := gjson.GetBytes(input[at], "type").Str
			if t != "additional_tools" && t != "configuration_update" {
				break
			}
			at++
		}
		text := instructions.Str
		if base != "" {
			text = base
		}
		msg, err := common.Marshal(map[string]any{"role": "developer", "type": "message", "content": []map[string]string{{"type": "input_text", "text": text}}})
		if err != nil {
			return err
		}
		input = slices.Insert(input, at, json.RawMessage(msg))
		if moveInstructions && info.ChannelMeta != nil && len(info.ResponsesInstructionsEcho) == 0 {
			info.ResponsesInstructionsEcho = fields["instructions"]
		}
		delete(fields, "instructions")
		changed = true
	}
	if changed {
		data, err := common.Marshal(input)
		if err != nil {
			return err
		}
		fields["input"] = data
	}
	return nil
}

// Look only at the leading input, so a client-supplied developer policy
// (including Codex's own base prompt) can pass through without a second copy.
func missingCodexBase(model string, input []byte) string {
	var base string
	gjson.ParseBytes(input).ForEach(func(_, item gjson.Result) bool {
		switch item.Get("type").Str {
		case "additional_tools", "configuration_update":
			return true
		}
		if item.Get("role").Str == "user" {
			base = codexprompts.Base(model)
		}
		return false
	})
	return base
}

func normalizeCodexLite(fields map[string]json.RawMessage) error {
	if p := fields["parallel_tool_calls"]; len(p) > 0 && common.GetJsonType(p) != "boolean" {
		return errors.New("Lite requires a boolean parallel_tool_calls")
	}
	fields["parallel_tool_calls"] = json.RawMessage("false")
	var reasoning map[string]json.RawMessage
	if r := fields["reasoning"]; len(r) > 0 && common.Unmarshal(r, &reasoning) != nil {
		return errors.New("Lite requires a reasoning object")
	}
	if reasoning == nil {
		reasoning = make(map[string]json.RawMessage)
	}
	reasoning["context"] = json.RawMessage(`"all_turns"`)
	fields["reasoning"], _ = common.Marshal(reasoning)
	if len(fields["tools"]) == 0 {
		return nil
	}
	var tools, keep, namespaces []json.RawMessage
	if common.Unmarshal(fields["tools"], &tools) != nil {
		return errors.New("Lite requires a tools array")
	}
	for _, tool := range tools {
		if common.GetJsonType(tool) == "string" && strings.TrimSpace(gjson.ParseBytes(tool).Str) != "" {
			keep = append(keep, tool)
			continue
		}
		switch gjson.GetBytes(tool, "type").Str {
		case "namespace":
			namespaces = append(namespaces, tool)
		case "function", "custom", "tool_search":
			keep = append(keep, tool)
		default:
			return errors.New("unsupported top-level Responses Lite tool")
		}
	}
	if len(namespaces) == 0 {
		return nil
	}
	if len(keep) == 0 {
		delete(fields, "tools")
	} else {
		fields["tools"], _ = common.Marshal(keep)
	}
	var items []json.RawMessage
	if len(fields["input"]) > 0 && common.Unmarshal(fields["input"], &items) != nil {
		return errors.New("Lite requires an input array")
	}
	seen := make(map[string]json.RawMessage)
	at := len(items)
	for i, item := range items {
		kind := gjson.GetBytes(item, "type").Str
		if kind == "additional_tools" {
			var existing []json.RawMessage
			if common.Unmarshal([]byte(gjson.GetBytes(item, "tools").Raw), &existing) != nil {
				return errors.New("invalid additional_tools")
			}
			for _, tool := range existing {
				if gjson.GetBytes(tool, "type").Str == "namespace" {
					seen[gjson.GetBytes(tool, "name").Str] = tool
				}
			}
		}
		if at == len(items) && (gjson.GetBytes(item, "role").Str == "assistant" || kind == "reasoning" || strings.HasSuffix(kind, "_call") || strings.HasSuffix(kind, "_call_output") || kind == "compaction_trigger") {
			at = i
		}
	}
	if len(seen) > 0 {
		at = len(items)
		if at > 0 && gjson.GetBytes(items[at-1], "type").Str == "compaction_trigger" {
			at--
		}
	}
	var added []json.RawMessage
	for _, tool := range namespaces {
		name := gjson.GetBytes(tool, "name").Str
		if name == "" {
			return errors.New("Lite namespace must have a name")
		}
		if prev := seen[name]; prev != nil {
			if !bytes.Equal(prev, tool) {
				return errors.New("conflicting Lite namespace definitions")
			}
			continue
		}
		seen[name] = tool
		decl, err := common.Marshal(map[string]any{"type": "additional_tools", "role": "developer", "tools": []json.RawMessage{tool}})
		if err != nil {
			return err
		}
		added = append(added, decl)
	}
	if len(added) > 0 {
		data, err := common.Marshal(slices.Insert(items, at, added...))
		if err != nil {
			return err
		}
		fields["input"] = data
	}
	return nil
}
