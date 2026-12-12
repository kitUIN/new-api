package openai

import (
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

// ApplyResponsesReasoning keeps Codex and OpenAI defaults separate from the
// effective turn effort. In particular, Persistent has no fixed effort to add.
func ApplyResponsesReasoning(info *relaycommon.RelayInfo, request *dto.OpenAIResponsesRequest, suffix string, replaceNone bool) {
	effort := request.GPT63TurnEffort()
	auto := false
	if effort == dto.ReasoningEffortPersistent {
		removePersistentSampling(request)
	} else if effort == "" {
		if request.Reasoning == nil {
			request.Reasoning = &dto.Reasoning{}
		}
		if suffix != "" {
			request.Reasoning.Effort = suffix
		}
		if request.Reasoning.Effort == "" || (replaceNone && request.Reasoning.Effort == "none") {
			request.Reasoning.Effort = "high"
			auto = true
		}
		effort = request.Reasoning.Effort
	}
	if info != nil {
		info.ReasoningEffort = effort
		info.ReasoningEffortAuto = auto
	}
}

func removePersistentSampling(request *dto.OpenAIResponsesRequest) {
	request.Temperature, request.TopP, request.TopLogProbs = nil, nil, nil
	var include []string
	if len(request.Include) == 0 || common.Unmarshal(request.Include, &include) != nil {
		return
	}
	filtered := slices.DeleteFunc(include, func(field string) bool { return field == "message.output_text.logprobs" })
	if len(filtered) != len(include) {
		request.Include, _ = common.Marshal(filtered)
	}
}
