package channel

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// CodexOutput keeps bounded, per-round evidence for missing output fields.
type CodexOutput struct {
	wsOutputItems
	messages     map[int]*codexText
	calls        map[int]*codexFunction
	callIndexes  map[string]int
	synthesized  bool
	bytes, parts int
	progressive  dto.Usage
}

type codexText struct {
	id       string
	contents map[int]*codexPart
}

type codexPart struct {
	strings.Builder
	refusal bool
}

type codexFunction struct {
	id    string
	added json.RawMessage
	args  strings.Builder
	done  bool
}

func (o *CodexOutput) Observe(raw []byte, event dto.ResponsesStreamResponse, limit int) {
	o.observeBounded(raw, event, limit)
	if o.overflow {
		return
	}
	idx, part := 0, 0
	if event.OutputIndex != nil {
		idx = *event.OutputIndex
	}
	if event.ContentIndex != nil {
		part = *event.ContentIndex
	}
	if idx < 0 || part < 0 {
		return
	}
	switch event.Type {
	case "response.incomplete":
		if event.Response != nil && event.Response.IncompleteDetails != nil && event.Response.IncompleteDetails.Reason == "interrupted" {
			// discard_partial_items leaves completed output_item.done items
			// intact. Never recreate discarded text or calls from their deltas.
			o.messages, o.calls, o.callIndexes = nil, nil, nil
		}
	case dto.ResponsesOutputTypeItemAdded, "response.function_call_arguments.delta", "response.function_call_arguments.done":
		o.observeFunction(raw, event, idx)
		if o.bytes > limit || len(o.calls) > maxResponsesHistoryItems {
			o.overflow = true
			o.calls = nil
			o.callIndexes = nil
		}
		return
	case "response.output_text.delta", "response.refusal.delta":
		if o.indexed[idx] == nil {
			o.observeText(idx, part, event.ItemID, event.Delta, event.Type == "response.refusal.delta", false, limit)
		}
	case dto.ResponsesOutputTypeItemDone:
		// Some streams send only a completed message, followed by an empty
		// placeholder for the same item in the final output array.
		if event.OutputIndex == nil || event.Item == nil || event.Item.Type != "message" {
			return
		}
		for p, content := range event.Item.Content {
			switch content.Type {
			case "output_text":
				o.observeText(idx, p, event.Item.ID, content.Text, false, true, limit)
			case "refusal":
				o.observeText(idx, p, event.Item.ID, content.Refusal, true, true, limit)
			}
		}
	}
}

func (o *CodexOutput) observeText(idx, part int, id, value string, refusal, complete bool, limit int) {
	if o.overflow || value == "" || (complete && strings.TrimSpace(value) == "") {
		return
	}
	if o.messages == nil {
		o.messages = make(map[int]*codexText)
	}
	m := o.messages[idx]
	if m == nil {
		m = &codexText{contents: make(map[int]*codexPart)}
		o.messages[idx] = m
	}
	if m.id != "" && id != "" && m.id != id {
		return
	}
	if m.id == "" {
		m.id = id
		o.bytes += len(id)
	}
	b := m.contents[part]
	if b == nil {
		b = &codexPart{refusal: refusal}
		m.contents[part] = b
		o.parts++
	}
	if complete {
		if b.refusal == refusal && b.String() == value {
			return
		}
		o.bytes -= b.Len()
		b.Reset()
		b.refusal = refusal
	} else if b.refusal != refusal {
		return
	}
	o.bytes += len(value)
	if o.bytes > limit || o.parts > maxResponsesHistoryItems {
		o.messages = nil
		o.overflow = true
		return
	}
	b.WriteString(value)
}

func (o *CodexOutput) observeFunction(raw []byte, e dto.ResponsesStreamResponse, idx int) {
	id := e.ItemID
	if e.Type == dto.ResponsesOutputTypeItemAdded {
		if e.Item == nil || e.Item.Type != "function_call" {
			return
		}
		id = e.Item.ID
	} else if e.OutputIndex == nil && id != "" {
		if i, ok := o.callIndexes[id]; ok {
			idx = i
		}
	}
	if o.calls == nil {
		o.calls = make(map[int]*codexFunction)
		o.callIndexes = make(map[string]int)
	}
	call := o.calls[idx]
	if call == nil {
		call = &codexFunction{id: id}
		o.calls[idx] = call
		o.bytes += len(id)
		if id != "" {
			o.callIndexes[id] = idx
		}
	}
	if call.id != "" && id != "" && call.id != id {
		return
	}
	switch e.Type {
	case dto.ResponsesOutputTypeItemAdded:
		o.bytes -= len(call.added)
		call.added = []byte(gjson.GetBytes(raw, "item").Raw)
		o.bytes += len(call.added)
	case "response.function_call_arguments.delta":
		if !call.done {
			call.args.WriteString(e.Delta)
			o.bytes += len(e.Delta)
		}
	case "response.function_call_arguments.done":
		if args := gjson.GetBytes(raw, "arguments").Str; args != "" {
			o.bytes -= call.args.Len()
			call.args.Reset()
			call.args.WriteString(args)
			o.bytes += len(args)
		}
		call.done = true
	}
}

// Fill only absent text/arguments. Nonempty terminal values and provider
// extensions take precedence, including on mixed tool and text responses.
func (o *CodexOutput) fillItem(idx int, raw json.RawMessage) json.RawMessage {
	item := gjson.ParseBytes(raw)
	id := item.Get("id").Str
	switch item.Get("type").Str {
	case "function_call":
		call := o.calls[idx]
		if call == nil || (id != "" && call.id != "" && call.id != id) || call.args.Len() == 0 || strings.TrimSpace(item.Get("arguments").String()) != "" {
			return raw
		}
		updated, err := sjson.SetBytes(raw, "arguments", call.args.String())
		if err == nil {
			o.synthesized = true
			return updated
		}
	case "message":
		m := o.messages[idx]
		if m == nil || (id != "" && m.id != "" && m.id != id) {
			return raw
		}
		content := item.Get("content")
		var parts []json.RawMessage
		if content.Exists() && content.Type != gjson.Null && common.UnmarshalJsonStr(content.Raw, &parts) != nil {
			return raw
		}
		changed := false
		for _, p := range slices.Sorted(maps.Keys(m.contents)) {
			part := m.contents[p]
			kind, field := "output_text", "text"
			if part.refusal {
				kind, field = "refusal", "refusal"
			}
			if p >= len(parts) {
				value := map[string]any{"type": kind, field: part.String()}
				if !part.refusal {
					value["annotations"] = []any{}
				}
				added, err := common.Marshal(value)
				if err != nil {
					return raw
				}
				parts = append(parts, added)
				changed = true
				continue
			}
			existing := gjson.ParseBytes(parts[p])
			if existing.Get("type").Str != kind || strings.TrimSpace(existing.Get(field).Str) != "" {
				continue
			}
			updated, err := sjson.SetBytes(parts[p], field, part.String())
			if err != nil {
				return raw
			}
			parts[p] = updated
			changed = true
		}
		if changed {
			encoded, err := common.Marshal(parts)
			if err != nil {
				return raw
			}
			updated, err := sjson.SetRawBytes(raw, "content", encoded)
			if err == nil {
				o.synthesized = true
				return updated
			}
		}
	}
	return raw
}

// A terminal item may repeat the ID while omitting its completed payload.
// Only use evidence from the same product, never a different item at that index.
func (o *CodexOutput) supplementDoneItem(item gjson.Result, done json.RawMessage) json.RawMessage {
	raw := json.RawMessage(item.Raw)
	if len(done) == 0 {
		return raw
	}
	prev := gjson.ParseBytes(done)
	if prev.Get("type").Str != item.Get("type").Str || prev.Get("id").Str != item.Get("id").Str {
		return raw
	}
	var fields []string
	switch item.Get("type").Str {
	case "image_generation_call":
		if status := item.Get("status").Str; status != "" && status != "completed" {
			return raw
		}
		if status := prev.Get("status").Str; status != "" && status != "completed" {
			return raw
		}
		fields = []string{"result", "b64_json", "url", "quality", "size"}
	case "function_call":
		fields = []string{"arguments", "name", "call_id"}
	case "message":
		if len(item.Get("content").Array()) > 0 || len(prev.Get("content").Array()) == 0 {
			return raw
		}
		fields = []string{"content"}
	default:
		return raw
	}
	for _, field := range fields {
		from, to := prev.Get(field), item.Get(field)
		if !from.Exists() || from.Type == gjson.Null || (field != "content" && strings.TrimSpace(to.String()) != "") {
			continue
		}
		if updated, err := sjson.SetRawBytes(raw, field, []byte(from.Raw)); err == nil {
			raw = updated
			o.synthesized = true
		}
	}
	return raw
}

func (o *CodexOutput) Restore(data []byte, limit int) []byte {
	if o.overflow {
		return data
	}
	if len(o.indexed)+len(o.unindexed)+len(o.calls)+len(o.messages) == 0 {
		return data
	}
	if o.indexed == nil {
		o.indexed = make(map[int]json.RawMessage)
	}
	// An unindexed completed item cannot reliably be paired with a delta.
	if len(o.unindexed) == 0 {
		for idx, m := range o.messages {
			if o.indexed[idx] != nil {
				continue
			}
			item := map[string]string{"type": "message", "role": "assistant"}
			if m.id != "" {
				item["id"] = m.id
			}
			o.indexed[idx], _ = common.Marshal(item)
		}
		for idx, call := range o.calls {
			if o.indexed[idx] != nil || !call.done || len(call.added) == 0 || call.args.Len() == 0 {
				continue
			}
			o.indexed[idx], _ = sjson.SetBytes(call.added, "status", "completed")
		}
	}
	if len(o.indexed)+len(o.unindexed)+len(o.calls) == 0 {
		return data
	}
	// Merge by stable ID before falling back to position. Don't combine unrelated
	// products or reorder a complete terminal array.
	terminal := gjson.GetBytes(data, "response.output").Array()
	if len(terminal) > 0 {
		byID := make(map[string]int, len(o.indexed))
		for idx, item := range o.indexed {
			if id := gjson.GetBytes(item, "id").Str; id != "" {
				byID[id] = idx
			}
		}
		partial := len(terminal) < len(o.indexed) && len(o.unindexed) == 0
		positions := make([]int, len(terminal))
		for i, item := range terminal {
			idx := i
			if id := item.Get("id").Str; id != "" {
				if j, ok := byID[id]; ok {
					idx = j
				} else if gjson.GetBytes(o.indexed[i], "id").Str != "" {
					partial = false
				}
			}
			positions[i] = idx
			if o.indexed[idx] == nil || gjson.GetBytes(o.indexed[idx], "type").Str != item.Get("type").Str {
				partial = false
			}
		}
		done := o.indexed
		if !partial {
			o.indexed = make(map[int]json.RawMessage, len(terminal))
			o.unindexed = nil
		}
		for i, item := range terminal {
			idx := positions[i]
			raw := o.supplementDoneItem(item, done[idx])
			if !partial {
				idx = i
			}
			o.indexed[idx] = raw
		}
	}
	o.size = 0
	for _, item := range o.unindexed {
		o.size += len(item)
	}
	for idx, item := range o.indexed {
		o.indexed[idx] = o.fillItem(idx, item)
		o.size += len(o.indexed[idx])
		if o.size > limit {
			o.overflow = true
			return data
		}
	}
	if len(terminal) > 0 && len(terminal) == len(o.indexed) && !o.synthesized {
		return data
	}
	return o.restore(data, limit, nil)
}
