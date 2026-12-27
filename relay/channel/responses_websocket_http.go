package channel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// UseResponsesWebSocket controls only the optional HTTP/SSE to WS bridge.
func UseResponsesWebSocket(info *relaycommon.RelayInfo) bool {
	return info != nil && info.ChannelMeta != nil && info.ChannelOtherSettings.UseResponsesWebSocket &&
		SupportsResponsesWebSocketUpstream(info.ChannelType)
}

// SupportsResponsesWebSocketUpstream reports whether the channel adapter has
// a known Responses WebSocket endpoint. Downstream WebSocket clients can still
// use channels without this capability through the SSE bridge.
func SupportsResponsesWebSocketUpstream(channelType int) bool {
	switch channelType {
	case constant.ChannelTypeOpenAI, constant.ChannelTypeAzure, constant.ChannelTypeCodex:
		return true
	default:
		return false
	}
}

func responsesWebSocketFields(requestBody io.Reader) (map[string]json.RawMessage, error) {
	var payload map[string]json.RawMessage
	if err := common.DecodeJson(requestBody, &payload); err != nil {
		return nil, err
	}
	if payload == nil {
		return nil, errors.New("Responses request must be a JSON object")
	}
	if raw, ok := payload["background"]; ok {
		var background bool
		if err := common.Unmarshal(raw, &background); err != nil || background {
			return nil, errors.New("background generation is not supported with upstream Responses WebSocket")
		}
	}
	delete(payload, "background")
	delete(payload, "stream")
	return payload, nil
}

func doResponsesWebSocketRequest(a Adaptor, c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (httpResponse *http.Response, requestErr error) {
	info.UpstreamTransport = types.RelayTransportWebSocket
	defer func() {
		// A fallback POST owns its own timing and response capture.
		if info.UpstreamTransport == types.RelayTransportHTTP {
			return
		}
		if requestErr != nil || (httpResponse != nil && httpResponse.StatusCode != http.StatusOK) {
			info.MarkUpstreamRequestEnd()
		}
		if httpResponse != nil && httpResponse.Body != nil && common.IsRequestDetailLoggingEnabled() {
			var capture common.RequestDetailBodyCapture
			httpResponse.Body = struct {
				io.Reader
				io.Closer
			}{io.TeeReader(httpResponse.Body, &capture), httpResponse.Body}
			c.Set("upstream_response_body_buf", &capture)
		}
	}()
	decodeStart := time.Now()
	fields, err := responsesWebSocketFields(requestBody)
	info.RecordPreparationDuration("ws_decode", time.Since(decodeStart))
	if err != nil {
		return responsesWebSocketHTTPError(http.StatusBadRequest, "invalid_request_error", err.Error()), nil
	}
	if service.ResponsesSSEFallbackActive(c.Request.Context(), info.ChannelId) {
		return doResponsesHTTP(a, c, info, fields, true)
	}
	// Keep the converted request before WS-only fields, scoped identifiers
	// and automatic deltas. RawMessage values are replaced, never edited.
	fallbackFields := maps.Clone(fields)
	fields["type"] = json.RawMessage(`"response.create"`)
	if info.OpenAIAccountID > 0 {
		headers, headerErr := ResolveHeaderOverride(info, c)
		if headerErr != nil {
			return nil, headerErr
		}
		lite := strings.EqualFold(strings.TrimSpace(headers[strings.ToLower(constant.ResponsesLiteHeader)]), "true")
		if err = PrepareCodexAccountFields(fields, info, true, lite); err != nil {
			return responsesWebSocketHTTPError(http.StatusBadRequest, "invalid_request_error", err.Error()), nil
		}
	} else {
		delete(fields, "stream_options")
	}
	target, err := prepareWebSocketTarget(a, c, info)
	if err != nil {
		return nil, err
	}
	defer func() {
		if target.turnState != "" && requestErr == nil && httpResponse != nil && httpResponse.StatusCode == http.StatusOK {
			httpResponse.Header.Set(codexTurnStateHeader, target.turnState)
		}
	}()
	if fields["client_metadata"] != nil && strings.EqualFold(strings.TrimSpace(target.header.Get(constant.ResponsesLiteHeader)), "true") {
		if err := ApplyResponsesLiteMetadata(fields); err != nil {
			return responsesWebSocketHTTPError(http.StatusBadRequest, "invalid_request_error", err.Error()), nil
		}
	}
	wire := common.RequestBodyInfo{Encoding: "identity"}
	planStart := time.Now()
	turn, cached, delta := planResponsesContinuation(c, info, target, fields, &wire)
	info.RecordPreparationDuration("ws_plan", time.Since(planStart))
	var body *responsesWebSocketBody
	var data []byte
	var event dto.ResponsesStreamResponse
	for {
		if cached != nil {
			info.MarkUpstreamRequestStart()
			body = newResponsesWebSocketBody(c.Request.Context(), cached.conn, info)
			body.born, body.limit, info.ResponsesWebSocketDeflate = cached.born, cached.limit, cached.deflate
			body.frameMetadata = cached.frameMetadata
			start := time.Now()
			ready := body.preflight(cached)
			wire.WSPreflightMS = common.GetPointer(time.Since(start).Milliseconds())
			if !ready {
				wire.WSMissReason = "stale"
				_ = body.Close()
				body, cached, delta = nil, nil, nil
			} else {
				info.MarkUpstreamResponseHeader()
			}
		}
		if err = c.Request.Context().Err(); err != nil {
			if body != nil {
				_ = body.Close()
			}
			return nil, err
		}
		payload := delta
		if payload == nil {
			payload, err = marshalWSFrame(fields, cached, target.header)
			if err != nil {
				if body != nil {
					_ = body.Close()
				}
				return nil, err
			}
		}
		if body == nil {
			wire.WSInputSaved = 0
			start := time.Now()
			body, httpResponse, err = dialResponsesWebSocketBody(c, info, target)
			wire.WSDialMS = common.GetPointer(time.Since(start).Milliseconds())
			if body == nil {
				if httpResponse != nil && httpResponse.StatusCode == http.StatusForbidden {
					info.ResponsesSSEFallbackStarted = service.StartResponsesSSEFallback(c.Request.Context(), info.ChannelId)
					if fallbackFields != nil {
						_ = httpResponse.Body.Close()
						return doResponsesHTTP(a, c, info, fallbackFields, true)
					}
				}
				common.SetContextKey(c, constant.ContextKeyUpstreamRequestBodyInfo, wire)
				return httpResponse, err
			}
		}
		body.turn, body.automatic = turn, delta != nil
		payload, body.releaseAssets, wire.WSImageURLs = RewriteResponsesWebSocketImages(info, payload)
		if body.limit > 0 && int64(len(payload)) > body.limit {
			wire.WSInputSaved = 0
			common.SetContextKey(c, constant.ContextKeyUpstreamRequestBodyInfo, wire)
			_ = body.Close()
			return responsesWebSocketHTTPError(http.StatusRequestEntityTooLarge, "request_too_large", fmt.Sprintf("upstream WebSocket message exceeds %d bytes", body.limit)), nil
		}
		wire.WSReused, wire.WSDelta = cached != nil, delta != nil
		// Even a later redial after a rejected synthetic parent must not
		// switch transports once a frame was sent.
		fallbackFields = nil
		wire.WSDeflate, err = WriteResponsesWebSocketFrame(body.conn, payload, info.ResponsesWebSocketDeflate)
		if err != nil {
			wire.WSInputSaved = 0
			common.SetContextKey(c, constant.ContextKeyUpstreamRequestBodyInfo, wire)
			_ = body.Close()
			return nil, types.NewError(fmt.Errorf("write Responses WebSocket request: %w", err), types.ErrorCodeDoRequestFailed, types.ErrOptionWithSkipRetry())
		}
		wire.Size = common.GetPointer(int64(len(payload)))
		common.SetContextKey(c, constant.ContextKeyUpstreamRequestBodyInfo, wire)
		data, event, err = body.readEvent()
		if err != nil {
			_ = body.Close()
			// After a successful write a disconnect is ambiguous: never duplicate a generation.
			return nil, types.NewError(err, types.ErrorCodeDoRequestFailed, types.ErrOptionWithSkipRetry())
		}
		// Retry only a gateway-injected ID explicitly rejected before any output.
		// Never replay a client's own continuation or an interrupted stream.
		if delta != nil && (event.Type == "error" || event.Type == "response.error") &&
			(event.Code == "previous_response_not_found" || (event.Error != nil && event.Error.Code == "previous_response_not_found")) {
			_ = body.Close()
			wire.WSMissReason = "rejected"
			wire.WSDelta, wire.WSReused, wire.WSDeflate = false, false, false
			wire.WSImageURLs = 0
			wire.Size = nil
			body, cached, delta = nil, nil, nil
			continue
		}
		break
	}
	info.MarkUpstreamFirstByte()
	if response := responsesWebSocketEventError(event); response != nil {
		CaptureCodexInterruption(info, event)
		_ = body.Close()
		return response, nil
	}
	if info.IsStream {
		body.queueEvent(data, event)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       body,
		}, nil
	}
	defer body.Close()
	defer info.MarkUpstreamRequestEnd()
	for {
		if response := responsesWebSocketEventError(event); response != nil {
			CaptureCodexInterruption(info, event)
			return response, nil
		}
		if event.Type == "response.cancelled" || event.Type == "response.canceled" {
			CaptureCodexInterruption(info, event)
			return nil, types.NewError(errors.New("upstream response cancelled"), types.ErrorCodeBadResponse, types.ErrOptionWithSkipRetry())
		}
		if isResponsesWebSocketTerminal(event.Type) {
			// Keep the original response object, including fields unknown to our DTO.
			var envelope struct {
				Response json.RawMessage `json:"response"`
			}
			if err = common.Unmarshal(data, &envelope); err != nil {
				return nil, err
			}
			if event.Type == "response.completed" {
				body.finish(data)
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(envelope.Response))}, nil
		}
		data, event, err = body.readEvent()
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeDoRequestFailed, types.ErrOptionWithSkipRetry())
		}
	}
}

// A rejected handshake is an ordinary HTTP response, including Retry-After.
func dialResponsesWebSocketBody(c *gin.Context, info *relaycommon.RelayInfo, target *webSocketTarget) (*responsesWebSocketBody, *http.Response, error) {
	conn, handshake, err := target.dial(c, info)
	if err != nil {
		if handshake != nil && handshake.StatusCode != http.StatusSwitchingProtocols {
			return nil, handshake, nil
		}
		if handshake != nil && handshake.Body != nil {
			_ = handshake.Body.Close()
		}
		return nil, nil, err
	}
	conn.SetReadLimit(constant.ResponsesWebSocketMessageLimit())
	body := newResponsesWebSocketBody(c.Request.Context(), conn, info)
	if handshake != nil {
		body.frameMetadata = handshake.Header.Get(wsFrameMetadataHeader) == "client_metadata"
		body.limit, _ = strconv.ParseInt(handshake.Header.Get(constant.ResponsesWebSocketLimitHeader), 10, 64)
	}
	return body, nil, nil
}

func responsesWebSocketHTTPError(status int, code, message string) *http.Response {
	payload, _ := common.Marshal(map[string]any{"error": types.OpenAIError{Type: code, Code: code, Message: message}})
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(payload))}
}

func responsesWebSocketEventError(event dto.ResponsesStreamResponse) *http.Response {
	if event.Type != "error" && event.Type != "response.failed" && event.Type != "response.error" {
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
		upstreamError.Message = "upstream Responses WebSocket returned " + event.Type
	}
	status := event.Status
	if status < 400 || status > 599 {
		status = http.StatusBadGateway
	}
	payload, _ := common.Marshal(map[string]any{"error": upstreamError})
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(payload))}
}

func isResponsesWebSocketTerminal(eventType string) bool {
	switch eventType {
	case "response.completed", "response.incomplete", "response.failed", "response.error", "error", "response.cancelled", "response.canceled":
		return true
	default:
		return false
	}
}

// responsesWebSocketBody exposes one WebSocket response as an SSE response body.
// Reads provide backpressure; Close and context cancellation interrupt ReadMessage.
type responsesWebSocketBody struct {
	info          *relaycommon.RelayInfo
	conn          *websocket.Conn
	cancel        context.CancelFunc
	closeOnce     sync.Once
	pending       []byte
	terminal      bool
	idleTimeout   time.Duration
	turn          *wsContinuation
	output        CodexOutput
	automatic     bool
	releaseAssets func()
	frameMetadata bool
	born          time.Time
	limit         int64
	ctx           context.Context
	stop, stopped chan struct{}
	firstRead     <-chan wsFrame
}

func newResponsesWebSocketBody(parent context.Context, conn *websocket.Conn, info *relaycommon.RelayInfo) *responsesWebSocketBody {
	var ctx context.Context
	var cancel context.CancelFunc
	if common.RelayTimeout > 0 {
		ctx, cancel = context.WithTimeout(parent, time.Duration(common.RelayTimeout)*time.Second)
	} else {
		ctx, cancel = context.WithCancel(parent)
	}
	idleTimeout := time.Duration(constant.StreamingTimeout) * time.Second
	if idleTimeout <= 0 {
		idleTimeout = helper.DefaultStreamingTimeout
	}
	body := &responsesWebSocketBody{info: info, conn: conn, ctx: ctx, cancel: cancel, idleTimeout: idleTimeout,
		born: time.Now(), stop: make(chan struct{}), stopped: make(chan struct{})}
	go func() {
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		defer close(body.stopped)
		for {
			select {
			case <-body.stop:
				return
			case <-ctx.Done():
				_ = conn.Close()
				return
			case <-ticker.C:
				if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
					cancel()
					_ = conn.Close()
					return
				}
			}
		}
	}()
	return body
}

func (b *responsesWebSocketBody) Close() error {
	b.finish(nil)
	return nil
}

func (b *responsesWebSocketBody) finish(completed []byte) {
	b.closeOnce.Do(func() {
		if b.releaseAssets != nil {
			b.releaseAssets()
			b.releaseAssets = nil
		}
		// Detach the old cancellation/ping loop before the next request can lease the socket.
		close(b.stop)
		<-b.stopped
		defer b.cancel()
		if b.ctx.Err() != nil || !b.cacheCompleted(completed) {
			_ = b.conn.Close()
		}
	})
}

type wsFrame struct {
	kind int
	data []byte
	err  error
}

// ReadResponsesFrame bounds decoded bytes on both native and bridged sockets.
// Gorilla's own read limit covers only the compressed wire payload.
func ReadResponsesFrame(conn *websocket.Conn) (int, []byte, error) {
	kind, r, err := conn.NextReader()
	if err != nil {
		return 0, nil, err
	}
	limit := constant.ResponsesWebSocketMessageLimit()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(data)) > limit {
		return 0, nil, websocket.ErrReadLimit
	}
	return kind, data, err
}

// Keep exactly one reader while parked. This services control frames immediately
// (notably the peer's idle replacement close), without retaining a request. On
// checkout it becomes the first response reader; a frame before pong is a miss.
func (s *idleResponsesSocket) watch(pool *responsesSocketPool) {
	s.nonce = strconv.FormatInt(time.Now().UnixNano(), 10)
	s.ready = make(chan struct{}, 1)
	s.first = make(chan wsFrame, 1)
	s.conn.SetPongHandler(func(value string) error {
		if value == s.nonce {
			select {
			case s.ready <- struct{}{}:
			default:
			}
		}
		return nil
	})
	_ = s.conn.SetReadDeadline(time.Time{}) // idle timer closes the socket
	go func() {
		kind, data, err := ReadResponsesFrame(s.conn)
		s.conn.SetPongHandler(nil)
		pool.discard(s) // no-op once the lease has been taken
		s.first <- wsFrame{kind, data, err}
	}()
}

func (b *responsesWebSocketBody) preflight(s *idleResponsesSocket) bool {
	b.firstRead = s.first
	deadline := time.Now().Add(3 * time.Second)
	if err := b.conn.WriteControl(websocket.PingMessage, []byte(s.nonce), deadline); err != nil {
		return false
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-s.ready:
		// The watch goroutine owns Gorilla reads; net.Conn deadlines can be
		// updated concurrently with a pending read.
		return b.conn.UnderlyingConn().SetReadDeadline(time.Now().Add(b.idleTimeout)) == nil
	case <-s.first:
		return false
	case <-b.ctx.Done():
		return false
	case <-timer.C:
		return false
	}
}

func (b *responsesWebSocketBody) readEvent() ([]byte, dto.ResponsesStreamResponse, error) {
	var event dto.ResponsesStreamResponse
	var kind int
	var data []byte
	var err error
	if b.firstRead != nil {
		frame := <-b.firstRead
		b.firstRead = nil
		kind, data, err = frame.kind, frame.data, frame.err
	} else {
		_ = b.conn.SetReadDeadline(time.Now().Add(b.idleTimeout))
		kind, data, err = ReadResponsesFrame(b.conn)
	}
	if err != nil {
		return nil, event, fmt.Errorf("upstream Responses WebSocket ended before a terminal event: %w", err)
	}
	if kind != websocket.TextMessage {
		return nil, event, errors.New("upstream Responses WebSocket returned a non-text message")
	}
	if err = common.Unmarshal(data, &event); err != nil || event.Type == "" {
		return nil, event, errors.New("upstream Responses WebSocket returned an invalid event")
	}
	if (event.Type == "response.cancelled" || event.Type == "response.canceled") && (b.info.ChannelMeta == nil || b.info.OpenAIAccountID == 0) {
		return nil, event, errors.New("upstream response cancelled")
	}
	data, err = relaycommon.StripUpstreamWindowEvent(data, event)
	if err != nil {
		return nil, event, err
	}
	// Existing HTTP/SSE consumers use the Responses API's completed event.
	if event.Type == "response.done" {
		event.Type = "response.completed"
		data, err = sjson.SetBytes(data, "type", event.Type)
		if err != nil {
			return nil, event, err
		}
	}
	if (event.Type == "response.completed" || event.Type == "response.incomplete") && event.Response == nil {
		return nil, event, errors.New("upstream Responses WebSocket terminal event has no response")
	}
	if b.automatic && gjson.GetBytes(data, "response.previous_response_id").Exists() {
		data, err = sjson.SetBytes(data, "response.previous_response_id", nil)
		if err != nil {
			return nil, event, err
		}
	}
	b.info.CaptureUpstreamWindowEvent(event)
	// WebSocket messages can contain pretty-printed JSON. SSE requires each
	// JSON payload on one data line for the existing stream scanner.
	// Use RawMessage via the common wrapper rather than changing numeric values.
	encoded, err := common.Marshal(json.RawMessage(data))
	if err != nil {
		return nil, event, err
	}
	// Repair the same bytes read by SSE, buffered JSON and the continuation cache.
	managed := b.info.ChannelMeta != nil && b.info.OpenAIAccountID > 0
	if managed {
		limit := int(constant.ResponsesWebSocketMessageLimit())
		if b.info.IsStream {
			limit = min(limit, helper.StreamScannerBufferSize()-len("data: \n"))
		}
		originalSize := len(encoded)
		encoded = b.output.Process(b.info, encoded, &event, limit)
		if b.turn != nil && (b.output.synthesized || (len(encoded) != originalSize && (len(b.output.unindexed) > 0 || b.output.maxIndex >= len(b.output.indexed)))) {
			b.turn.count = 0
		}
	} else {
		b.output.observe(encoded, event)
	}
	if event.Type == "response.completed" || event.Type == "response.incomplete" {
		if !managed && len(event.Response.Output) == 0 {
			encoded = b.restoreOutput(encoded)
		}
		b.output = CodexOutput{}
	}
	return encoded, event, nil
}

func (b *responsesWebSocketBody) queueEvent(data []byte, event dto.ResponsesStreamResponse) {
	b.pending = append([]byte("data: "), data...)
	b.pending = append(b.pending, '\n', '\n')
	b.terminal = isResponsesWebSocketTerminal(event.Type)
	if event.Type == "response.completed" {
		b.finish(data)
	} else if b.terminal {
		_ = b.Close()
	}
}

func (b *responsesWebSocketBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(b.pending) == 0 {
		if b.terminal {
			return 0, io.EOF
		}
		data, event, err := b.readEvent()
		if err != nil {
			_ = b.Close()
			return 0, err
		}
		b.queueEvent(data, event)
	}
	n := copy(p, b.pending)
	b.pending = b.pending[n:]
	return n, nil
}
