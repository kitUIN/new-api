package openai

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/sjson"
)

func responsesInstructionsEcho(info *relaycommon.RelayInfo) []byte {
	if info == nil || info.ChannelMeta == nil {
		return nil
	}
	return info.ResponsesInstructionsEcho
}

func OaiResponsesHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	// read response body
	var responsesResponse dto.OpenAIResponsesResponse
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}
	err = common.Unmarshal(responseBody, &responsesResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	if oaiError := responsesResponse.GetOpenAIError(); oaiError != nil && oaiError.Type != "" {
		return nil, types.WithOpenAIError(*oaiError, resp.StatusCode)
	}

	// Restore only existing echoes, preserving unknown fields and large IDs.
	if echo := responsesInstructionsEcho(info); len(echo) > 0 && len(responsesResponse.Instructions) > 0 {
		if restored, err := sjson.SetRawBytes(responseBody, "instructions", echo); err == nil {
			responseBody = restored
		}
	}
	service.BindCodexResponse(info, responsesResponse.ID)
	// 写入新的 response body
	service.IOCopyBytesGracefully(c, resp, responseBody)

	// compute usage
	usage := dto.Usage{}
	usage.ApplyResponsesUsage(responsesResponse.Usage)
	observeResponseProducts(c, info, &responsesResponse)
	return &usage, nil
}

// startsResponsesTTFT follows the semantic event rule for HTTP clients. An
// output_item.added counts even with empty content; providers that omit it
// can start the clock with another semantic event (e.g. a text delta).
func startsResponsesTTFT(info *relaycommon.RelayInfo, data string) bool {
	var event struct {
		Type string `json:"type"`
	}
	if common.UnmarshalJsonStr(data, &event) != nil {
		return false
	}
	kind := strings.TrimSpace(event.Type)
	switch kind {
	case "", "response.created", "response.queued", "response.in_progress", "response.metadata",
		"codex.rate_limits", "codex.response.metadata", "keepalive",
		"error", "response.error", "response.failed":
		return false
	}
	// The WS passthrough rule also excludes out-of-band and terminal frames.
	if info.UpstreamTransport == types.RelayTransportWebSocket {
		switch kind {
		case "response.completed", "response.done", "response.incomplete", "response.cancelled", "response.canceled":
			return false
		}
		return !strings.HasPrefix(kind, "codex.")
	}
	return true
}

func OaiResponsesStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		logger.LogError(c, "invalid response or response body")
		return nil, types.NewError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse)
	}

	defer service.CloseResponseBodyGracefully(resp)
	if info.ChannelMeta != nil && info.OpenAIAccountID > 0 && !c.Writer.Written() {
		const header = "X-Codex-Turn-State"
		c.Writer.Header().Del(header)
		if state := resp.Header.Get(header); state != "" {
			c.Header(header, state)
		}
	}

	var usage = &dto.Usage{}
	var responseTextBuilder strings.Builder
	var streamErr *types.NewAPIError
	var receivedTerminal bool
	var output channel.CodexOutput
	collect := info.ChannelMeta != nil && info.OpenAIAccountID > 0 && info.UpstreamTransport != types.RelayTransportWebSocket
	limit := helper.StreamScannerBufferSize() - len("data: \n")

	helper.StreamScannerHandlerWithFirstResponse(c, resp, info, startsResponsesTTFT, func(data string, sr *helper.StreamResult) {

		// 检查当前数据是否包含 completed 状态和 usage 信息
		var streamResponse dto.ResponsesStreamResponse
		if err := common.UnmarshalJsonStr(data, &streamResponse); err != nil {
			logger.LogError(c, "failed to unmarshal stream response: "+err.Error())
			sr.Error(err)
			return
		}
		if collect {
			data = string(output.Process(info, []byte(data), &streamResponse, limit))
		}
		channel.CaptureCodexInterruption(info, streamResponse)
		if streamErr = responsesStreamEventError(streamResponse); streamErr != nil {
			if info.RelayFormat == types.RelayFormatOpenAIResponsesWebSocket {
				sendResponsesStreamData(c, streamResponse, data)
			}
			sr.Stop(streamErr)
			return
		}

		switch streamResponse.Type {
		case "response.completed", "response.done", "response.incomplete":
			receivedTerminal = true
			if streamResponse.Response != nil {
				service.BindCodexResponse(info, streamResponse.Response.ID)
				usage.ApplyResponsesUsage(streamResponse.Response.Usage)
				observeResponseProducts(c, info, streamResponse.Response)
			}
			// Clients may close the connection as soon as this event is flushed.
			// Record completion first so that cancellation cannot win the race.
			sr.Done()
		case "response.output_text.delta":
			// 处理输出文本
			responseTextBuilder.WriteString(streamResponse.Delta)
		case dto.ResponsesOutputTypeItemDone:
			info.ObserveResponsesTool(streamResponse.Item, streamResponse.OutputIndex)
		}
		if echo := responsesInstructionsEcho(info); len(echo) > 0 && streamResponse.Response != nil && len(streamResponse.Response.Instructions) > 0 {
			if restored, err := sjson.SetRaw(data, "response.instructions", string(echo)); err == nil {
				data = restored
			}
		}
		sendResponsesStreamData(c, streamResponse, data)
	})
	if streamErr != nil {
		return nil, streamErr
	}
	if streamErr = responsesStreamEndError(info, receivedTerminal); streamErr != nil {
		return nil, streamErr
	}

	if usage.TotalTokens == 0 && usage.CompletionTokens == 0 {
		// 计算输出文本的 token 数量
		tempStr := responseTextBuilder.String()
		if len(tempStr) > 0 {
			// 非正常结束，使用输出文本的 token 数量
			completionTokens := service.CountTextToken(tempStr, info.UpstreamModelName)
			usage.CompletionTokens = completionTokens
		}
	}

	if usage.TotalTokens == 0 && usage.PromptTokens == 0 && usage.CompletionTokens != 0 {
		usage.PromptTokens = info.GetEstimatePromptTokens()
	}

	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}

	return usage, nil
}

func responsesStreamEventError(event dto.ResponsesStreamResponse) *types.NewAPIError {
	switch event.Type {
	case "response.completed", "response.done", "response.incomplete":
		if event.Response == nil {
			return types.NewErrorWithStatusCode(fmt.Errorf("upstream Responses terminal event has no response"), types.ErrorCodeBadResponse, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
		}
	case "response.cancelled", "response.canceled":
		return types.NewErrorWithStatusCode(fmt.Errorf("upstream response cancelled"), types.ErrorCodeBadResponse, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	if event.Type != "error" && event.Type != "response.error" && event.Type != "response.failed" {
		return nil
	}
	upstreamError := event.Error
	if upstreamError == nil && event.Response != nil {
		upstreamError = event.Response.GetOpenAIError()
	}
	if upstreamError == nil {
		upstreamError = &types.OpenAIError{Code: event.Code, Message: event.Message}
	}
	if upstreamError.Type == "" {
		upstreamError.Type = "upstream_error"
	}
	if upstreamError.Message == "" {
		upstreamError.Message = "Responses stream returned " + event.Type
	}
	status := event.Status
	if status < 400 || status > 599 {
		status = http.StatusBadGateway
	}
	return types.WithOpenAIError(*upstreamError, status, types.ErrOptionWithSkipRetry())
}

func responsesStreamEndError(info *relaycommon.RelayInfo, receivedTerminal bool) *types.NewAPIError {
	if receivedTerminal || (info.StreamStatus != nil && info.StreamStatus.EndReason == relaycommon.StreamEndReasonClientGone && info.UpstreamTransport != types.RelayTransportWebSocket) {
		return nil
	}
	err := fmt.Errorf("Upstream response stream was interrupted")
	if info.UpstreamTransport == types.RelayTransportWebSocket {
		err = fmt.Errorf("upstream Responses WebSocket ended without a completed response")
	}
	info.StreamStatus.RecordError(err.Error())
	return types.NewErrorWithStatusCode(err, types.ErrorCodeBadResponse, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
}

func observeResponseProducts(c *gin.Context, info *relaycommon.RelayInfo, response *dto.OpenAIResponsesResponse) {
	info.ObserveResponsesOutput(response)
	if response.HasImageGenerationCall() && (info.ChannelMeta == nil || info.OpenAIAccountID == 0 || len(info.CodexImages) > 0) {
		c.Set("image_generation_call", true)
		c.Set("image_generation_call_quality", response.GetQuality())
		c.Set("image_generation_call_size", response.GetSize())
	}
}
