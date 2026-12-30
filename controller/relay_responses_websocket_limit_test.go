package controller

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestResponsesWebSocketFirstFrameTimeout(t *testing.T) {
	saved := constant.ResponsesWebSocketFirstFrameTimeoutSeconds
	t.Cleanup(func() { constant.ResponsesWebSocketFirstFrameTimeoutSeconds = saved })
	require.Equal(t, time.Minute, constant.ResponsesWebSocketFirstFrameTimeout())
	for _, invalid := range []int{-1, 0, 301} {
		constant.ResponsesWebSocketFirstFrameTimeoutSeconds = invalid
		require.Equal(t, time.Minute, constant.ResponsesWebSocketFirstFrameTimeout())
	}
	constant.ResponsesWebSocketFirstFrameTimeoutSeconds = 1
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set(common.RequestIdKey, "partial-upload") })
	router.GET("/v1/responses", RelayResponsesWebSocket)
	server := httptest.NewServer(router)
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/v1/responses", nil)
	require.NoError(t, err)
	defer conn.Close()

	// Flush a non-final fragment and leave the message incomplete.
	writer, err := conn.NextWriter(websocket.TextMessage)
	require.NoError(t, err)
	_, err = writer.Write([]byte(`{"type":"response.create","input":"` + strings.Repeat("x", 16<<10)))
	require.NoError(t, err)
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	_, data, err := conn.ReadMessage()
	require.NoError(t, err)
	event := gjson.ParseBytes(data)
	require.EqualValues(t, 408, event.Get("status").Int())
	require.Equal(t, "request_timeout", event.Get("error.code").Str)
	message := event.Get("error.message").Str
	require.Contains(t, message, "response.create")
	require.Contains(t, message, "request id: partial-upload")
	require.NotContains(t, message, "read tcp")
	require.NotContains(t, message, "127.0.0.1")
	_, _, err = conn.ReadMessage()
	require.Error(t, err)
}

func TestResponsesWebSocketAdvertisesLargeFrameLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("large WebSocket message")
	}
	saved := constant.ResponsesWebSocketMaxMessageMB
	constant.ResponsesWebSocketMaxMessageMB = 24
	t.Cleanup(func() { constant.ResponsesWebSocketMaxMessageMB = saved })
	router := gin.New()
	router.GET("/v1/responses", RelayResponsesWebSocket)
	server := httptest.NewServer(router)
	defer server.Close()
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/v1/responses", nil)
	require.NoError(t, err)
	defer conn.Close()
	require.Equal(t, strconv.Itoa(24<<20), resp.Header.Get("x-codex-websocket-max-message-bytes"))
	// Reach model validation (before channel selection), not a 1009 close.
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.create","input":"`+strings.Repeat("A", 17<<20)+`"}`)))
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(10*time.Second)))
	_, data, err := conn.ReadMessage()
	require.NoError(t, err)
	require.Contains(t, string(data), "model is required")
}
