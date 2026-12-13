package controller

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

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
