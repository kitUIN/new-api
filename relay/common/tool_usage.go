package common

import (
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

var reservedBillableToolNames = map[string]struct{}{
	dto.BuildInToolWebSearchPreview: {},
	dto.BuildInToolWebSearch:        {},
	dto.BuildInToolFileSearch:       {},
	dto.BuildInToolGoogleSearch:     {},
	dto.BuildInToolImageGeneration:  {},
}

// A completed call may appear in both output_item.done and the terminal
// response. Declarations in response.tools never prove a call was made.
func (info *RelayInfo) ObserveResponsesTool(item *dto.ResponsesOutput, index *int) {
	if info == nil || item == nil || (item.Status != "" && item.Status != "completed") {
		return
	}
	switch item.Type {
	case dto.ResponsesOutputTypeImageGenerationCall:
		if info.ChannelMeta != nil && info.OpenAIAccountID > 0 && item.ImageResultKey != "" {
			if info.CodexImages == nil {
				info.CodexImages = make(map[string]CodexImage)
			}
			image := info.CodexImages[item.ImageResultKey]
			if item.Quality != "" {
				image.Quality = item.Quality
			}
			if item.Size != "" {
				image.Size = item.Size
			}
			info.CodexImages[item.ImageResultKey] = image
		}
		return
	case dto.BuildInCallWebSearchCall, dto.BuildInCallFileSearchCall, dto.BuildInCallFunctionCall, dto.BuildInCallToolUse:
	default:
		return
	}
	if info.ResponsesUsageInfo == nil {
		info.ResponsesUsageInfo = &ResponsesUsageInfo{}
	}
	u := info.ResponsesUsageInfo
	if u.countedCalls == nil {
		u.countedCalls = make(map[string]struct{})
		u.countedOutputs = make(map[int]string)
	}
	id := item.ID
	if id == "" {
		id = item.CallId
	}
	if id != "" {
		key := item.Type + "\x00" + id
		if _, ok := u.countedCalls[key]; ok {
			return
		}
		u.countedCalls[key] = struct{}{}
	}
	if index != nil {
		if previous, ok := u.countedOutputs[*index]; ok && (id == "" || previous == "") {
			return
		}
		u.countedOutputs[*index] = id
	}
	info.CountBillableToolCall(item.Type, item.Name)
}

func (info *RelayInfo) ObserveResponsesOutput(response *dto.OpenAIResponsesResponse) {
	if response != nil {
		for i := range response.Output {
			info.ObserveResponsesTool(&response.Output[i], &i)
		}
	}
}

// CountBillableToolCall records built-in calls and configured custom function calls.
func (info *RelayInfo) CountBillableToolCall(itemType string, functionName string) {
	if info == nil {
		return
	}
	if info.ResponsesUsageInfo == nil {
		info.ResponsesUsageInfo = &ResponsesUsageInfo{BuiltInTools: make(map[string]*BuildInToolInfo)}
	}
	if info.ResponsesUsageInfo.BuiltInTools == nil {
		info.ResponsesUsageInfo.BuiltInTools = make(map[string]*BuildInToolInfo)
	}

	switch itemType {
	case dto.BuildInCallWebSearchCall:
		info.incrementBillableToolCall(resolveWebSearchToolName(info.ResponsesUsageInfo.BuiltInTools))
	case dto.BuildInCallFileSearchCall:
		info.incrementBillableToolCall(dto.BuildInToolFileSearch)
	case dto.BuildInCallFunctionCall, dto.BuildInCallToolUse:
		if functionName == "" {
			return
		}
		if _, reserved := reservedBillableToolNames[functionName]; reserved {
			return
		}
		if operation_setting.GetToolPriceForModel(functionName, info.OriginModelName) <= 0 {
			return
		}
		info.incrementBillableToolCall(functionName)
	}
}

func resolveWebSearchToolName(tools map[string]*BuildInToolInfo) string {
	if _, ok := tools[dto.BuildInToolWebSearchPreview]; ok {
		return dto.BuildInToolWebSearchPreview
	}
	if _, ok := tools[dto.BuildInToolWebSearch]; ok {
		return dto.BuildInToolWebSearch
	}
	return dto.BuildInToolWebSearchPreview
}

func (info *RelayInfo) incrementBillableToolCall(name string) {
	if existing, ok := info.ResponsesUsageInfo.BuiltInTools[name]; ok && existing != nil {
		existing.CallCount++
		return
	}
	info.ResponsesUsageInfo.BuiltInTools[name] = &BuildInToolInfo{
		ToolName:  name,
		CallCount: 1,
	}
}
