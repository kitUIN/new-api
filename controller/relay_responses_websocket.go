package controller

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var responsesWebSocketUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		// API clients generally omit Origin. Browser origin restrictions remain a
		// deployment concern, consistent with the existing Realtime endpoint.
		return true
	},
}

func RelayResponsesWebSocket(c *gin.Context) {
	// Global limits can still reject the HTTP upgrade. Group limits need the
	// session identity from the first frame, and run exactly once per socket.
	if setting.ModelRequestRateLimitEnabled && setting.HasGroupRateLimits() {
		relayResponsesWebSocket(c, true)
		return
	}
	middleware.WithModelRequestRateLimit(c, func() { relayResponsesWebSocket(c, false) })
}

func relayResponsesWebSocket(c *gin.Context, limitAfterFrame bool) {
	limit := constant.ResponsesWebSocketMessageLimit()
	header := http.Header{}
	header.Set(constant.ResponsesWebSocketLimitHeader, strconv.FormatInt(limit, 10))
	client, err := responsesWebSocketUpgrader.Upgrade(c.Writer, c.Request, header)
	if err != nil {
		logger.LogError(c, "upgrade Responses WebSocket failed: "+err.Error())
		return
	}
	defer client.Close()
	client.SetReadLimit(limit)
	timeout := constant.ResponsesWebSocketFirstFrameTimeout()
	_ = client.SetReadDeadline(time.Now().Add(timeout))
	messageType, firstFrame, err := client.ReadMessage()
	_ = client.SetReadDeadline(time.Time{})
	if err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			logger.LogWarn(c, fmt.Sprintf("Responses WebSocket first response.create timed out after %s", timeout))
			_ = relay.WriteResponsesWebSocketError(c, client, http.StatusRequestTimeout, string(types.ErrorCodeRequestTimeout), dto.ErrResponsesWebSocketCreateTimeout)
			return
		}
		_ = relay.WriteResponsesWebSocketError(c, client, http.StatusBadRequest, string(types.ErrorCodeInvalidRequest), errors.New("failed to read the first WebSocket message"))
		return
	}
	if messageType != websocket.TextMessage {
		_ = relay.WriteResponsesWebSocketError(c, client, http.StatusBadRequest, string(types.ErrorCodeInvalidRequest), errors.New("the first WebSocket message must be a text response.create event"))
		return
	}
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(firstFrame)
	if err != nil {
		_ = relay.WriteResponsesWebSocketError(c, client, http.StatusBadRequest, string(types.ErrorCodeInvalidRequest), err)
		return
	}
	if event.Model == "" {
		_ = relay.WriteResponsesWebSocketError(c, client, http.StatusBadRequest, string(types.ErrorCodeInvalidRequest), errors.New("model is required in the first response.create event"))
		return
	}
	hasBackground, err := dto.HasOpenAIResponsesWebSocketBackground(firstFrame)
	if err != nil {
		_ = relay.WriteResponsesWebSocketError(c, client, http.StatusBadRequest, string(types.ErrorCodeInvalidRequest), err)
		return
	}
	if hasBackground {
		_ = relay.WriteResponsesWebSocketError(c, client, http.StatusBadRequest, string(types.ErrorCodeInvalidRequest), errors.New("background is not supported in Responses WebSocket mode"))
		return
	}

	// Distribute normally parses the HTTP body. Supplying the already-read
	// first frame preserves the existing token, group, affinity, and channel
	// selection semantics without consuming the WebSocket frame twice.
	c.Request.Body = io.NopCloser(bytes.NewReader(firstFrame))
	c.Request.ContentLength = int64(len(firstFrame))
	c.Request.Header.Set("Content-Type", "application/json")
	middleware.SetOpenAIAbortHandler(c, func(statusCode int, message string, code string) {
		_ = relay.WriteResponsesWebSocketError(c, client, statusCode, code, errors.New(message))
	})
	middleware.SkipDistributorPostAffinity(c)
	if limitAfterFrame {
		middleware.WithModelRequestRateLimit(c, func() {
			routeResponsesWebSocket(c, client, event, firstFrame)
		})
		return
	}
	routeResponsesWebSocket(c, client, event, firstFrame)
}

func routeResponsesWebSocket(c *gin.Context, client *websocket.Conn, event *dto.OpenAIResponsesWebSocketEvent, firstFrame []byte) {
	middleware.Distribute()(c)
	if c.IsAborted() {
		return
	}
	common.CleanupBodyStorage(c)
	c.Request.Body = http.NoBody
	c.Request.ContentLength = 0

	info, err := relaycommon.GenRelayInfo(c, types.RelayFormatOpenAIResponsesWebSocket, &event.OpenAIResponsesRequest, client)
	if err != nil {
		_ = relay.WriteResponsesWebSocketError(c, client, http.StatusInternalServerError, string(types.ErrorCodeGenRelayInfoFailed), err)
		return
	}

	var finalErr *types.NewAPIError
	if event.Generate == nil || *event.Generate {
		defer func() { service.FinishRelay(c, info, finalErr, false) }()
		if finalErr = beginRoutedRelayLog(c, info); finalErr != nil {
			_ = relay.WriteResponsesWebSocketError(c, client, finalErr.StatusCode, string(finalErr.GetErrorCode()), finalErr)
			return
		}
	} else if err := service.ClaimRelaySessionRoute(c); err != nil {
		_ = relay.WriteResponsesWebSocketError(c, client, http.StatusServiceUnavailable, string(types.ErrorCodeGetChannelFailed), err)
		return
	}
	retryParam := service.NewRelayAttempts(c, info)
	defer retryParam.FinishFailure(info)
	for {
		selectedChannel, channelErr := getChannel(c, info, retryParam)
		if channelErr != nil {
			finalErr = retryParam.SelectionError(channelErr)
			break
		}
		addUsedChannel(c, selectedChannel.Id)
		first, dialErr := relay.DialResponsesWebSocketUpstream(c, info, event, firstFrame)
		if dialErr == nil {
			finalErr = nil
			retryParam.DiscardFailure()
			if info.TargetWs != nil {
				service.RecordChannelAffinity(c, selectedChannel.Id)
			}
			if runErr := relay.RunResponsesWebSocket(c, info, first); runErr != nil && !websocket.IsCloseError(runErr, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				finalErr = types.NewError(runErr, types.ErrorCodeBadResponse)
				logger.LogError(c, "Responses WebSocket relay ended: "+runErr.Error())
			}
			return
		}
		finalErr = dialErr
		// Invalid first-round input or a configured rejection is not a failed
		// handshake. Do not record a channel outage or retry it elsewhere.
		if dialErr.GetErrorCode() != types.ErrorCodeChannelResponsesWebSocketDialFailed {
			retryParam.DiscardFailure()
			break
		}
		info.LastError = dialErr
		processChannelError(c, *types.NewChannelError(selectedChannel.Id, selectedChannel.Type, selectedChannel.Name, selectedChannel.ChannelInfo.IsMultiKey, common.GetContextKeyString(c, constant.ContextKeyChannelKey), selectedChannel.GetAutoBan()), dialErr, info)
		if !retryParam.Failed(info, selectedChannel.Id, dialErr) {
			break
		}
	}
	if finalErr == nil {
		finalErr = types.NewError(errors.New("no Responses WebSocket channel is available"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	statusCode := finalErr.StatusCode
	if statusCode == 0 {
		statusCode = http.StatusBadGateway
	}
	_ = relay.WriteResponsesWebSocketError(c, client, statusCode, string(finalErr.GetErrorCode()), finalErr)
}
