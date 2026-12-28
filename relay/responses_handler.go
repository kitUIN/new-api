package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	appconstant "github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func ResponsesHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {
	info.InitChannelMeta(c)
	if info.RelayMode == relayconstant.RelayModeResponsesCompact {
		switch info.ApiType {
		case appconstant.APITypeOpenAI, appconstant.APITypeCodex:
		default:
			return types.NewErrorWithStatusCode(
				fmt.Errorf("unsupported endpoint %q for api type %d", "/v1/responses/compact", info.ApiType),
				types.ErrorCodeInvalidRequest,
				http.StatusBadRequest,
				types.ErrOptionWithSkipRetry(),
			)
		}
	}

	var responsesReq *dto.OpenAIResponsesRequest
	switch req := info.Request.(type) {
	case *dto.OpenAIResponsesRequest:
		responsesReq = req
	case *dto.OpenAIResponsesCompactionRequest:
		responsesReq = &dto.OpenAIResponsesRequest{
			Model:              req.Model,
			Input:              req.Input,
			Instructions:       req.Instructions,
			Reasoning:          req.Reasoning,
			PreviousResponseID: req.PreviousResponseID,
			Tools:              req.Tools,
			Text:               req.Text,
			ServiceTier:        req.ServiceTier,
		}
		if req.ParallelToolCalls != nil {
			responsesReq.ParallelToolCalls, _ = common.Marshal(*req.ParallelToolCalls)
		}
	default:
		return types.NewErrorWithStatusCode(
			fmt.Errorf("invalid request type, expected dto.OpenAIResponsesRequest or dto.OpenAIResponsesCompactionRequest, got %T", info.Request),
			types.ErrorCodeInvalidRequest,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}

	stageStart := time.Now()
	request, err := copyResponsesRequest(responsesReq, info.ApiType)
	info.RecordPreparationDuration("responses_copy", time.Since(stageStart))
	if err != nil {
		return types.NewError(fmt.Errorf("failed to copy request to GeneralOpenAIRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}
	// Retain background only for the WebSocket transport's validation. The
	// existing HTTP conversion does not support background-response polling.
	if !channel.UseResponsesWebSocket(info) {
		request.Background = nil
	}
	// Keep Codex extensions out of ordinary HTTP adapters. Explicit body
	// passthrough below still reads the original request.
	if info.OpenAIAccountID == 0 {
		request.PromptCacheOptions, request.AccessPrograms, request.RequestCountry = nil, nil, nil
		if request.StreamOptions != nil {
			request.StreamOptions.ReasoningSummaryDelivery = nil
		}
	}
	filteredResponsesToolTypes := getFilteredResponsesToolTypes(info.ChannelOtherSettings)
	if len(filteredResponsesToolTypes) > 0 {
		if err = request.RemoveTools(filteredResponsesToolTypes...); err != nil {
			return responsesToolFilterError(err)
		}
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}

	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)
	var requestBody io.Reader
	if model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled {
		info.ReasoningEffort, info.ReasoningEffortAuto = request.GPT63TurnEffort(), false
		if info.ReasoningEffort == "" && request.Reasoning != nil {
			info.ReasoningEffort = request.Reasoning.Effort
		}
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return types.NewError(err, types.ErrorCodeReadRequestBodyFailed, types.ErrOptionWithSkipRetry())
		}
		if len(filteredResponsesToolTypes) == 0 && storage.IsDisk() && !channel.UseResponsesWebSocket(info) {
			// The request owns storage across retries. Do not transfer Close to HTTP.
			requestBody, err = passthroughTextBody(storage, info.ChannelOtherSettings)
			if err != nil {
				return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
			}
		} else {
			rawBody, err := storage.Bytes()
			if err != nil {
				return types.NewError(err, types.ErrorCodeReadRequestBodyFailed, types.ErrOptionWithSkipRetry())
			}
			jsonData, err := relaycommon.RemoveDisabledFields(rawBody, info.ChannelOtherSettings, true)
			if err != nil {
				return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
			}
			if len(filteredResponsesToolTypes) > 0 {
				jsonData, err = removeResponsesToolsFromBody(jsonData, filteredResponsesToolTypes...)
				if err != nil {
					return responsesToolFilterError(err)
				}
			}
			requestBody = bytes.NewBuffer(jsonData)
		}
	} else {
		stageStart = time.Now()
		convertedRequest, err := adaptor.ConvertOpenAIResponsesRequest(c, info, *request)
		info.RecordPreparationDuration("responses_convert", time.Since(stageStart))
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}
		relaycommon.AppendRequestConversionFromRequest(info, convertedRequest)
		stageStart = time.Now()
		jsonData, err := common.Marshal(convertedRequest)
		info.RecordPreparationDuration("responses_marshal", time.Since(stageStart))
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}

		// remove disabled fields for OpenAI Responses API
		stageStart = time.Now()
		jsonData, err = relaycommon.RemoveDisabledFields(jsonData, info.ChannelOtherSettings, info.ChannelSetting.PassThroughBodyEnabled)
		info.RecordPreparationDuration("responses_filter", time.Since(stageStart))
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}

		// apply param override
		if len(info.ParamOverride) > 0 {
			stageStart = time.Now()
			jsonData, err = applyTextParamOverride(jsonData, info)
			info.RecordPreparationDuration("param_override", time.Since(stageStart))
			if err != nil {
				return newAPIErrorFromParamOverride(err)
			}
		}

		// Native conversions keep the already-filtered Tools. Overrides and
		// third party adapters may introduce tools and must be checked again.
		if len(filteredResponsesToolTypes) > 0 && (len(info.ParamOverride) > 0 || (info.ApiType != appconstant.APITypeOpenAI && info.ApiType != appconstant.APITypeCodex)) {
			stageStart = time.Now()
			jsonData, err = removeResponsesToolsFromBody(jsonData, filteredResponsesToolTypes...)
			info.RecordPreparationDuration("responses_filter", time.Since(stageStart))
			if err != nil {
				return responsesToolFilterError(err)
			}
		}

		if common.DebugEnabled {
			println("requestBody: ", string(jsonData))
		}
		requestBody = bytes.NewBuffer(jsonData)
	}

	stageStart = time.Now()
	reqBodyForLog := requestBodySnapshot(c, requestBody)
	info.RecordPreparationDuration("request_snapshot", time.Since(stageStart))

	var httpResp *http.Response
	recordDetail := buildRecordDetailFunc(c, info, reqBodyForLog, &httpResp)
	defer recordDetail(false)

	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		recordDetail(true)
		return types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}

	statusCodeMappingStr := c.GetString("status_code_mapping")

	if resp != nil {
		httpResp = resp.(*http.Response)

		if httpResp.StatusCode != http.StatusOK {
			newAPIError = service.RelayErrorHandler(c.Request.Context(), httpResp, false)
			service.ResetStatusCode(newAPIError, statusCodeMappingStr)
			recordDetail(true)
			return newAPIError
		}
	}

	usage, newAPIError := adaptor.DoResponse(c, httpResp, info)
	if newAPIError != nil {
		service.ResetStatusCode(newAPIError, statusCodeMappingStr)
		recordDetail(true)
		return newAPIError
	}

	usageDto := usage.(*dto.Usage)
	if info.RelayMode == relayconstant.RelayModeResponsesCompact {
		originModelName := info.OriginModelName
		originPriceData := info.PriceData

		_, err := helper.ModelPriceHelper(c, info, info.GetEstimatePromptTokens(), &types.TokenCountMeta{})
		if err != nil {
			info.OriginModelName = originModelName
			info.PriceData = originPriceData
			return types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithSkipRetry(), types.ErrOptionWithStatusCode(http.StatusBadRequest))
		}
		service.PostTextConsumeQuota(c, info, usageDto, nil)

		info.OriginModelName = originModelName
		info.PriceData = originPriceData
		return nil
	}

	if strings.HasPrefix(info.OriginModelName, "gpt-4o-audio") && !info.IsAstraModel() {
		service.PostAudioConsumeQuota(c, info, usageDto, "")
	} else {
		service.PostTextConsumeQuota(c, info, usageDto, nil)
	}
	return nil
}

// Native adapters treat Input as immutable raw JSON and replace the whole
// field on conversion. Keep all mutable options private to each attempt.
func copyResponsesRequest(src *dto.OpenAIResponsesRequest, apiType int) (*dto.OpenAIResponsesRequest, error) {
	if apiType != appconstant.APITypeOpenAI && apiType != appconstant.APITypeCodex {
		return common.DeepCopy(src)
	}
	copy := *src
	copy.Input = nil
	dst, err := common.DeepCopy(&copy)
	if err != nil {
		return nil, err
	}
	dst.Input = src.Input
	return dst, nil
}

func getFilteredResponsesToolTypes(settings dto.ChannelOtherSettings) []string {
	filteredToolTypes := make([]string, 0, 2)
	if !settings.DisableResponsesImageGenerationFilter {
		filteredToolTypes = append(filteredToolTypes, dto.OpenAIResponsesToolTypeImageGeneration)
	}
	if settings.DisableResponsesWebSearchTool {
		filteredToolTypes = append(filteredToolTypes, dto.OpenAIResponsesToolTypeWebSearch)
	}
	return filteredToolTypes
}

func removeResponsesImageGenerationToolsFromBody(jsonData []byte) ([]byte, error) {
	return removeResponsesToolsFromBody(jsonData, dto.OpenAIResponsesToolTypeImageGeneration)
}

func removeResponsesWebSearchToolsFromBody(jsonData []byte) ([]byte, error) {
	return removeResponsesToolsFromBody(jsonData, dto.OpenAIResponsesToolTypeWebSearch)
}

func responsesToolFilterError(err error) *types.NewAPIError {
	if errors.Is(err, dto.ErrResponsesImageGenerationDisabled) {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
}

func removeResponsesToolsFromBody(jsonData []byte, filteredToolTypes ...string) ([]byte, error) {
	// Apply the same policy to passthrough bodies and parameter overrides
	// without copying the (potentially large) input when nothing changes.
	root := gjson.ParseBytes(jsonData)
	if !root.IsObject() || !gjson.ValidBytes(jsonData) {
		return nil, errors.New("invalid Responses request body")
	}
	var tools, choice string
	var duplicate bool
	root.ForEach(func(key, value gjson.Result) bool {
		switch key.Str {
		case "tools":
			duplicate = duplicate || tools != ""
			tools = value.Raw
		case "tool_choice":
			duplicate = duplicate || choice != ""
			choice = value.Raw
		}
		return true
	})
	req := dto.OpenAIResponsesRequest{Tools: json.RawMessage(tools), ToolChoice: json.RawMessage(choice)}
	if err := req.RemoveTools(filteredToolTypes...); err != nil {
		return nil, err
	}
	if !duplicate && string(req.Tools) == tools && string(req.ToolChoice) == choice {
		return jsonData, nil
	}
	var request map[string]json.RawMessage
	if err := common.Unmarshal(jsonData, &request); err != nil {
		return nil, err
	}
	if len(req.Tools) == 0 {
		delete(request, "tools")
	} else {
		request["tools"] = req.Tools
	}
	if len(req.ToolChoice) > 0 {
		request["tool_choice"] = req.ToolChoice
	}
	return common.Marshal(request)
}
