package channel

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/tidwall/sjson"
)

// Some WS providers send complete items only in output_item.done. Keep the
// original JSON for this turn so reasoning, image results and extensions survive.
type wsOutputItems struct {
	indexed   map[int]json.RawMessage
	unindexed []json.RawMessage
	maxIndex  int
	size      int
	overflow  bool
}

func (o *wsOutputItems) observe(data []byte, event dto.ResponsesStreamResponse) {
	o.observeBounded(data, event, int(constant.ResponsesWebSocketMessageLimit()))
}

func (o *wsOutputItems) observeBounded(data []byte, event dto.ResponsesStreamResponse, limit int) {
	if o.overflow {
		return
	}
	// A delta or added event can reveal a missing final item.
	if event.OutputIndex != nil {
		if *event.OutputIndex < 0 {
			return
		}
		o.maxIndex = max(o.maxIndex, *event.OutputIndex)
	}
	if event.Type != dto.ResponsesOutputTypeItemDone || event.Item == nil || event.Item.Type == "" {
		return
	}
	var done struct {
		Item json.RawMessage `json:"item"`
	}
	if common.Unmarshal(data, &done) != nil {
		return
	}
	if event.OutputIndex == nil {
		o.unindexed = append(o.unindexed, done.Item)
	} else {
		if o.indexed == nil {
			o.indexed = make(map[int]json.RawMessage)
		}
		index := *event.OutputIndex
		o.size -= len(o.indexed[index])
		o.indexed[index] = done.Item
	}
	o.size += len(done.Item)
	// Bound cumulative storage even when every individual frame fits.
	if o.size > limit || len(o.indexed)+len(o.unindexed) > maxResponsesHistoryItems {
		*o = wsOutputItems{overflow: true}
	}
}

func (b *responsesWebSocketBody) restoreOutput(data []byte) []byte {
	limit := int(constant.ResponsesWebSocketMessageLimit())
	if b.info.IsStream {
		limit = min(limit, helper.StreamScannerBufferSize()-len("data: \n"))
	}
	if len(b.output.messages) > 0 {
		for index := range b.output.messages {
			if b.output.indexed[index] == nil {
				if b.turn != nil {
					b.turn.count = 0 // synthesized content cannot prove an exact prefix
				}
				return b.output.Restore(data, limit)
			}
		}
	}
	return b.output.restore(data, limit, b.turn)
}

func (o *wsOutputItems) restore(data []byte, limit int, turn *wsContinuation) []byte {
	if o.size == 0 {
		return data
	}
	// The compact terminal can replace at most four bytes (null). Avoid
	// building a second large image payload when it cannot possibly fit.
	if len(data)+o.size-len("null") > limit {
		return data
	}
	items := make([]json.RawMessage, 0, len(o.indexed)+len(o.unindexed))
	for _, index := range slices.Sorted(maps.Keys(o.indexed)) {
		items = append(items, o.indexed[index])
	}
	items = append(items, o.unindexed...)
	output, err := common.Marshal(items)
	if err != nil {
		return data
	}
	updated, err := sjson.SetRawBytes(data, "response.output", output)
	if err != nil || len(updated) > limit {
		return data
	}
	// Missing indices leave the full history unproven. Explicit IDs still work.
	if turn != nil && (len(o.unindexed) > 0 || o.maxIndex >= len(o.indexed)) {
		turn.count = 0
	}
	return updated
}
