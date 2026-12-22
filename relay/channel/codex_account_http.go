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
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Normalize after overrides, including body passthrough. Raw fields preserve
// extensions, false and exact numeric values across HTTP and WS.
func PrepareCodexAccountFields(fields map[string]json.RawMessage) error {
	if fields == nil {
		return errors.New("expected a Codex request object")
	}
	for _, name := range []string{
		"stream", "stream_options", "max_output_tokens", "max_completion_tokens",
		"temperature", "top_p", "frequency_penalty", "presence_penalty",
		"user", "metadata", "prompt_cache_retention", "safety_identifier",
		"truncation", "stop_sequences", "chat_template_kwargs",
	} {
		delete(fields, name)
	}
	fields["store"] = json.RawMessage("false")
	if raw := fields["instructions"]; len(raw) == 0 || common.GetJsonType(raw) == "null" {
		fields["instructions"] = json.RawMessage(`""`)
	}
	if input := fields["input"]; common.GetJsonType(input) == "string" {
		items, err := dto.ResponsesInputItems(input)
		if err != nil {
			return err
		}
		fields["input"], err = common.Marshal(items)
		if err != nil {
			return err
		}
	}
	return nil
}

func DoCodexAccountHTTP(a Adaptor, c *gin.Context, info *relaycommon.RelayInfo, body io.Reader) (*http.Response, error) {
	var fields map[string]json.RawMessage
	if err := common.DecodeJson(body, &fields); err != nil {
		return nil, err
	}
	if err := PrepareCodexAccountFields(fields); err != nil {
		return nil, err
	}
	compact := info.RelayMode == relayconstant.RelayModeResponsesCompact
	if compact {
		delete(fields, "store")
	} else {
		// Codex HTTP requires streaming. Preserve the original client mode on info.
		fields["stream"] = json.RawMessage("true")
	}
	payload, err := common.Marshal(fields)
	if err != nil {
		return nil, err
	}
	resp, err := DoApiRequest(a, c, info, bytes.NewReader(payload))
	if err != nil || compact || info.IsStream || resp.StatusCode != http.StatusOK ||
		!strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		return resp, err
	}
	buffered, err := collectCodexResponse(c.Request.Context(), resp)
	if err != nil {
		// The upstream may already have generated output. Do not replay a
		// truncated or unreadable stream on another channel.
		return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeBadResponse, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	return buffered, nil
}

// The regular SSE handler writes client headers and keepalives. A JSON client
// must instead receive just the final response, with its original usage.
func collectCodexResponse(ctx context.Context, resp *http.Response) (*http.Response, error) {
	body := resp.Body
	closeBody := sync.OnceFunc(func() { _ = body.Close() })
	defer closeBody()
	stop := context.AfterFunc(ctx, closeBody)
	defer stop()
	idle := time.Duration(constant.StreamingTimeout) * time.Second
	if idle <= 0 {
		idle = helper.DefaultStreamingTimeout
	}
	timer := time.AfterFunc(idle, closeBody)
	defer timer.Stop()
	scanner := bufio.NewScanner(body)
	limit := helper.StreamScannerBufferSize()
	scanner.Buffer(make([]byte, helper.InitialScannerBufferSize), limit)
	var output wsOutputItems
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
		switch kind := gjson.GetBytes(raw, "type").Str; kind {
		case dto.ResponsesOutputTypeItemDone:
			var event dto.ResponsesStreamResponse
			if err := common.Unmarshal(raw, &event); err != nil {
				return nil, err
			}
			output.observeBounded(raw, event, limit)
		case "error", "response.failed", "response.error":
			var event dto.ResponsesStreamResponse
			if err := common.Unmarshal(raw, &event); err != nil {
				return nil, err
			}
			return responsesWebSocketEventError(event), nil
		case "response.completed", "response.done", "response.incomplete":
			response := gjson.GetBytes(raw, "response")
			if !response.IsObject() || !gjson.ValidBytes(raw) {
				return nil, errors.New("invalid Codex terminal response")
			}
			if len(response.Get("output").Array()) == 0 {
				if output.overflow {
					return nil, errors.New("Codex output exceeds the response limit")
				}
				data := output.restore(raw, limit, nil)
				response = gjson.GetBytes(data, "response")
				if output.size > 0 && len(response.Get("output").Array()) == 0 {
					return nil, errors.New("could not restore Codex output")
				}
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
	return nil, errors.New("Codex stream closed without a terminal response")
}
