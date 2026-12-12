package dto

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/tidwall/gjson"
)

// Persistent is a display name, not a wire effort or a model suffix.
const ReasoningEffortPersistent = "persistent"

var gpt63AstraModel = regexp.MustCompile(`(?i)^gpt-6\.3-astra(?:-(?:\d{4}-\d{2}-\d{2}|none|minimal|low|medium|high|xhigh|max|openai-compact))?$`)

func isGPT63Astra(model string) bool {
	model = model[strings.LastIndexByte(model, '/')+1:]
	model = strings.ReplaceAll(strings.TrimSpace(model), "_", "-")
	return gpt63AstraModel.MatchString(model)
}

func (r *Reasoning) isPersistent() bool {
	return r != nil && (strings.EqualFold(strings.TrimSpace(r.Effort), "disabled") ||
		gjson.GetBytes(r.Experimental, "persistent").IsObject())
}

// GPT63TurnEffort returns Persistent or the last recognized configuration update.
// An empty result leaves the adapter's ordinary effort and default logic in charge.
// Codex pins the top-level effort for prompt caching, so don't rewrite the history.
func (r *OpenAIResponsesRequest) GPT63TurnEffort() string {
	if !isGPT63Astra(r.Model) {
		return ""
	}
	var effort string
	if r.Reasoning.isPersistent() {
		effort = ReasoningEffortPersistent
	}
	if common.GetJsonType(r.Input) != "array" ||
		(!bytes.Contains(r.Input, []byte("configuration_update")) && !bytes.Contains(r.Input, []byte(`\u`))) {
		return effort
	}
	updates := gjson.GetBytes(r.Input, `#(type=="configuration_update")#.reasoning.effort`)
	updates.ForEach(func(_, value gjson.Result) bool {
		switch level := strings.ToLower(strings.TrimSpace(value.Str)); level {
		case "disabled":
			effort = ReasoningEffortPersistent
		case "none", "minimal", "low", "medium", "high", "xhigh", "max":
			effort = level
		}
		return true
	})
	return effort
}

// PersistentReasoning accepts Chat's reasoning_effort and the nested Responses
// shape used by compatible clients. Keep the original wire representation.
func (r *GeneralOpenAIRequest) PersistentReasoning() *Reasoning {
	if !isGPT63Astra(r.Model) {
		return nil
	}
	var nested Reasoning
	if len(r.Reasoning) > 0 && common.Unmarshal(r.Reasoning, &nested) == nil && nested.isPersistent() {
		return &nested
	}
	if strings.EqualFold(strings.TrimSpace(r.ReasoningEffort), "disabled") {
		return &Reasoning{Effort: r.ReasoningEffort}
	}
	return nil
}
