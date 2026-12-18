package dto

import (
	"encoding/json"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// SearchClient commands and results evolve independently of the Responses DTO.
// Preserve opaque IDs, nested options and explicit false/zero values.
type OpenAIAlphaSearchRequest map[string]json.RawMessage

func (r OpenAIAlphaSearchRequest) GetTokenCountMeta() *types.TokenCountMeta {
	return &types.TokenCountMeta{
		CombineText: strings.Join([]string{string(r["commands"]), string(r["input"])}, "\n"),
	}
}

func (r OpenAIAlphaSearchRequest) IsStream(*gin.Context) bool { return false }

func (r OpenAIAlphaSearchRequest) SetModelName(model string) {
	if model != "" {
		r["model"], _ = common.Marshal(model)
	}
}
