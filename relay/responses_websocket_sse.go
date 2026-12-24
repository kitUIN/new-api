package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/tidwall/gjson"
)

// Only a rejected upgrade can switch transports. Never replay a written
// response.create, or treat auth, rate limits or network errors as capabilities.
func unsupportedResponsesWebSocketHandshake(status int) bool {
	switch status {
	case http.StatusOK, http.StatusNoContent, http.StatusBadRequest, http.StatusNotFound,
		http.StatusMethodNotAllowed, http.StatusUpgradeRequired, http.StatusNotImplemented:
		return true
	}
	return false
}

func prepareResponsesSSEPayload(round *relaycommon.RelayInfo, converted, raw []byte) ([]byte, *types.NewAPIError) {
	round.UpstreamTransport = types.RelayTransportHTTP
	round.IsStream, round.DisablePing = true, true
	// This is the per-round copy. The channel's POST -> WS preference must
	// never send the fallback back to the WebSocket endpoint.
	round.ChannelOtherSettings.UseResponsesWebSocket = false
	if round.ApiType == constant.APITypeGemini {
		// Gemini selects streaming in its URL and uses its own JSON schema.
		return converted, nil
	}
	fields, err := responsesWebSocketFields(converted, raw, round.ReasoningEffort)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}
	for _, key := range []string{"type", "generate", "stream_id", "background", "client_event_id", "event_id"} {
		delete(fields, key)
	}
	// A per-frame Lite marker becomes a header for this POST only.
	if (round.ChannelType == constant.ChannelTypeOpenAI || round.ChannelType == constant.ChannelTypeCodex) &&
		strings.EqualFold(gjson.GetBytes(fields["client_metadata"], constant.ResponsesLiteMetadataKey).Str, "true") {
		headers := relaycommon.GetEffectiveHeaderOverride(round)
		key := strings.ToLower(constant.ResponsesLiteHeader)
		if _, configured := headers[key]; !configured {
			headers[key] = "true"
			round.RuntimeHeadersOverride, round.UseRuntimeHeadersOverride = headers, true
		}
	}
	fields["stream"] = json.RawMessage("true")
	body, err := common.Marshal(fields)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}
	return body, nil
}

// The WebSocket session owns admission, billing, pings and all client writes.
// A single cancellable HTTP worker feeds it events for each admitted round.
type responsesSSEBridge struct {
	cancel       context.CancelFunc
	done         chan struct{}
	frames       chan<- responsesWebSocketFrame
	connected    bool
	warmupID     string
	warmupInput  json.RawMessage
	warmupParent string
}

// Wait for the HTTP worker before reading or releasing the round's billing
// state. Cancellation is per POST; a terminal error leaves the client usable.
func (b *responsesSSEBridge) stop() {
	if b.cancel != nil {
		b.cancel()
		<-b.done
		b.cancel = nil
	}
}

type responsesSSEResult struct {
	usage    *dto.Usage
	apiErr   *types.NewAPIError
	terminal dto.ResponsesStreamResponse
	data     []byte
}

func (s *responsesWebSocketSession) startSSE(payload []byte) *types.NewAPIError {
	b, round := s.sse, s.round
	if round.ResponsesWebSocketWarmup {
		return s.finishSSEWarmup()
	}
	b.warmupID, b.warmupInput, b.warmupParent = "", nil, ""
	ctx, cancel := context.WithCancel(s.c.Request.Context())
	b.cancel, b.done = cancel, make(chan struct{})
	common.SetContextKey(s.c, constant.ContextKeyAdminRejectReason, "")
	c := s.c.Copy()
	c.Request = s.c.Request.Clone(ctx)
	c.Request.Method = http.MethodPost
	c.Request.Body = http.NoBody
	c.Request.ContentLength = 0
	h := c.Request.Header
	for name := range h {
		if strings.HasPrefix(strings.ToLower(name), "sec-websocket-") {
			h.Del(name)
		}
	}
	h.Del("Connection")
	h.Del("Upgrade")
	h.Del("Content-Encoding")
	if strings.Contains(h.Get("OpenAI-Beta"), "responses_websockets") {
		h.Del("OpenAI-Beta")
	}
	h.Set("Content-Type", "application/json")
	h.Set("Accept", "text/event-stream")
	c.Set(common.RequestIdKey, round.RequestId)
	common.SetContextKey(c, constant.ContextKeyIsStream, true)
	parent := s.c
	common.RelayCtxGo(ctx, func() {
		defer close(b.done)
		result := &responsesSSEResult{}
		defer func() {
			if recovered := recover(); recovered != nil {
				result = &responsesSSEResult{apiErr: types.NewErrorWithStatusCode(errors.New("upstream SSE processing failed"), types.ErrorCodeBadResponse, http.StatusBadGateway)}
				common.SysError(fmt.Sprintf("Responses SSE adapter panic: %v", recovered))
			}
			select {
			case b.frames <- responsesWebSocketFrame{sseResult: result, data: result.data}:
			case <-ctx.Done():
			}
		}()
		helper.SetResponsesEventHandler(c, func(event dto.ResponsesStreamResponse, data string) {
			if result.terminal.Type != "" || result.apiErr != nil {
				return
			}
			raw, err := relaycommon.StripUpstreamWindowEvent([]byte(data), event)
			if err != nil || event.Type == "" || int64(len(raw)) > constant.ResponsesWebSocketMessageLimit() {
				result.apiErr = types.NewErrorWithStatusCode(errors.New("invalid or oversized upstream Responses event"), types.ErrorCodeBadResponse, http.StatusBadGateway)
				return
			}
			round.SendResponseCount++
			switch event.Type {
			case "response.completed", "response.done", "response.incomplete", "response.failed", "response.error", "error", "response.cancelled", "response.canceled":
				// Do not expose the terminal until the adapter has returned its
				// usage, and the round has released its concurrency lease.
				result.terminal, result.data = event, raw
			default:
				select {
				case b.frames <- responsesWebSocketFrame{data: raw}:
				case <-ctx.Done():
				}
			}
		})
		usage, apiErr := relayResponsesSSE(c, round, payload)
		result.usage = usage
		if result.apiErr == nil {
			result.apiErr = apiErr
		}
		if result.apiErr == nil && result.terminal.Type == "" {
			result.apiErr = types.NewErrorWithStatusCode(errors.New("upstream SSE stream ended without a terminal event"), types.ErrorCodeBadResponse, http.StatusBadGateway)
		}
		for _, key := range []string{
			string(constant.ContextKeyUpstreamRequestBodyInfo), string(constant.ContextKeyAdminRejectReason),
			"image_generation_call", "image_generation_call_quality", "image_generation_call_size",
		} {
			if value, ok := c.Get(key); ok {
				parent.Set(key, value)
			}
		}
	})
	return nil
}

func relayResponsesSSE(c *gin.Context, round *relaycommon.RelayInfo, payload []byte) (*dto.Usage, *types.NewAPIError) {
	adaptor := GetAdaptor(round.ApiType)
	adaptor.Init(round)
	resp, err := adaptor.DoRequest(c, round, bytes.NewReader(payload))
	if err != nil {
		var apiErr *types.NewAPIError
		if errors.As(err, &apiErr) {
			return nil, apiErr
		}
		return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeDoRequestFailed, http.StatusBadGateway)
	}
	httpResp, ok := resp.(*http.Response)
	if !ok || httpResp == nil || httpResp.Body == nil {
		return nil, types.NewErrorWithStatusCode(errors.New("empty upstream SSE response"), types.ErrorCodeBadResponse, http.StatusBadGateway)
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		apiErr := service.RelayErrorHandler(c.Request.Context(), httpResp, false)
		service.ResetStatusCode(apiErr, c.GetString("status_code_mapping"))
		return nil, apiErr
	}
	usage, apiErr := adaptor.DoResponse(c, httpResp, round)
	if apiErr != nil {
		service.ResetStatusCode(apiErr, c.GetString("status_code_mapping"))
		return nil, apiErr
	}
	u, _ := usage.(*dto.Usage)
	if u == nil {
		return nil, types.NewErrorWithStatusCode(errors.New("missing upstream Responses usage"), types.ErrorCodeBadResponse, http.StatusBadGateway)
	}
	return u, nil
}

func (s *responsesWebSocketSession) handleSSEFrame(frame responsesWebSocketFrame) error {
	if result := frame.sseResult; result != nil {
		s.sse.stop()
		s.round.MarkUpstreamRequestEnd()
		switch result.terminal.Type {
		case "response.cancelled", "response.canceled", "response.failed", "response.error", "error":
			s.handleUpstreamEvent(result.terminal)
		default:
			if apiErr := result.apiErr; apiErr != nil {
				model.FinishRequestLog(s.c, s.round, apiErr)
				s.refundRound()
				return WriteResponsesWebSocketError(s.c, s.client, apiErr.StatusCode, string(apiErr.GetErrorCode()), apiErr)
			}
			if !s.sse.connected {
				service.RecordGroupCombinationSuccess(s.c)
				service.RecordChannelAffinity(s.c, s.round.ChannelId)
				s.sse.connected = true
			}
			s.settleRound(result.usage)
		}
	}
	_ = s.client.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return s.client.WriteMessage(websocket.TextMessage, frame.data)
}

// HTTP Responses has no generate:false. Acknowledge the warmup locally and
// resolve its ID on the next create without sending a billable generation.
func (s *responsesWebSocketSession) finishSSEWarmup() *types.NewAPIError {
	b := s.sse
	b.warmupID = "resp_" + common.GetUUID()
	b.warmupInput, b.warmupParent = s.steering.request.Input, s.steering.request.PreviousResponseID
	response := gin.H{"id": b.warmupID, "object": "response", "created_at": common.GetTimestamp(), "model": s.connectionModel, "output": []any{}}
	for index, status := range []string{"in_progress", "completed"} {
		kind := "response.created"
		if index == 1 {
			kind = "response.completed"
			s.completeRound(nil)
		}
		response["status"] = status
		data, err := common.Marshal(gin.H{"type": kind, "sequence_number": index, "response": response})
		if err == nil {
			_ = s.client.SetWriteDeadline(time.Now().Add(30 * time.Second))
			err = s.client.WriteMessage(websocket.TextMessage, data)
		}
		if err != nil {
			return types.NewError(err, types.ErrorCodeBadResponse)
		}
	}
	return nil
}

func (b *responsesSSEBridge) resolveWarmup(event *dto.OpenAIResponsesWebSocketEvent) error {
	if b.warmupID == "" || event.PreviousResponseID != b.warmupID {
		return nil
	}
	event.PreviousResponseID = b.warmupParent
	if len(b.warmupInput) == 0 {
		return nil
	}
	items, err := dto.ResponsesInputItems(b.warmupInput)
	if err != nil || len(items) == 0 {
		return err
	}
	if len(event.Input) > 0 {
		extra, err := dto.ResponsesInputItems(event.Input)
		if err != nil {
			return err
		}
		items = append(items, extra...)
	}
	event.Input, err = common.Marshal(items)
	if int64(len(event.Input)) > constant.ResponsesWebSocketMessageLimit() {
		return errors.New("combined warmup input exceeds WebSocket message limit")
	}
	return err
}
