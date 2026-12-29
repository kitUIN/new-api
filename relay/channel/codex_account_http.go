package channel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Normalize after overrides, including body passthrough. Raw fields preserve
// extensions, false and exact numeric values across HTTP and WS.
func PrepareCodexAccountFields(fields map[string]json.RawMessage, info *relaycommon.RelayInfo, ws, lite bool) error {
	if fields == nil {
		return errors.New("expected a Codex request object")
	}
	// Validate the effective client-supplied parent after overrides, before
	// any transport can send it. Automatic WS deltas use a separately scoped lease.
	if parent := fields["previous_response_id"]; len(parent) > 0 && common.GetJsonType(parent) != "null" {
		var id string
		if common.Unmarshal(parent, &id) != nil || !service.OwnsCodexResponse(info, id) {
			return errors.New("previous_response_id is not available for this request")
		}
	}
	for _, name := range []string{
		"max_output_tokens", "max_completion_tokens",
		"temperature", "top_p", "frequency_penalty", "presence_penalty",
		"user", "metadata", "prompt_cache_retention", "safety_identifier",
		"truncation", "stop_sequences", "chat_template_kwargs",
	} {
		delete(fields, name)
	}
	if input := fields["input"]; common.GetJsonType(input) == "string" {
		if strings.TrimSpace(gjson.ParseBytes(input).Str) == "" {
			fields["input"] = json.RawMessage("[]")
		} else {
			items, err := dto.ResponsesInputItems(input)
			if err != nil {
				return err
			}
			fields["input"], err = common.Marshal(items)
			if err != nil {
				return err
			}
		}
	} else if common.GetJsonType(input) == "object" {
		fields["input"], _ = common.Marshal([]json.RawMessage{input})
	}
	return normalizeCodexPayload(fields, info, ws, lite)
}

func DoCodexAccountHTTP(a Adaptor, c *gin.Context, info *relaycommon.RelayInfo, body io.Reader) (*http.Response, error) {
	var fields map[string]json.RawMessage
	if err := common.DecodeJson(body, &fields); err != nil {
		return nil, err
	}
	return doResponsesHTTP(a, c, info, fields, false)
}

// Managed Codex requests and WS fallbacks both use upstream SSE even for
// JSON clients. Apply account-specific normalization to the original fields.
func doResponsesHTTP(a Adaptor, c *gin.Context, info *relaycommon.RelayInfo, fields map[string]json.RawMessage, fallback bool) (*http.Response, error) {
	if fallback {
		if generate := fields["generate"]; generate != nil && !gjson.ParseBytes(generate).Bool() {
			return responsesWebSocketHTTPError(http.StatusBadRequest, "invalid_request_error", "generate:false requires Responses WebSocket"), nil
		}
		for _, key := range []string{"type", "generate", "stream_id", "client_event_id", "event_id"} {
			delete(fields, key)
		}
		fields["stream"] = json.RawMessage("true")
	}
	if info.OpenAIAccountID > 0 {
		headers, err := ResolveHeaderOverride(info, c)
		if err != nil {
			return nil, err
		}
		lite := strings.EqualFold(strings.TrimSpace(headers[strings.ToLower(constant.ResponsesLiteHeader)]), "true")
		if err := PrepareCodexAccountFields(fields, info, false, lite); err != nil {
			return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
	}
	compact := info.RelayMode == relayconstant.RelayModeResponsesCompact
	payload, err := common.Marshal(fields)
	if err != nil {
		return nil, err
	}
	resp, err := doAPIRequestHTTP(a, c, info, bytes.NewReader(payload), fallback)
	if err != nil || compact || info.IsStream || resp.StatusCode != http.StatusOK {
		return resp, err
	}
	buffered, err := collectResponsesSSE(c.Request.Context(), resp, info)
	if err != nil {
		var apiErr *types.NewAPIError
		if errors.As(err, &apiErr) {
			return nil, apiErr
		}
		// The upstream may already have generated output. Do not replay a
		// truncated or unreadable stream on another channel.
		return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeBadResponse, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	return buffered, nil
}

func hasResponsesSSEPrefix(prefix []byte) bool {
	field, _, ok := bytes.Cut(bytes.TrimSpace(prefix), []byte(":"))
	if !ok {
		return false
	}
	switch string(field) {
	case "", "data", "event", "id", "retry": // An empty field starts a comment.
		return true
	}
	return false
}

// The regular SSE handler writes client headers and keepalives. A JSON client
// must instead receive just the final response, with its original usage.
func collectResponsesSSE(ctx context.Context, resp *http.Response, info *relaycommon.RelayInfo) (*http.Response, error) {
	body := resp.Body
	closeBody := sync.OnceFunc(func() { _ = body.Close() })
	stop := context.AfterFunc(ctx, closeBody)
	defer stop()
	idle := time.Duration(constant.StreamingTimeout) * time.Second
	if idle <= 0 {
		idle = helper.DefaultStreamingTimeout
	}
	timer := time.AfterFunc(idle, closeBody)
	defer timer.Stop()

	// Both callers request SSE upstream. Some proxies omit or mislabel its
	// Content-Type. Probe under the same idle timeout and keep the peeked
	// bytes and the original closer for a genuine JSON response.
	var input io.Reader = body
	if !strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		reader := bufio.NewReader(body)
		prefix, err := reader.Peek(len("\r\n\r\nevent:"))
		if err != nil && err != io.EOF {
			closeBody()
			return nil, err
		}
		if !hasResponsesSSEPrefix(prefix) {
			resp.Body = struct {
				io.Reader
				io.Closer
			}{reader, body}
			return resp, nil
		}
		input = reader
	}
	defer closeBody()
	scanner := bufio.NewScanner(input)
	limit := helper.StreamScannerBufferSize()
	scanner.Buffer(make([]byte, helper.InitialScannerBufferSize), limit)
	var output CodexOutput
	var started bool
	for scanner.Scan() {
		timer.Reset(idle)
		raw, ok := bytes.CutPrefix(scanner.Bytes(), []byte("data:"))
		if !ok {
			continue
		}
		raw = bytes.TrimSpace(raw)
		if bytes.Equal(raw, []byte("[DONE]")) {
			break
		}
		var event dto.ResponsesStreamResponse
		if err := common.Unmarshal(raw, &event); err != nil {
			return nil, err
		}
		if info.OpenAIAccountID > 0 {
			raw = output.Process(info, raw, &event, limit)
		} else {
			output.observeBounded(raw, event, limit)
			if event.Response != nil && len(event.Response.Output) == 0 && (event.Type == "response.completed" || event.Type == "response.done" || event.Type == "response.incomplete") {
				raw = output.restore(raw, limit, nil)
			}
		}
		kind := event.Type
		if strings.HasSuffix(kind, ".delta") || kind == dto.ResponsesOutputTypeItemAdded || kind == dto.ResponsesOutputTypeItemDone {
			started = true
		}
		switch kind {
		case "response.cancelled", "response.canceled":
			CaptureCodexInterruption(info, event)
			return nil, errors.New("upstream response cancelled")
		case "error", "response.failed", "response.error":
			CaptureCodexInterruption(info, event)
			failure := responsesWebSocketEventError(event)
			if started {
				return nil, types.NewError(service.RelayErrorHandler(ctx, failure, false), types.ErrorCodeBadResponse, types.ErrOptionWithSkipRetry())
			}
			return failure, nil
		case "response.completed", "response.done", "response.incomplete":
			response := gjson.GetBytes(raw, "response")
			if !response.IsObject() || !gjson.ValidBytes(raw) {
				return nil, errors.New("invalid Responses terminal event")
			}
			if len(response.Get("output").Array()) == 0 && (output.overflow || output.size > 0) {
				return nil, errors.New("could not restore output within response limit")
			}
			resp.Body = io.NopCloser(strings.NewReader(response.Raw))
			resp.Header.Set("Content-Type", "application/json")
			resp.Header.Del("Content-Length")
			resp.ContentLength = int64(len(response.Raw))
			return resp, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return nil, errors.New("upstream stream closed without a terminal response")
}

// Keep credentials, cookies and account-specific state on the server.
func filterCodexResponseHeaders(h http.Header) {
	for key := range h {
		switch strings.ToLower(key) {
		case "content-type", "content-language", "cache-control", "x-request-id", "retry-after", "x-reasoning-included":
		default:
			delete(h, key)
		}
	}
}
