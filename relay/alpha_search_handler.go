package relay

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// AlphaSearchHelper relays one synchronous Codex web.run call. The response
// contains search results, not a Responses envelope or model token usage.
func AlphaSearchHelper(c *gin.Context, info *relaycommon.RelayInfo) (apiErr *types.NewAPIError) {
	info.InitChannelMeta(c)
	if info.ChannelType != constant.ChannelTypeOpenAI && info.ChannelType != constant.ChannelTypeCodex {
		return types.NewErrorWithStatusCode(errors.New("alpha/search requires an OpenAI or Codex channel"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	if info.ChannelOtherSettings.DisableResponsesWebSearchTool {
		return types.NewErrorWithStatusCode(errors.New("web search is disabled on this channel"), types.ErrorCodeInvalidRequest, http.StatusForbidden, types.ErrOptionWithSkipRetry())
	}
	original, ok := info.Request.(dto.OpenAIAlphaSearchRequest)
	if !ok {
		return types.NewErrorWithStatusCode(errors.New("invalid alpha/search request"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	request := maps.Clone(original)
	if err := helper.ModelMappedHelper(c, info, request); err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}
	for _, name := range []string{"prompt_cache_key", "prompt_cache_retention", "store", "stream", "stream_options"} {
		delete(request, name)
	}
	data, err := common.Marshal(request)
	if err != nil {
		return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}
	if len(info.ParamOverride) > 0 {
		data, err = relaycommon.ApplyParamOverrideWithRelayInfo(data, info)
		if err != nil {
			return newAPIErrorFromParamOverride(err)
		}
	}
	adaptor := GetAdaptor(info.ApiType)
	adaptor.Init(info)
	body := bytes.NewBuffer(data)
	var resp *http.Response
	recordDetail := buildRecordDetailFunc(c, info, requestBodySnapshot(c, body), &resp)
	defer func() { recordDetail(apiErr != nil) }()
	resp, err = channel.DoApiRequest(adaptor, c, info, body)
	if err != nil {
		return types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusBadGateway)
	}
	defer service.CloseResponseBodyGracefully(resp)
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		apiErr = service.RelayErrorHandler(c.Request.Context(), resp, false)
		service.ResetStatusCode(apiErr, c.GetString("status_code_mapping"))
		return apiErr
	}
	result, err := io.ReadAll(resp.Body)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeReadResponseBodyFailed, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	root := gjson.ParseBytes(result)
	if !gjson.ValidBytes(result) || !root.IsObject() || root.Get("error").Type != gjson.Null ||
		(root.Get("output").Type == gjson.Null && root.Get("results").Type == gjson.Null && root.Get("encrypted_output").Type == gjson.Null) {
		return types.NewErrorWithStatusCode(errors.New("invalid alpha/search response"), types.ErrorCodeBadResponseBody, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	service.IOCopyBytesGracefully(c, resp, result)
	service.PostTextConsumeQuota(c, info, &dto.Usage{}, nil)
	return nil
}
