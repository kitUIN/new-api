package relay

import (
	"bytes"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel"
	openaichannel "github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func applySystemPromptIfNeeded(c *gin.Context, info *relaycommon.RelayInfo, request *dto.GeneralOpenAIRequest) {
	if info == nil || request == nil {
		return
	}
	if info.ChannelSetting.SystemPrompt == "" {
		return
	}

	systemRole := request.GetSystemRoleName()
	turnScopedInstructions := common.UsesTurnScopedResponsesInstructions(request.Model)
	if turnScopedInstructions {
		systemRole = "developer"
	}

	containSystemPrompt := false
	for _, message := range request.Messages {
		if message.Role == systemRole || (turnScopedInstructions && message.Role == "system") {
			containSystemPrompt = true
			break
		}
	}
	if containSystemPrompt {
		if !info.ChannelSetting.SystemPromptOverride {
			return
		}
		common.SetContextKey(c, constant.ContextKeySystemPromptOverride, true)
	}
	if !containSystemPrompt || turnScopedInstructions {
		systemMessage := dto.Message{
			Role:    systemRole,
			Content: info.ChannelSetting.SystemPrompt,
		}
		request.Messages = append([]dto.Message{systemMessage}, request.Messages...)
		return
	}

	for i, message := range request.Messages {
		if message.Role != systemRole {
			continue
		}
		if message.IsStringContent() {
			request.Messages[i].SetStringContent(info.ChannelSetting.SystemPrompt + "\n" + message.StringContent())
			return
		}
		contents := message.ParseContent()
		contents = append([]dto.MediaContent{
			{
				Type: dto.ContentTypeText,
				Text: info.ChannelSetting.SystemPrompt,
			},
		}, contents...)
		request.Messages[i].Content = contents
		return
	}
}

// Only the compatibility bridge needs a fallback key. Use the mapped model and
// the opening turn, never later guidance, replies or tool results. A shallow
// copy keeps retries independent and lets channel overrides replace/delete it.
func withChatPromptCacheKey(info *relaycommon.RelayInfo, req *dto.GeneralOpenAIRequest) *dto.GeneralOpenAIRequest {
	if req.PromptCacheKey != "" || info.UserId <= 0 || !common.UsesTurnScopedResponsesInstructions(req.Model) {
		return req
	}
	switch info.ChannelType {
	case constant.ChannelTypeOpenAI, constant.ChannelTypeAzure, constant.ChannelTypeCodex:
	default:
		return req
	}
	for i, msg := range req.Messages {
		switch strings.TrimSpace(msg.Role) {
		case "system", "developer":
			continue
		case "user":
			seed, err := common.Marshal([]any{
				"chat-prompt-cache-v1", info.UserId, info.TokenId, req.User, req.Model,
				req.Tools, req.ToolChoice, req.Messages[:i+1],
			})
			if err != nil {
				return req // The normal request marshal reports invalid input.
			}
			mac := common.HmacSha256Raw(seed, []byte(common.CryptoSecret))
			out := *req
			out.PromptCacheKey = "compat_cc_" + hex.EncodeToString(mac[:16])
			return &out
		default:
			return req // No reliable opening turn in a partial replay.
		}
	}
	return req
}

func chatCompletionsViaResponses(c *gin.Context, info *relaycommon.RelayInfo, adaptor channel.Adaptor, request *dto.GeneralOpenAIRequest) (*dto.Usage, *types.NewAPIError) {
	chatJSON, err := common.Marshal(withChatPromptCacheKey(info, request))
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}

	chatJSON, err = relaycommon.RemoveDisabledFields(chatJSON, info.ChannelOtherSettings, info.ChannelSetting.PassThroughBodyEnabled)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}

	if len(info.ParamOverride) > 0 {
		chatJSON, err = relaycommon.ApplyParamOverrideWithRelayInfo(chatJSON, info)
		if err != nil {
			return nil, newAPIErrorFromParamOverride(err)
		}
	}

	var overriddenChatReq dto.GeneralOpenAIRequest
	if err := common.Unmarshal(chatJSON, &overriddenChatReq); err != nil {
		return nil, types.NewError(err, types.ErrorCodeChannelParamOverrideInvalid, types.ErrOptionWithSkipRetry())
	}

	responsesReq, err := service.ChatCompletionsRequestToResponsesRequest(&overriddenChatReq)
	if err != nil {
		return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	if !info.ChannelOtherSettings.DisableResponsesImageGenerationFilter {
		if err := responsesReq.RemoveImageGenerationTools(); err != nil {
			return nil, responsesToolFilterError(err)
		}
	}
	info.AppendRequestConversion(types.RelayFormatOpenAIResponses)

	savedRelayMode := info.RelayMode
	savedRequestURLPath := info.RequestURLPath
	defer func() {
		info.RelayMode = savedRelayMode
		info.RequestURLPath = savedRequestURLPath
	}()

	info.RelayMode = relayconstant.RelayModeResponses
	info.RequestURLPath = "/v1/responses"

	convertedRequest, err := adaptor.ConvertOpenAIResponsesRequest(c, info, *responsesReq)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}
	relaycommon.AppendRequestConversionFromRequest(info, convertedRequest)

	jsonData, err := common.Marshal(convertedRequest)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}

	jsonData, err = relaycommon.RemoveDisabledFields(jsonData, info.ChannelOtherSettings, info.ChannelSetting.PassThroughBodyEnabled)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}

	requestBody := bytes.NewBuffer(jsonData)
	reqBodyForLog := requestBodySnapshot(c, requestBody)
	var httpResp *http.Response
	recordDetail := buildRecordDetailFunc(c, info, reqBodyForLog, &httpResp)
	defer recordDetail(false)

	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		recordDetail(true)
		return nil, types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}
	if resp == nil {
		recordDetail(true)
		return nil, types.NewOpenAIError(nil, types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}

	statusCodeMappingStr := c.GetString("status_code_mapping")

	httpResp = resp.(*http.Response)
	info.IsStream = info.IsStream || strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream")
	if httpResp.StatusCode != http.StatusOK {
		newApiErr := service.RelayErrorHandler(c.Request.Context(), httpResp, false)
		service.ResetStatusCode(newApiErr, statusCodeMappingStr)
		recordDetail(true)
		return nil, newApiErr
	}

	if info.IsStream {
		usage, newApiErr := openaichannel.OaiResponsesToChatStreamHandler(c, info, httpResp)
		if newApiErr != nil {
			service.ResetStatusCode(newApiErr, statusCodeMappingStr)
			recordDetail(true)
			return nil, newApiErr
		}
		return usage, nil
	}

	usage, newApiErr := openaichannel.OaiResponsesToChatHandler(c, info, httpResp)
	if newApiErr != nil {
		service.ResetStatusCode(newApiErr, statusCodeMappingStr)
		recordDetail(true)
		return nil, newApiErr
	}
	return usage, nil
}
