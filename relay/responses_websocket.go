package relay

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const (
	responsesWebSocketStateIdle       = "idle"
	responsesWebSocketStateWarming    = "warming"
	responsesWebSocketStateGenerating = "generating"
	responsesWebSocketStateClosing    = "closing"

	responsesWebSocketPongTimeout    = 75 * time.Second
	responsesWebSocketPingInterval   = 25 * time.Second
	responsesWebSocketReconnectAfter = 55 * time.Minute
	responsesWebSocketMaxLifetime    = time.Hour
)

var errResponsesWebSocketExpired = errors.New("Responses WebSocket connection expired; reconnect to continue")

type ResponsesWebSocketStats struct {
	ActiveConnections int64
	ConnectionMillis  int64
	UpstreamDialFails int64
	Rounds            int64
	SuccessfulRounds  int64
}

var responsesWebSocketStats struct {
	activeConnections atomic.Int64
	connectionMillis  atomic.Int64
	upstreamDialFails atomic.Int64
	rounds            atomic.Int64
	successfulRounds  atomic.Int64
}

func GetResponsesWebSocketStats() ResponsesWebSocketStats {
	return ResponsesWebSocketStats{
		ActiveConnections: responsesWebSocketStats.activeConnections.Load(),
		ConnectionMillis:  responsesWebSocketStats.connectionMillis.Load(),
		UpstreamDialFails: responsesWebSocketStats.upstreamDialFails.Load(),
		Rounds:            responsesWebSocketStats.rounds.Load(),
		SuccessfulRounds:  responsesWebSocketStats.successfulRounds.Load(),
	}
}

func WriteResponsesWebSocketError(c *gin.Context, ws *websocket.Conn, status int, code string, err error) error {
	if ws == nil {
		return errors.New("websocket connection is nil")
	}
	message := "request failed"
	// Only fixed local diagnostics may bypass the domain filter, which
	// otherwise hides the required event name as "***.create".
	switch {
	case errors.Is(err, dto.ErrResponsesWebSocketCreateRequired):
		message = dto.ErrResponsesWebSocketCreateRequired.Error()
	case errors.Is(err, dto.ErrResponsesWebSocketCreateTimeout):
		message = dto.ErrResponsesWebSocketCreateTimeout.Error()
	case err != nil:
		message = common.MaskSensitiveInfo(err.Error())
	}
	if c != nil {
		requestID := c.GetString(common.RequestIdKey)
		if requestID == "" || !strings.Contains(message, requestID) {
			message = common.MessageWithRequestId(message, requestID)
		}
	}
	message = types.LimitErrorMessageForResponse(message)
	if strings.TrimSpace(code) == "" {
		code = string(types.ErrorCodeInvalidRequest)
	}
	payload, marshalErr := common.Marshal(dto.NewOpenAIResponsesWebSocketErrorEvent(status, code, message))
	if marshalErr != nil {
		return marshalErr
	}
	_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return ws.WriteMessage(websocket.TextMessage, payload)
}

// ResponsesWebSocketStart holds the first converted create for one dial attempt.
// Do not run the override pipeline twice: header conditions can depend on body
// edits, and the exact payload that produced the handshake must be sent once.
type ResponsesWebSocketStart struct {
	event     *dto.OpenAIResponsesWebSocketEvent
	round     *relaycommon.RelayInfo
	payload   []byte
	converted []byte // unframed first request, only needed until the handshake completes
}

func DialResponsesWebSocketUpstream(c *gin.Context, info *relaycommon.RelayInfo, event *dto.OpenAIResponsesWebSocketEvent, raw []byte) (*ResponsesWebSocketStart, *types.NewAPIError) {
	if info == nil {
		return nil, types.NewError(errors.New("relay info is nil"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}
	info.InitChannelMeta(c)
	info.TargetWs = nil
	info.UpstreamTransport = types.RelayTransportWebSocket
	if !info.ChannelOtherSettings.IsResponsesWebSocketEnabled() || !channel.SupportsResponsesWebSocketUpstream(info.ChannelType) ||
		service.ResponsesSSEFallbackActive(c.Request.Context(), info.ChannelId) {
		info.UpstreamTransport = types.RelayTransportHTTP
	}
	if event == nil {
		return nil, types.NewError(errors.New("missing first response.create"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}
	first, apiErr := prepareResponsesWebSocketStart(c, info, event, raw)
	if apiErr != nil {
		return nil, apiErr
	}
	defer func() { first.converted = nil }()
	if info.UpstreamTransport == types.RelayTransportHTTP {
		return first, nil
	}
	// Keep handshake timing on the connection and billing on the round. Each
	// attempt gets fresh overrides, including when the next channel has none.
	info.RuntimeHeadersOverride = first.round.RuntimeHeadersOverride
	info.CodexSessionID = first.round.CodexSessionID
	info.CodexRoutingHint = first.round.CodexRoutingHint
	info.CodexCompactionV2 = first.round.CodexCompactionV2
	info.UseRuntimeHeadersOverride = first.round.UseRuntimeHeadersOverride
	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return nil, types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)
	target, err := channel.DoWssRequest(adaptor, c, info, nil)
	if err != nil {
		dialErr := types.NewErrorWithStatusCode(err, types.ErrorCodeChannelResponsesWebSocketDialFailed, http.StatusBadGateway)
		var upstream *types.NewAPIError
		if errors.As(err, &upstream) {
			dialErr.UpstreamStatusCode = upstream.UpstreamStatusCode
			forbidden := upstream.UpstreamStatusCode == http.StatusForbidden
			if forbidden || unsupportedResponsesWebSocketHandshake(upstream.UpstreamStatusCode) {
				// No create has been sent. Reuse the conversion and overrides
				// from this attempt, before WS-only Codex normalization.
				if forbidden {
					first.round.ResponsesSSEFallbackStarted = service.StartResponsesSSEFallback(c.Request.Context(), info.ChannelId)
				}
				info.UpstreamTransport = types.RelayTransportHTTP
				first.payload, apiErr = prepareResponsesSSEPayload(first.round, first.converted, raw)
				if apiErr != nil {
					return nil, apiErr
				}
				return first, nil
			}
		}
		if !model.SkipRelayHealthStats(c, info, dialErr) {
			responsesWebSocketStats.upstreamDialFails.Add(1)
		}
		return nil, dialErr
	}
	info.TargetWs = target
	return first, nil
}

func prepareResponsesWebSocketStart(c *gin.Context, info *relaycommon.RelayInfo, event *dto.OpenAIResponsesWebSocketEvent, raw []byte) (*ResponsesWebSocketStart, *types.NewAPIError) {
	setResponsesWebSocketBodyInfo(c, raw, true)
	round, converted, apiErr := convertResponsesWebSocketRound(c, info, event, 1)
	if apiErr != nil {
		return nil, apiErr
	}
	payload, apiErr := responsesWebSocketPayload(info, round, converted, raw, event)
	if apiErr != nil {
		return nil, apiErr
	}
	return &ResponsesWebSocketStart{event: event, round: round, payload: payload, converted: converted}, nil
}

type responsesWebSocketFrame struct {
	messageType int
	data        []byte
	err         error
	sseResult   *responsesSSEResult
}

type responsesWebSocketSession struct {
	output          channel.CodexOutput
	c               *gin.Context
	connectionInfo  *relaycommon.RelayInfo
	client          *websocket.Conn
	upstream        *websocket.Conn
	sse             *responsesSSEBridge
	state           string
	round           *relaycommon.RelayInfo
	roundImages     wsImageLeases
	roundNumber     int64
	connectionModel string
	steering        responsesWebSocketSteering
}

type wsImageLeases []func()

func (leases *wsImageLeases) release() {
	for _, release := range *leases {
		if release != nil {
			release()
		}
	}
	*leases = nil
}

func RunResponsesWebSocket(c *gin.Context, info *relaycommon.RelayInfo, first *ResponsesWebSocketStart) error {
	reconnect := time.NewTimer(responsesWebSocketReconnectAfter)
	lifetime := time.NewTimer(responsesWebSocketMaxLifetime)
	defer reconnect.Stop()
	defer lifetime.Stop()
	return runResponsesWebSocket(c, info, first, reconnect.C, lifetime.C)
}

func runResponsesWebSocket(c *gin.Context, info *relaycommon.RelayInfo, first *ResponsesWebSocketStart, reconnect, lifetime <-chan time.Time) error {
	if info == nil || info.ClientWs == nil || (info.TargetWs == nil && info.UpstreamTransport != types.RelayTransportHTTP) || first == nil || first.round == nil || first.event == nil {
		return errors.New("responses websocket connections are not initialized")
	}
	session := &responsesWebSocketSession{
		c:               c,
		connectionInfo:  info,
		client:          info.ClientWs,
		upstream:        info.TargetWs,
		state:           responsesWebSocketStateIdle,
		connectionModel: info.OriginModelName,
	}
	startedAt := time.Now()
	responsesWebSocketStats.activeConnections.Add(1)
	defer func() {
		responsesWebSocketStats.activeConnections.Add(-1)
		responsesWebSocketStats.connectionMillis.Add(time.Since(startedAt).Milliseconds())
		session.refundRound()
		session.state = responsesWebSocketStateClosing
		info.ResponsesWebSocketState = responsesWebSocketStateClosing
	}()
	done := make(chan struct{})
	clientFrames := make(chan responsesWebSocketFrame, 1)
	upstreamFrames := make(chan responsesWebSocketFrame, 1)
	var readers sync.WaitGroup
	defer func() {
		close(done)
		_ = session.client.Close()
		if session.upstream != nil {
			_ = session.upstream.Close()
		} else {
			session.sse.stop()
		}
		readers.Wait()
	}()

	session.configureConnection(session.client)
	if session.upstream != nil {
		session.configureConnection(session.upstream)
	} else {
		session.sse = &responsesSSEBridge{frames: upstreamFrames}
	}
	// Adopt the routed reservation and pre-charge once after transport
	// selection. Do not retain a converted first frame for the session lifetime.
	apiErr := session.admitRound(first.round, first.event, true)
	if apiErr == nil {
		apiErr = session.writeCreate(first.payload)
	}
	*first = ResponsesWebSocketStart{}
	if apiErr != nil {
		_ = WriteResponsesWebSocketError(c, session.client, apiErr.StatusCode, string(apiErr.GetErrorCode()), apiErr)
		return apiErr
	}

	readers.Add(1)
	go func() {
		defer readers.Done()
		readResponsesWebSocketFrames(session.client, clientFrames, done)
	}()
	if session.upstream != nil {
		readers.Add(1)
		go func() {
			defer readers.Done()
			readResponsesWebSocketFrames(session.upstream, upstreamFrames, done)
		}()
	}

	pingTicker := time.NewTicker(responsesWebSocketPingInterval)
	defer pingTicker.Stop()

	reconnectPending := false
	for {
		// Rotate between rounds, after forwarding the terminal event. Pending
		// steering and tool results still depend on this upstream connection.
		if reconnectPending && session.canReconnect() {
			session.closeForReconnect()
			return nil
		}
		select {
		case frame := <-clientFrames:
			if frame.err != nil {
				session.markRoundDisconnect(relaycommon.StreamEndReasonClientGone, frame.err)
				_ = writeWebSocketClose(session.upstream, websocket.CloseGoingAway, "client disconnected")
				return frame.err
			}
			if apiErr := session.handleClientFrame(frame.messageType, frame.data); apiErr != nil {
				_ = WriteResponsesWebSocketError(c, session.client, apiErr.StatusCode, string(apiErr.GetErrorCode()), apiErr)
			}
		case frame := <-upstreamFrames:
			if session.sse != nil {
				if err := session.handleSSEFrame(frame); err != nil {
					session.markRoundDisconnect(relaycommon.StreamEndReasonClientGone, err)
					return err
				}
				continue
			}
			if frame.err != nil {
				session.markRoundDisconnect(relaycommon.StreamEndReasonUpstreamDisconnect, frame.err)
				session.refundRound()
				if session.forwardRetryClose(frame.err) {
					return nil
				}
				if !websocket.IsCloseError(frame.err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
					_ = WriteResponsesWebSocketError(c, session.client, http.StatusBadGateway, string(types.ErrorCodeBadResponse), errors.New("upstream websocket disconnected"))
				}
				_ = writeWebSocketClose(session.client, websocket.CloseGoingAway, "upstream disconnected")
				return frame.err
			}
			if err := session.handleUpstreamFrame(frame.messageType, frame.data); err != nil {
				if errors.Is(err, errResponsesWebSocketExpired) {
					session.closeForReconnect()
					return nil
				}
				session.refundRound()
				var apiErr *types.NewAPIError
				if errors.As(err, &apiErr) {
					_ = WriteResponsesWebSocketError(c, session.client, apiErr.StatusCode, string(apiErr.GetErrorCode()), apiErr)
				} else {
					_ = WriteResponsesWebSocketError(c, session.client, http.StatusBadGateway, string(types.ErrorCodeBadResponse), err)
				}
				return err
			}
		case <-pingTicker.C:
			deadline := time.Now().Add(10 * time.Second)
			if err := session.client.WriteControl(websocket.PingMessage, nil, deadline); err != nil {
				session.markRoundDisconnect(relaycommon.StreamEndReasonClientGone, err)
				return err
			}
			if session.upstream == nil {
				continue
			}
			if err := session.upstream.WriteControl(websocket.PingMessage, nil, deadline); err != nil {
				session.markRoundDisconnect(relaycommon.StreamEndReasonUpstreamDisconnect, err)
				return err
			}
		case <-c.Request.Context().Done():
			session.markRoundDisconnect(relaycommon.StreamEndReasonClientGone, c.Request.Context().Err())
			return c.Request.Context().Err()
		case <-reconnect:
			reconnectPending = true
		case <-lifetime:
			session.markRoundDisconnect(relaycommon.StreamEndReasonUpstreamDisconnect, errResponsesWebSocketExpired)
			session.closeForReconnect()
			return nil
		}
	}
}

func (s *responsesWebSocketSession) canReconnect() bool {
	return s.state == responsesWebSocketStateIdle && s.round == nil &&
		len(s.steering.pending) == 0 && !s.steering.waitingForInput
}

// Preserve retryable transport signals without forwarding arbitrary upstream
// text, emitting a synthetic HTTP error, or replaying an in-flight generation.
func (s *responsesWebSocketSession) forwardRetryClose(err error) bool {
	var closeErr *websocket.CloseError
	if !errors.As(err, &closeErr) {
		return false
	}
	var reason string
	switch closeErr.Code {
	case websocket.CloseServiceRestart:
		reason = "upstream restarting; reconnect to continue"
	case websocket.CloseTryAgainLater:
		reason = "upstream unavailable; try again later"
		if closeErr.Text == "session preempted by a newer connection" {
			reason = closeErr.Text
		}
	default:
		return false
	}
	logger.LogWarn(s.c, fmt.Sprintf("Responses WebSocket upstream close %d: %s", closeErr.Code, reason))
	_ = writeWebSocketClose(s.client, closeErr.Code, reason)
	return true
}

func (s *responsesWebSocketSession) closeForReconnect() {
	// Let the client reconnect and reconstruct any connection-local context.
	// Never replay a create or an accepted steer: generation may have started.
	_ = writeWebSocketClose(s.client, websocket.CloseServiceRestart, "connection lifetime reached; reconnect to continue")
	_ = writeWebSocketClose(s.upstream, websocket.CloseNormalClosure, "connection lifetime reached")
}

func (s *responsesWebSocketSession) configureConnection(conn *websocket.Conn) {
	conn.SetReadLimit(constant.ResponsesWebSocketMessageLimit())
	_ = conn.SetReadDeadline(time.Now().Add(responsesWebSocketPongTimeout))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(responsesWebSocketPongTimeout))
	})
}

func readResponsesWebSocketFrames(conn *websocket.Conn, output chan<- responsesWebSocketFrame, done <-chan struct{}) {
	for {
		messageType, data, err := channel.ReadResponsesFrame(conn)
		if err != nil {
			select {
			case output <- responsesWebSocketFrame{err: err}:
			case <-done:
			}
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(responsesWebSocketPongTimeout))
		select {
		case output <- responsesWebSocketFrame{messageType: messageType, data: data}:
		case <-done:
			return
		}
	}
}

func writeWebSocketClose(conn *websocket.Conn, code int, message string) error {
	if conn == nil {
		return nil
	}
	return conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, message), time.Now().Add(5*time.Second))
}

func (s *responsesWebSocketSession) handleClientFrame(messageType int, data []byte) *types.NewAPIError {
	receivedAt := time.Now()
	if messageType != websocket.TextMessage {
		return types.NewErrorWithStatusCode(errors.New("only text WebSocket messages are supported"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	var envelope struct {
		Type string `json:"type"`
	}
	if err := common.Unmarshal(data, &envelope); err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	var apiErr *types.NewAPIError
	switch strings.TrimSpace(envelope.Type) {
	case dto.OpenAIResponsesWebSocketEventTypeInterrupt:
		return s.handleInterrupt(data)
	case dto.OpenAIResponsesWebSocketEventTypeSteer:
		apiErr = s.handleSteer(data)
	case dto.OpenAIResponsesWebSocketEventTypeCreate:
		apiErr = s.handleCreate(data)
	default:
		return types.NewErrorWithStatusCode(errors.New("unsupported Responses WebSocket event type"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	// Only the first create goes through the distributor. Refresh activity
	// on accepted creates and steers, never on pings or interrupt retries.
	if apiErr == nil {
		service.RefreshRelaySessionActivity(s.c, receivedAt)
	}
	return apiErr
}

func (s *responsesWebSocketSession) handleCreate(data []byte) *types.NewAPIError {
	if s.state != responsesWebSocketStateIdle || (len(s.steering.pending) > 0 && !s.steering.waitingForInput) {
		return types.NewErrorWithStatusCode(errors.New("a response is already in progress on this connection"), types.ErrorCodeInvalidRequest, http.StatusConflict, types.ErrOptionWithSkipRetry())
	}
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(data)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	if len(s.steering.pending) > 0 && event.PreviousResponseID != s.steering.responseID {
		return types.NewErrorWithStatusCode(errors.New("pending steering requires a response.create with the same previous_response_id"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	if event.Model == "" {
		event.Model = s.connectionModel
	}
	if event.Model != s.connectionModel {
		return types.NewErrorWithStatusCode(
			fmt.Errorf("model %q does not match connection model %q", event.Model, s.connectionModel),
			types.ErrorCodeInvalidRequest,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	hasBackground, err := dto.HasOpenAIResponsesWebSocketBackground(data)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	if hasBackground {
		return types.NewErrorWithStatusCode(errors.New("background is not supported in Responses WebSocket mode"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	if s.sse != nil {
		if err := s.sse.resolveWarmup(event); err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
	}
	payload, apiErr := s.startRound(event, data, true)
	if apiErr != nil {
		return apiErr
	}
	return s.writeCreate(payload)
}

func (s *responsesWebSocketSession) writeCreate(payload []byte) *types.NewAPIError {
	if s.sse != nil {
		return s.startSSE(payload)
	}
	payload, release, images := channel.RewriteResponsesWebSocketImages(s.round, payload)
	if release != nil {
		s.roundImages = append(s.roundImages, release)
	}
	// The connection handshake belongs to connectionInfo; usage logs are
	// generated from a fresh RelayInfo for each response.create.
	s.round.MarkUpstreamRequestStart()
	s.round.UpstreamFrameSent = true
	compressed, err := channel.WriteResponsesWebSocketFrame(s.upstream, payload, s.connectionInfo.ResponsesWebSocketDeflate)
	if err != nil {
		s.markRoundDisconnect(relaycommon.StreamEndReasonUpstreamDisconnect, err)
		s.refundRound()
		return types.NewErrorWithStatusCode(err, types.ErrorCodeChannelResponsesWebSocketDialFailed, http.StatusBadGateway)
	}
	common.SetContextKey(s.c, constant.ContextKeyUpstreamRequestBodyInfo, common.RequestBodyInfo{
		Size: common.GetPointer(int64(len(payload))), Encoding: "identity",
		WSDeflate: compressed, WSImageURLs: images,
	})
	return nil
}

func setResponsesWebSocketBodyInfo(c *gin.Context, data []byte, clientCreate bool) {
	// Automatic steering continuations have no new client create payload.
	if clientCreate {
		images, audio := common.CountRequestMedia(data)
		size := int64(len(data))
		common.SetContextKey(c, constant.ContextKeyClientRequestBodyInfo, common.RequestBodyInfo{
			Size: &size, RawSize: &size, Encoding: "identity", ImageCount: images, AudioCount: audio,
		})
	} else {
		common.SetContextKey(c, constant.ContextKeyClientRequestBodyInfo, nil)
	}
	common.SetContextKey(c, constant.ContextKeyUpstreamRequestBodyInfo, nil)
}

func (s *responsesWebSocketSession) startRound(event *dto.OpenAIResponsesWebSocketEvent, data []byte, clientCreate bool) ([]byte, *types.NewAPIError) {
	if s.sse != nil && len(s.steering.pending) > 0 {
		if err := s.mergeSSESteering(event); err != nil {
			return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
	}
	setResponsesWebSocketBodyInfo(s.c, data, clientCreate)
	round, payload, apiErr := prepareResponsesWebSocketRound(s.c, s.connectionInfo, event, data, s.roundNumber+1)
	if apiErr != nil {
		return nil, apiErr
	}
	return payload, s.admitRound(round, event, clientCreate)
}

func (s *responsesWebSocketSession) admitRound(round *relaycommon.RelayInfo, event *dto.OpenAIResponsesWebSocketEvent, clientCreate bool) *types.NewAPIError {
	if !clientCreate {
		// Incremental successors may omit the parent's configuration_update.
		round.ReasoningEffort = s.steering.reasoningEffort
		round.ReasoningEffortAuto = s.steering.autoEffort
	} else if s.sse == nil && len(s.steering.pending) > 0 {
		// Native WS servers prepend queued steering themselves. On SSE the
		// bridge already merged it before conversion and billing.
		request, err := common.DeepCopy(&event.OpenAIResponsesRequest)
		if err != nil {
			return types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
		}
		request.Input, err = s.steering.continuationInput(event.Input)
		if err != nil {
			return types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
		}
		round.Request = request
		billingInput, err := helper.BuildBillingExprRequestInputFromRequest(request, round.RequestHeaders)
		if err != nil {
			return types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
		}
		round.BillingRequestInput = &billingInput
	}
	generate := event.Generate == nil || *event.Generate
	if apiErr := service.BeginRelayLog(s.c, round); apiErr != nil {
		service.FinishRelay(s.c, round, apiErr, false)
		return apiErr
	}
	if apiErr := preConsumeResponsesWebSocketRound(s.c, round, generate); apiErr != nil {
		service.FinishRelay(s.c, round, apiErr, false)
		return apiErr
	}
	s.roundNumber++
	s.round = round
	if generate {
		s.state = responsesWebSocketStateGenerating
	} else {
		s.state = responsesWebSocketStateWarming
	}
	s.connectionInfo.ResponsesWebSocketState = s.state
	if s.sse != nil {
		s.sse.submitted = s.steering.pending
	}
	// The upstream consumes queued steering on the successor turn.
	s.roundImages = s.steering.images
	s.steering = responsesWebSocketSteering{
		request:         event,
		reasoningEffort: round.ReasoningEffort,
		autoEffort:      round.ReasoningEffortAuto,
	}
	return nil
}

func (s *responsesWebSocketSession) handleUpstreamFrame(messageType int, data []byte) error {
	if messageType == websocket.BinaryMessage {
		return errors.New("upstream Responses WebSocket returned an unsupported binary message")
	}
	if messageType != websocket.TextMessage {
		return nil
	}
	var event dto.OpenAIResponsesWebSocketServerEvent
	if err := common.Unmarshal(data, &event); err != nil {
		logger.LogError(s.c, "failed to parse Responses WebSocket upstream event: "+err.Error())
	} else {
		data, err = relaycommon.StripUpstreamWindowEvent(data, event.ResponsesStreamResponse)
		if err != nil {
			return err
		}
		// Admit automatic successors before exposing response.created to the
		// client. A pricing/quota failure terminates the upstream connection.
		if apiErr := s.observeResponseCreated(event.ResponsesStreamResponse); apiErr != nil {
			return apiErr
		}
		if s.round != nil {
			// Match HTTP/SSE timing: the first upstream event may be a lifecycle
			// event, while downstream TTFT still waits for a token-bearing delta.
			s.round.MarkUpstreamFirstByte()
			s.round.SendResponseCount++
		}
		if s.round != nil && s.round.ChannelMeta != nil && s.round.OpenAIAccountID > 0 && (event.Response == nil || event.Response.ID == "" || s.steering.responseID == "" || event.Response.ID == s.steering.responseID) {
			data = s.output.Process(s.round, data, &event.ResponsesStreamResponse, int(constant.ResponsesWebSocketMessageLimit()))
		}
		s.observeSteeringEvent(event)
		s.observeFirstToken(event.ResponsesStreamResponse)
		s.handleUpstreamEvent(event.ResponsesStreamResponse)
		if isResponsesWebSocketExpired(event.ResponsesStreamResponse) {
			// Accounting above retains the upstream failure and refunds the
			// unfinished round. A transport close prompts reconnection instead
			// of exposing a non-retryable 400 on an unusable connection.
			return errResponsesWebSocketExpired
		}
	}
	_ = s.client.SetWriteDeadline(time.Now().Add(30 * time.Second))
	err := s.client.WriteMessage(messageType, data)
	if err != nil {
		s.markRoundDisconnect(relaycommon.StreamEndReasonClientGone, err)
	}
	return err
}

func isResponsesWebSocketExpired(event dto.ResponsesStreamResponse) bool {
	if event.Type != "error" {
		return false
	}
	message := event.Message
	if event.Error != nil {
		if code, ok := event.Error.Code.(string); ok && code == "websocket_connection_limit_reached" {
			return true
		}
		message = event.Error.Message
	}
	// Some compatible upstreams omit the code. Match the lifetime message
	// narrowly so concurrency limits and ordinary request errors pass through.
	message = strings.ToLower(strings.TrimSpace(message))
	return strings.HasPrefix(message, "responses websocket connection limit reached (60 minutes)") &&
		strings.Contains(message, "create a new websocket connection")
}

func (s *responsesWebSocketSession) observeFirstToken(event dto.ResponsesStreamResponse) {
	if s.round == nil || event.Delta == "" {
		return
	}

	// Responses WebSocket sends control and lifecycle events before generated
	// content. Only token-bearing deltas count toward TTFT; audio.delta carries
	// Base64 audio bytes rather than a token and is intentionally excluded.
	switch event.Type {
	case "response.output_text.delta",
		"response.refusal.delta",
		"response.function_call_arguments.delta",
		"response.reasoning_summary_text.delta",
		"response.reasoning_text.delta",
		"response.mcp_call_arguments.delta",
		"response.code_interpreter_call_code.delta",
		"response.custom_tool_call_input.delta",
		"response.audio.transcript.delta",
		"response.shell_call_command.delta":
		s.round.SetFirstResponseTime()
	}
}

func (s *responsesWebSocketSession) handleUpstreamEvent(event dto.ResponsesStreamResponse) {
	if event.Response != nil && event.Response.ID != "" && s.steering.responseID != "" && event.Response.ID != s.steering.responseID {
		return
	}
	switch event.Type {
	case "response.completed", "response.done", "response.incomplete":
		if s.round != nil {
			s.round.CaptureUpstreamWindowEvent(event)
		}
		if event.Response != nil {
			service.BindCodexResponse(s.round, event.Response.ID)
		}
		s.steering.waitingForInput = responsesWebSocketNeedsClientInput(event.Response)
		s.completeRound(event.Response)
	case dto.ResponsesOutputTypeItemDone:
		s.round.ObserveResponsesTool(event.Item, event.OutputIndex)
	case "response.cancelled", "response.canceled":
		s.steering.images.release()
		s.steering = responsesWebSocketSteering{}
		s.markRoundDisconnect(relaycommon.StreamEndReasonUpstreamDisconnect, errors.New("upstream response cancelled"))
		if event.Response != nil && event.Response.Usage != nil && (event.Response.Usage.TotalTokens > 0 || event.Response.Usage.InputTokens > 0 || event.Response.Usage.OutputTokens > 0) {
			s.completeRound(event.Response)
		} else {
			s.refundRound()
		}
	case "response.failed", "response.error", "error":
		message := event.Message
		if event.Error != nil {
			message = event.Error.Message
		} else if event.Response != nil && event.Response.GetOpenAIError() != nil {
			message = event.Response.GetOpenAIError().Message
		}
		if message == "" {
			message = "upstream response failed"
		}
		apiErr := types.NewError(errors.New(message), types.ErrorCodeBadResponse)
		if event.Status >= 400 && event.Status < 600 {
			apiErr.StatusCode = event.Status
		}
		if s.round != nil && s.round.ChannelMeta != nil && s.round.OpenAIAccountID > 0 {
			channel.CaptureCodexInterruption(s.round, event)
			if s.round.CodexInterruptedUsage != nil {
				s.steering.images.release()
				s.steering = responsesWebSocketSteering{}
				s.markRoundDisconnect(relaycommon.StreamEndReasonUpstreamDisconnect, apiErr)
				s.round.LastError = apiErr
				s.completeRound(event.Response)
				return
			}
		}
		if s.round != nil && !model.SkipRelayHealthStats(s.c, s.round, apiErr) {
			responsesWebSocketStats.rounds.Add(1)
		}
		s.abortRound(apiErr)
	}
}

func (s *responsesWebSocketSession) completeRound(response *dto.OpenAIResponsesResponse) {
	if s.round == nil {
		s.state = responsesWebSocketStateIdle
		s.connectionInfo.ResponsesWebSocketState = s.state
		return
	}
	s.round.MarkUpstreamRequestEnd()
	s.round.ObserveResponsesOutput(response)
	usage := &dto.Usage{}
	if response != nil && response.Usage != nil {
		usage.ApplyResponsesUsage(response.Usage)
		if response.HasImageGenerationCall() && s.round.ChannelMeta != nil && len(s.round.GeneratedImages) > 0 {
			s.c.Set("image_generation_call", true)
			s.c.Set("image_generation_call_quality", response.GetQuality())
			s.c.Set("image_generation_call_size", response.GetSize())
		}
	}
	s.settleRound(usage)
}

func (s *responsesWebSocketSession) settleRound(usage *dto.Usage) {
	s.roundImages.release()
	if shouldRecordResponsesWebSocketConsumption(s.state, usage) {
		if usage.TotalTokens > 0 && !s.round.PriceData.FreeModel && s.round.Billing == nil {
			if apiErr := service.PreConsumeBilling(s.c, 0, s.round); apiErr != nil {
				logger.LogError(s.c, "failed to initialize deferred Responses WebSocket billing: "+apiErr.Error())
			}
		}
		baseRequestID := s.c.GetString(common.RequestIdKey)
		s.c.Set(common.RequestIdKey, s.round.RequestId)
		service.PostTextConsumeQuota(s.c, s.round, usage, []string{"Responses WebSocket 回合"})
		s.c.Set(common.RequestIdKey, baseRequestID)
	}
	responsesWebSocketStats.rounds.Add(1)
	if model.RelayInterruptionStatus(s.c, s.round, nil) == "" {
		responsesWebSocketStats.successfulRounds.Add(1)
		if s.state != responsesWebSocketStateWarming {
			service.RecordRelayGroupOutcome(s.c, s.round, nil)
		}
	}
	service.FinishRelay(s.c, s.round, nil, false)
	s.output = channel.CodexOutput{}
	s.round = nil
	s.state = responsesWebSocketStateIdle
	s.connectionInfo.ResponsesWebSocketState = s.state
}

func shouldRecordResponsesWebSocketConsumption(state string, usage *dto.Usage) bool {
	return state != responsesWebSocketStateWarming || (usage != nil && usage.TotalTokens > 0)
}

func isResponsesWebSocketClientDisconnect(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) {
		return !netErr.Timeout()
	}
	return websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway,
		websocket.CloseNoStatusReceived, websocket.CloseAbnormalClosure) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func (s *responsesWebSocketSession) markRoundDisconnect(reason relaycommon.StreamEndReason, err error) {
	if s.sse != nil {
		s.sse.stop()
	}
	if s.round == nil || (reason == relaycommon.StreamEndReasonClientGone && !isResponsesWebSocketClientDisconnect(err)) {
		return
	}
	if s.round.StreamStatus == nil {
		s.round.StreamStatus = relaycommon.NewStreamStatus()
	}
	s.round.StreamStatus.SetEndReason(reason, err)
}

func (s *responsesWebSocketSession) refundRound() {
	s.abortRound(nil)
}

func (s *responsesWebSocketSession) abortRound(apiErr *types.NewAPIError) {
	s.roundImages.release()
	s.steering.images.release()
	if s.round != nil {
		s.round.MarkUpstreamRequestEnd()
		if apiErr != nil && s.state != responsesWebSocketStateWarming {
			service.RecordRelayGroupOutcome(s.c, s.round, apiErr)
		}
	}
	service.FinishRelay(s.c, s.round, apiErr, true)
	s.output = channel.CodexOutput{}
	s.round = nil
	s.steering = responsesWebSocketSteering{}
	s.state = responsesWebSocketStateIdle
	s.connectionInfo.ResponsesWebSocketState = s.state
}

func prepareResponsesWebSocketRound(c *gin.Context, connectionInfo *relaycommon.RelayInfo, event *dto.OpenAIResponsesWebSocketEvent, rawEvent []byte, roundNumber int64) (*relaycommon.RelayInfo, []byte, *types.NewAPIError) {
	round, converted, apiErr := convertResponsesWebSocketRound(c, connectionInfo, event, roundNumber)
	if apiErr != nil {
		return nil, nil, apiErr
	}
	payload, apiErr := responsesWebSocketPayload(connectionInfo, round, converted, rawEvent, event)
	return round, payload, apiErr
}

func convertResponsesWebSocketRound(c *gin.Context, connectionInfo *relaycommon.RelayInfo, event *dto.OpenAIResponsesWebSocketEvent, roundNumber int64) (*relaycommon.RelayInfo, []byte, *types.NewAPIError) {
	request, err := common.DeepCopy(&event.OpenAIResponsesRequest)
	if err != nil {
		return nil, nil, types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}
	round := relaycommon.GenRelayInfoResponsesWebSocket(c, request, connectionInfo.ClientWs)
	round.ResponsesWebSocketWarmup = event.Generate != nil && !*event.Generate
	round.RequestId = responsesWebSocketRoundRequestID(connectionInfo.RequestId, roundNumber)
	round.StartTime = time.Now()
	round.FirstResponseTime = round.StartTime.Add(-time.Second)
	round.InitChannelMeta(c)
	if roundNumber > 1 && round.OpenAIAccountID > 0 {
		blocked, limit := model.OpenAIAccountRestriction(round.OpenAIAccountID, true)
		if limit.Until > 0 {
			return nil, nil, types.NewErrorWithStatusCode(&service.OAuthQuotaError{Limit: limit}, types.ErrorCodeOAuthQuotaLimit, http.StatusTooManyRequests, types.ErrOptionWithSkipRetry())
		}
		if blocked {
			return nil, nil, types.NewErrorWithStatusCode(errors.New("OpenAI account unavailable"), types.ErrorCodeChannelNoAvailableKey, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
		}
	}
	if roundNumber == 1 {
		round.RetryIndex, round.LastError = connectionInfo.RetryIndex, connectionInfo.LastError
	}
	c.Set("image_generation_call", false)
	c.Set("image_generation_call_quality", "")
	c.Set("image_generation_call_size", "")
	billingInput, err := helper.BuildBillingExprRequestInputFromRequest(request, round.RequestHeaders)
	if err != nil {
		return nil, nil, types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}
	round.BillingRequestInput = &billingInput

	filteredToolTypes := getFilteredResponsesToolTypes(round.ChannelOtherSettings)
	if len(filteredToolTypes) > 0 {
		if err = request.RemoveTools(filteredToolTypes...); err != nil {
			return nil, nil, responsesToolFilterError(err)
		}
	}
	if err = helper.ModelMappedHelper(c, round, request); err != nil {
		return nil, nil, types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}
	adaptor := GetAdaptor(round.ApiType)
	if adaptor == nil {
		return nil, nil, types.NewError(fmt.Errorf("invalid api type: %d", round.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(round)
	if connectionInfo.UpstreamTransport == types.RelayTransportHTTP {
		round.IsStream = true
		request.Stream = common.GetPointer(true)
	}
	if round.OpenAIAccountID == 0 && request.StreamOptions != nil {
		request.StreamOptions.ReasoningSummaryDelivery = nil
	}
	converted, err := adaptor.ConvertOpenAIResponsesRequest(c, round, *request)
	if err != nil {
		return nil, nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}
	relaycommon.AppendRequestConversionFromRequest(round, converted)
	payload, err := common.Marshal(converted)
	if err != nil {
		return nil, nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}
	payload, err = relaycommon.RemoveDisabledFields(payload, round.ChannelOtherSettings, false)
	if err != nil {
		return nil, nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}
	if len(round.ParamOverride) > 0 {
		payload, err = applyTextParamOverride(payload, round)
		if err != nil {
			return nil, nil, newAPIErrorFromParamOverride(err)
		}
	}
	if len(filteredToolTypes) > 0 {
		payload, err = removeResponsesToolsFromBody(payload, filteredToolTypes...)
		if err != nil {
			return nil, nil, responsesToolFilterError(err)
		}
	}
	if roundNumber == 1 {
		headers, err := channel.ResolveHeaderOverride(round, c)
		if err != nil {
			return nil, nil, types.NewError(err, types.ErrorCodeChannelHeaderOverrideInvalid, types.ErrOptionWithSkipRetry())
		}
		connectionInfo.ResponsesWebSocketLite = strings.EqualFold(strings.TrimSpace(headers[strings.ToLower(constant.ResponsesLiteHeader)]), "true")
	}
	return round, payload, nil
}

func responsesWebSocketPayload(connection, round *relaycommon.RelayInfo, converted, raw []byte, event *dto.OpenAIResponsesWebSocketEvent) ([]byte, *types.NewAPIError) {
	if connection.UpstreamTransport == types.RelayTransportHTTP {
		return prepareResponsesSSEPayload(round, converted, raw)
	}
	payload, err := mergeResponsesWebSocketEnvelope(converted, raw, event, round.ReasoningEffort, connection.ResponsesWebSocketLite, round)
	if err != nil {
		return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	return payload, nil
}

func preConsumeResponsesWebSocketRound(c *gin.Context, round *relaycommon.RelayInfo, generate bool) *types.NewAPIError {
	meta := round.Request.GetTokenCountMeta()
	if apiErr := checkResponsesWebSocketSensitive(c, meta); apiErr != nil {
		return apiErr
	}
	tokens, err := service.EstimateRequestToken(c, meta, round)
	if err != nil {
		return types.NewError(err, types.ErrorCodeCountTokenFailed, types.ErrOptionWithSkipRetry())
	}
	round.SetEstimatePromptTokens(tokens)
	priceData, err := helper.ModelPriceHelper(c, round, tokens, meta)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeModelPriceError, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	if !generate {
		return nil
	}
	return service.PreConsumeBilling(c, priceData.QuotaToPreConsume, round)
}

func checkResponsesWebSocketSensitive(c *gin.Context, meta *types.TokenCountMeta) *types.NewAPIError {
	if setting.ShouldCheckPromptSensitive() && meta != nil {
		contains, words := service.CheckSensitiveText(meta.CombineText)
		if contains {
			logger.LogWarn(c, "Responses WebSocket sensitive words detected: "+strings.Join(words, ", "))
			return types.NewError(errors.New("sensitive words detected"), types.ErrorCodeSensitiveWordsDetected, types.ErrOptionWithSkipRetry())
		}
	}
	return nil
}

func responsesWebSocketRoundRequestID(base string, roundNumber int64) string {
	suffix := fmt.Sprintf("-%d", roundNumber)
	baseRunes := []rune(base)
	maxBaseRunes := 64 - len([]rune(suffix))
	if maxBaseRunes < 0 {
		maxBaseRunes = 0
	}
	if len(baseRunes) > maxBaseRunes {
		baseRunes = baseRunes[:maxBaseRunes]
	}
	return string(baseRunes) + suffix
}

func responsesWebSocketFields(converted, rawEvent []byte, effort string) (map[string]json.RawMessage, error) {
	var output map[string]json.RawMessage
	if err := common.Unmarshal(converted, &output); err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := common.Unmarshal(rawEvent, &raw); err != nil {
		return nil, err
	}
	if effort == dto.ReasoningEffortPersistent {
		// Unlike top_logprobs, logprobs is not a Responses DTO field. Don't
		// restore this incompatible sampling option as an envelope extension.
		delete(raw, "logprobs")
	}
	requestFields := responsesRequestJSONFields()
	for key, value := range raw {
		if key == "type" || key == "generate" || key == "stream_id" || key == "background" {
			continue
		}
		if _, knownRequestField := requestFields[key]; knownRequestField {
			continue
		}
		if _, exists := output[key]; !exists {
			output[key] = value
		}
	}
	return output, nil
}

func mergeResponsesWebSocketEnvelope(converted, rawEvent []byte, event *dto.OpenAIResponsesWebSocketEvent, effort string, lite bool, round *relaycommon.RelayInfo) ([]byte, error) {
	output, err := responsesWebSocketFields(converted, rawEvent, effort)
	if err != nil {
		return nil, err
	}
	delete(output, "stream")
	delete(output, "background")
	// The managed prompt policy must see generate=false on prewarm frames.
	if event.Generate != nil {
		generateBytes, err := common.Marshal(*event.Generate)
		if err != nil {
			return nil, err
		}
		output["generate"] = generateBytes
	}
	if round != nil && round.OpenAIAccountID > 0 {
		if err := channel.PrepareCodexAccountFields(output, round, true, lite); err != nil {
			return nil, err
		}
	}
	if lite {
		if err := channel.ApplyResponsesLiteMetadata(output); err != nil {
			return nil, err
		}
	}
	typeBytes, err := common.Marshal(dto.OpenAIResponsesWebSocketEventTypeCreate)
	if err != nil {
		return nil, err
	}
	output["type"] = typeBytes
	if event.StreamID != nil {
		streamIDBytes, err := common.Marshal(*event.StreamID)
		if err != nil {
			return nil, err
		}
		output["stream_id"] = streamIDBytes
	}
	return common.Marshal(output)
}

func responsesRequestJSONFields() map[string]struct{} {
	fields := make(map[string]struct{})
	typeOfRequest := reflect.TypeOf(dto.OpenAIResponsesRequest{})
	for i := 0; i < typeOfRequest.NumField(); i++ {
		name := strings.Split(typeOfRequest.Field(i).Tag.Get("json"), ",")[0]
		if name != "" && name != "-" {
			fields[name] = struct{}{}
		}
	}
	return fields
}
