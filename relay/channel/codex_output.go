package channel

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/tidwall/gjson"
)

// CodexOutput keeps raw completed items. Only synthesize text for output
// indices for which the server never sent a completed item.
type CodexOutput struct {
	wsOutputItems
	messages     map[int]*codexText
	bytes, parts int
}

type codexText struct {
	id       string
	contents map[int]*strings.Builder
}

func (o *CodexOutput) Observe(raw []byte, event dto.ResponsesStreamResponse, limit int) {
	o.observeBounded(raw, event, limit)
	if o.overflow || event.Type != "response.output_text.delta" || event.Delta == "" {
		return
	}
	idx, part := 0, 0
	if event.OutputIndex != nil {
		idx = *event.OutputIndex
	}
	if event.ContentIndex != nil {
		part = *event.ContentIndex
	}
	if idx < 0 || part < 0 || o.indexed[idx] != nil {
		return
	}
	if o.messages == nil {
		o.messages = make(map[int]*codexText)
	}
	m := o.messages[idx]
	if m == nil {
		m = &codexText{id: event.ItemID, contents: make(map[int]*strings.Builder)}
		o.messages[idx] = m
		o.bytes += len(event.ItemID)
	}
	b := m.contents[part]
	if b == nil {
		b = &strings.Builder{}
		m.contents[part] = b
		o.parts++
	}
	o.bytes += len(event.Delta)
	if o.bytes > limit || o.parts > maxResponsesHistoryItems {
		o.messages = nil
		o.overflow = true
		return
	}
	b.WriteString(event.Delta)
}

func (o *CodexOutput) Restore(data []byte, limit int) []byte {
	if o.overflow || len(gjson.GetBytes(data, "response.output").Array()) != 0 {
		return data
	}
	// Unindexed items cannot be reliably paired with a delta.
	if len(o.unindexed) == 0 {
		for i, m := range o.messages {
			if o.indexed[i] != nil {
				continue
			}
			parts := make([]map[string]any, 0, len(m.contents))
			for _, p := range slices.Sorted(maps.Keys(m.contents)) {
				parts = append(parts, map[string]any{"type": "output_text", "text": m.contents[p].String(), "annotations": []any{}})
			}
			item := map[string]any{"type": "message", "role": "assistant", "content": parts}
			if m.id != "" {
				item["id"] = m.id
			}
			raw, err := common.Marshal(item)
			if err != nil || o.size+len(raw) > limit {
				o.overflow = true
				return data
			}
			if o.indexed == nil {
				o.indexed = make(map[int]json.RawMessage)
			}
			o.indexed[i] = raw
			o.size += len(raw)
		}
	}
	return o.restore(data, limit, nil)
}
