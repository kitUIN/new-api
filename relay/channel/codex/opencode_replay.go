package codex

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// OpenCode repeats project instructions on stateless HTTP replays. Only move
// them when the entire history is visible and there is no competing guidance.
func prefixOpenCodeReplayInstructions(c *gin.Context, info *relaycommon.RelayInfo, req *dto.OpenAIResponsesRequest) error {
	if info == nil || info.ChannelMeta == nil || info.RelayMode != relayconstant.RelayModeResponses ||
		info.RelayFormat != types.RelayFormatOpenAIResponses || info.Transport == types.RelayTransportWebSocket ||
		channel.UseResponsesWebSocket(info) || c == nil || c.Request == nil ||
		!strings.HasPrefix(strings.ToLower(c.GetHeader("User-Agent")), "opencode/") {
		return nil
	}
	if !common.UsesTurnScopedResponsesInstructions(req.Model) || string(req.Store) != "false" ||
		req.PreviousResponseID != "" || len(req.Conversation) != 0 || len(req.Prompt) != 0 ||
		common.GetJsonType(req.Input) != "array" {
		return nil
	}
	var key, instructions string
	if common.Unmarshal(req.PromptCacheKey, &key) != nil || strings.TrimSpace(key) == "" ||
		common.Unmarshal(req.Instructions, &instructions) != nil || strings.TrimSpace(instructions) == "" {
		return nil
	}
	// Decode only discriminators. Reuse the validated array contents verbatim
	// rather than copying and re-encoding each tool result or media attachment.
	var history []struct {
		Type string `json:"type"`
		Role string `json:"role"`
	}
	if common.Unmarshal(req.Input, &history) != nil || len(history) == 0 || history[0].Role != "user" {
		return nil
	}
	for _, item := range history {
		switch item.Type {
		case "", "message":
			if item.Role != "user" && item.Role != "assistant" {
				return nil
			}
		case "reasoning", "function_call", "function_call_output":
			if item.Role != "" {
				return nil
			}
		default:
			return nil
		}
	}
	message, err := common.Marshal(map[string]string{"type": "message", "role": "developer", "content": instructions})
	if err != nil {
		return err
	}
	input := bytes.TrimSpace(req.Input)
	prefixed := make([]byte, 0, len(input)+len(message)+1)
	prefixed = append(prefixed, '[')
	prefixed = append(prefixed, message...)
	prefixed = append(prefixed, ',')
	info.ResponsesInstructionsEcho = req.Instructions
	req.Input = append(prefixed, input[1:]...)
	req.Instructions = json.RawMessage(`""`)
	return nil
}
