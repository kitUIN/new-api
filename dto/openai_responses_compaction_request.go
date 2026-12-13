package dto

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// HasCompactionTrigger checks the current input items, not a previously
// compacted history item or an example embedded in message/tool text.
func (r *OpenAIResponsesRequest) HasCompactionTrigger() bool {
	if common.GetJsonType(r.Input) != "array" ||
		(!bytes.Contains(r.Input, []byte("compaction_trigger")) && !bytes.Contains(r.Input, []byte(`\u`))) {
		return false
	}
	return gjson.GetBytes(r.Input, `#(type=="compaction_trigger").type`).Exists()
}

type OpenAIResponsesCompactionRequest struct {
	Model              string          `json:"model"`
	Input              json.RawMessage `json:"input,omitempty"`
	Instructions       json.RawMessage `json:"instructions,omitempty"`
	Reasoning          *Reasoning      `json:"reasoning,omitempty"`
	PreviousResponseID string          `json:"previous_response_id,omitempty"`
}

func (r *OpenAIResponsesCompactionRequest) GetTokenCountMeta() *types.TokenCountMeta {
	if bytes.Contains(r.Input, []byte(`"input_audio"`)) {
		// Avoid feeding an entire inline recording to the text tokenizer.
		return (&OpenAIResponsesRequest{Model: r.Model, Input: r.Input, Instructions: r.Instructions}).GetTokenCountMeta()
	}
	var parts []string
	if len(r.Instructions) > 0 {
		parts = append(parts, string(r.Instructions))
	}
	if len(r.Input) > 0 {
		parts = append(parts, string(r.Input))
	}
	return &types.TokenCountMeta{
		CombineText: strings.Join(parts, "\n"),
	}
}

func (r *OpenAIResponsesCompactionRequest) IsStream(c *gin.Context) bool {
	return false
}

func (r *OpenAIResponsesCompactionRequest) SetModelName(modelName string) {
	if modelName != "" {
		r.Model = modelName
	}
}
