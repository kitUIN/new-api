package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

func newResponsesWebSocketTestContext(t *testing.T) (*gin.Context, *relaycommon.RelayInfo) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-4o")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelId, 1)
	common.SetContextKey(c, constant.ContextKeyChannelName, "test")
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, "https://api.example.com")
	common.SetContextKey(c, constant.ContextKeyChannelKey, "upstream-key")
	common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{})
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{})
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]interface{}{})
	common.SetContextKey(c, constant.ContextKeyChannelHeaderOverride, map[string]interface{}{})
	common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{AcceptUnsetRatioModel: true})
	request := &dto.OpenAIResponsesRequest{Model: "gpt-4o"}
	info := relaycommon.GenRelayInfoResponsesWebSocket(c, request, nil)
	info.RequestId = "request-test"
	return c, info
}

func TestPrepareResponsesWebSocketRoundPreservesEnvelopeAndExplicitZero(t *testing.T) {
	c, info := newResponsesWebSocketTestContext(t)
	raw := []byte(`{
  "type":"response.create",
  "model":"gpt-4o",
  "input":[],
  "generate":false,
  "stream":true,
  "stream_id":"stream_1",
  "previous_response_id":"resp_1",
  "max_output_tokens":0,
  "temperature":0,
  "client_event_id":"evt_1"
}`)
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
	require.NoError(t, err)
	round, payload, apiErr := prepareResponsesWebSocketRound(c, info, event, raw, 1)
	require.Nil(t, apiErr)
	require.Equal(t, "request-test-1", round.RequestId)
	require.True(t, round.ResponsesWebSocketWarmup)

	var output map[string]json.RawMessage
	require.NoError(t, common.Unmarshal(payload, &output))
	require.NotContains(t, output, "stream")
	require.JSONEq(t, `false`, string(output["generate"]))
	require.JSONEq(t, `0`, string(output["max_output_tokens"]))
	require.JSONEq(t, `0`, string(output["temperature"]))
	require.JSONEq(t, `"stream_1"`, string(output["stream_id"]))
	require.JSONEq(t, `"resp_1"`, string(output["previous_response_id"]))
	require.JSONEq(t, `"evt_1"`, string(output["client_event_id"]))
}

func TestResponsesWebSocketRejectsForcedImageGeneration(t *testing.T) {
	c, info := newResponsesWebSocketTestContext(t)
	raw := []byte(`{"type":"response.create","model":"gpt-4o","input":[],"tools":[{"type":"image_generation"}],"tool_choice":{"type":"image_generation"}}`)
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
	require.NoError(t, err)
	for _, n := range []int64{1, 2} {
		_, payload, apiErr := prepareResponsesWebSocketRound(c, info, event, raw, n)
		requireImageGenerationBlocked(t, apiErr)
		require.Empty(t, payload)
	}
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{DisableResponsesImageGenerationFilter: true})
	_, payload, apiErr := prepareResponsesWebSocketRound(c, info, event, raw, 2)
	require.Nil(t, apiErr)
	require.Contains(t, string(payload), `"tool_choice":{"type":"image_generation"}`)
}

func TestResponsesWebSocketScheduledTierUsesRoundStart(t *testing.T) {
	c, connection := newResponsesWebSocketTestContext(t)
	at := time.Now().Unix() - 60
	connection.StartTime = time.Unix(at-60, 0)
	common.SetContextKey(c, constant.ContextKeyRequestStartTime, connection.StartTime)
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{
		ServiceTierMode: dto.ServiceTierFast, ServiceTierSchedule: &dto.ServiceTierSchedule{At: at, Mode: dto.ServiceTierPassthrough},
	})
	connection.InitChannelMeta(c)
	require.Equal(t, "fast", connection.ForcedServiceTier)
	raw := []byte(`{"type":"response.create","model":"gpt-4o","input":[],"service_tier":"ultrafast"}`)
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
	require.NoError(t, err)
	round, payload, apiErr := prepareResponsesWebSocketRound(c, connection, event, raw, 2)
	require.Nil(t, apiErr)
	require.Empty(t, round.ForcedServiceTier)
	require.Equal(t, 8.0, round.GetServiceTierBillingMultiplier())
	var output map[string]json.RawMessage
	require.NoError(t, common.Unmarshal(payload, &output))
	require.JSONEq(t, `"ultrafast"`, string(output["service_tier"]))
}

func TestResponsesWebSocketWarmupMarkerIsPerRound(t *testing.T) {
	c, info := newResponsesWebSocketTestContext(t)
	for i, raw := range []string{
		`{"type":"response.create","model":"gpt-4o","generate":false,"input":[]}`,
		`{"type":"response.create","model":"gpt-4o","input":[]}`,
		`{"type":"response.create","model":"gpt-4o","generate":true,"input":[]}`,
	} {
		event, err := dto.ParseOpenAIResponsesWebSocketEvent([]byte(raw))
		require.NoError(t, err)
		round, _, apiErr := prepareResponsesWebSocketRound(c, info, event, []byte(raw), int64(i+1))
		require.Nil(t, apiErr)
		other := map[string]interface{}{}
		service.AppendRelayTransportInfo(round, other)
		require.Equal(t, true, other["ws"])
		if i == 0 {
			require.Equal(t, true, other["ws_warmup"])
		} else {
			require.NotContains(t, other, "ws_warmup")
		}
	}
	require.False(t, info.ResponsesWebSocketWarmup)
}

func TestResponsesWebSocketCompactionMarkerIsPerRound(t *testing.T) {
	c, info := newResponsesWebSocketTestContext(t)
	for i, raw := range []string{
		`{"type":"response.create","model":"gpt-4o","input":[{"type":"compaction_trigger"}]}`,
		`{"type":"response.create","model":"gpt-4o","input":[{"type":"compaction","encrypted_content":"opaque"}]}`,
	} {
		event, err := dto.ParseOpenAIResponsesWebSocketEvent([]byte(raw))
		require.NoError(t, err)
		round, _, apiErr := prepareResponsesWebSocketRound(c, info, event, []byte(raw), int64(i+1))
		require.Nil(t, apiErr)
		other := map[string]any{}
		service.AppendRelayTransportInfo(round, other)
		_, marked := other["native_compaction_v2"]
		require.Equal(t, i == 0, marked)
	}
}

func TestResponsesWebSocketRoundRequestIDLimitedTo64Runes(t *testing.T) {
	tests := []struct {
		name string
		base string
	}{
		{name: "ascii", base: strings.Repeat("a", 80)},
		{name: "multibyte", base: strings.Repeat("界", 80)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requestID := responsesWebSocketRoundRequestID(test.base, 123)
			require.Len(t, []rune(requestID), 64)
			require.True(t, strings.HasSuffix(requestID, "-123"))
		})
	}
}

func TestDialResponsesWebSocketUpstreamUsesSSEWhenDisabled(t *testing.T) {
	c, info := newResponsesWebSocketTestContext(t)
	disabled := false
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{SupportsResponsesWebSocket: &disabled})

	raw := []byte(`{"type":"response.create","model":"gpt-4o","input":"hi"}`)
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
	require.NoError(t, err)
	first, apiErr := DialResponsesWebSocketUpstream(c, info, event, raw)
	require.Nil(t, apiErr)
	require.Nil(t, info.TargetWs)
	require.Equal(t, types.RelayTransportHTTP, info.UpstreamTransport)
	require.True(t, first.round.IsStream)
	var upstream dto.OpenAIResponsesRequest
	require.NoError(t, common.Unmarshal(first.payload, &upstream))
	require.Equal(t, "gpt-4o", upstream.Model)
	require.True(t, upstream.IsStream(c))
	require.NotContains(t, string(first.payload), "response.create")
}

func TestResponsesWebSocketIncompleteEventReleasesRound(t *testing.T) {
	info := &relaycommon.RelayInfo{ResponsesWebSocketState: responsesWebSocketStateGenerating}
	session := &responsesWebSocketSession{
		connectionInfo: info,
		state:          responsesWebSocketStateGenerating,
	}

	session.handleUpstreamEvent(dto.ResponsesStreamResponse{Type: "response.incomplete"})

	require.Equal(t, responsesWebSocketStateIdle, session.state)
	require.Equal(t, responsesWebSocketStateIdle, info.ResponsesWebSocketState)
	require.Equal(t, time.Hour, responsesWebSocketMaxLifetime)
}

func TestResponsesWebSocketWarmupConsumptionRequiresUsage(t *testing.T) {
	require.False(t, shouldRecordResponsesWebSocketConsumption(responsesWebSocketStateWarming, &dto.Usage{}))
	require.True(t, shouldRecordResponsesWebSocketConsumption(responsesWebSocketStateWarming, &dto.Usage{TotalTokens: 1}))
	require.True(t, shouldRecordResponsesWebSocketConsumption(responsesWebSocketStateGenerating, &dto.Usage{}))
}

func TestResponsesWebSocketTTFTStartsAtFirstToken(t *testing.T) {
	_, round := newResponsesWebSocketTestContext(t)
	round.StartTime = time.Now().Add(-time.Second)
	round.FirstResponseTime = round.StartTime.Add(-time.Second)
	session := &responsesWebSocketSession{round: round}

	for _, event := range []dto.ResponsesStreamResponse{
		{Type: "response.created"},
		{Type: "response.in_progress"},
		{Type: "response.output_item.added"},
		{Type: "response.output_text.delta"},
		{Type: "response.audio.delta", Delta: "base64-audio-bytes"},
	} {
		session.observeFirstToken(event)
	}
	require.False(t, round.FirstResponseTime.After(round.StartTime))

	session.observeFirstToken(dto.ResponsesStreamResponse{
		Type:  "response.output_text.delta",
		Delta: "first token",
	})
	require.True(t, round.FirstResponseTime.After(round.StartTime))

	firstTokenTime := round.FirstResponseTime
	session.observeFirstToken(dto.ResponsesStreamResponse{
		Type:  "response.function_call_arguments.delta",
		Delta: `{"location":`,
	})
	require.Equal(t, firstTokenTime, round.FirstResponseTime)
}

func TestMergeResponsesWebSocketEnvelopePreservesExplicitEmptyStreamID(t *testing.T) {
	raw := []byte(`{"type":"response.create","model":"gpt-4o","stream_id":""}`)
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
	require.NoError(t, err)

	payload, err := mergeResponsesWebSocketEnvelope([]byte(`{"model":"gpt-4o"}`), raw, event, "", false, nil)
	require.NoError(t, err)

	var output map[string]json.RawMessage
	require.NoError(t, common.Unmarshal(payload, &output))
	require.Contains(t, output, "stream_id")
	require.JSONEq(t, `""`, string(output["stream_id"]))
}

func TestResponsesWebSocketSequentialWarmupRounds(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	var receivedMu sync.Mutex
	received := make([]map[string]json.RawMessage, 0, 2)
	receivedSizes := make([]int, 0, 2)
	bodyInfo := make(chan [2]*common.RequestBodyInfo, 1)
	upstreamServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		require.NoError(t, err)
		defer conn.Close()
		for i := 0; i < 2; i++ {
			_, payload, readErr := conn.ReadMessage()
			require.NoError(t, readErr)
			var event map[string]json.RawMessage
			require.NoError(t, common.Unmarshal(payload, &event))
			receivedMu.Lock()
			received = append(received, event)
			receivedSizes = append(receivedSizes, len(payload))
			receivedMu.Unlock()
			require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.failed","response":{"status":"failed"}}`)))
		}
	}))
	defer upstreamServer.Close()

	gateway := gin.New()
	gateway.GET("/v1/responses", func(c *gin.Context) {
		client, err := upgrader.Upgrade(c.Writer, c.Request, nil)
		require.NoError(t, err)
		defer client.Close()
		_, first, err := client.ReadMessage()
		require.NoError(t, err)

		event, err := dto.ParseOpenAIResponsesWebSocketEvent(first)
		require.NoError(t, err)
		common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-4o")
		common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
		common.SetContextKey(c, constant.ContextKeyChannelId, 1)
		common.SetContextKey(c, constant.ContextKeyChannelName, "test")
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstreamServer.URL)
		common.SetContextKey(c, constant.ContextKeyChannelKey, "upstream-key")
		common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{})
		common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{})
		common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]interface{}{})
		common.SetContextKey(c, constant.ContextKeyChannelHeaderOverride, map[string]interface{}{})
		common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{AcceptUnsetRatioModel: true})
		info := relaycommon.GenRelayInfoResponsesWebSocket(c, &dto.OpenAIResponsesRequest{Model: "gpt-4o"}, client)
		info.RequestId = "request-integration"
		start, apiErr := DialResponsesWebSocketUpstream(c, info, event, first)
		require.Nil(t, apiErr)
		_ = RunResponsesWebSocket(c, info, start)
		bodyInfo <- [2]*common.RequestBodyInfo{
			common.GetRequestBodyInfo(c, constant.ContextKeyClientRequestBodyInfo),
			common.GetRequestBodyInfo(c, constant.ContextKeyUpstreamRequestBodyInfo),
		}
	})
	server := httptest.NewServer(gateway)
	defer server.Close()

	clientURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/v1/responses"
	client, _, err := websocket.DefaultDialer.Dial(clientURL, nil)
	require.NoError(t, err)
	defer client.Close()
	require.NoError(t, client.WriteMessage(websocket.TextMessage, []byte(`{"type":"response.create","model":"gpt-4o","generate":false,"input":[]}`)))
	_, firstResponse, err := client.ReadMessage()
	require.NoError(t, err)
	require.Contains(t, string(firstResponse), "response.failed")
	secondFrame := []byte(`{"type":"response.create","generate":false,"previous_response_id":"resp_1","input":[]}`)
	require.NoError(t, client.WriteMessage(websocket.TextMessage, secondFrame))
	_, secondResponse, err := client.ReadMessage()
	require.NoError(t, err)
	require.Contains(t, string(secondResponse), "response.failed")
	_ = client.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "done"), time.Now().Add(time.Second))
	select {
	case info := <-bodyInfo:
		require.NotNil(t, info[0])
		require.NotNil(t, info[1])
		require.EqualValues(t, len(secondFrame), *info[0].Size)
		require.EqualValues(t, len(secondFrame), *info[0].RawSize)
		require.NotNil(t, info[0].ImageCount)
		require.Zero(t, *info[0].ImageCount)
		receivedMu.Lock()
		sentSize := receivedSizes[len(receivedSizes)-1]
		receivedMu.Unlock()
		require.EqualValues(t, sentSize, *info[1].Size)
		require.Equal(t, "identity", info[0].Encoding)
		require.Equal(t, "identity", info[1].Encoding)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for request body metadata")
	}

	require.Eventually(t, func() bool {
		receivedMu.Lock()
		defer receivedMu.Unlock()
		return len(received) == 2
	}, time.Second, 10*time.Millisecond)
	receivedMu.Lock()
	defer receivedMu.Unlock()
	require.JSONEq(t, `false`, string(received[0]["generate"]))
	require.JSONEq(t, `"resp_1"`, string(received[1]["previous_response_id"]))
	require.JSONEq(t, `"gpt-4o"`, string(received[1]["model"]))
}

func TestResponsesWebSocketWindowIsPerAcceptedRound(t *testing.T) {
	c, connection := newResponsesWebSocketTestContext(t)
	session := &responsesWebSocketSession{c: c, connectionInfo: connection}
	for _, tc := range []struct{ kind, meta, want string }{
		{"response.completed", `{"account_id":7,"seven_day_window_id":"first"}`, "first"},
		{"response.done", `{"account_id":7}`, ""},
		{"response.done", `{"account_id":7,"seven_day_window_id":"second"}`, "second"},
	} {
		// A zero-usage warmup exercises the native completion path without billing.
		round := &relaycommon.RelayInfo{ResponsesWebSocketWarmup: true}
		session.round, session.state = round, responsesWebSocketStateWarming
		session.steering.responseID = "accepted"
		var event dto.ResponsesStreamResponse
		require.NoError(t, common.UnmarshalJsonStr(`{"type":"`+tc.kind+`","response":{"id":"wrong","usage":{}},"sub2api":`+tc.meta+`}`, &event))
		session.handleUpstreamEvent(event)
		require.Same(t, round, session.round)
		_, window := round.UpstreamWindow()
		require.Empty(t, window)
		event.Response.ID = "accepted"
		session.handleUpstreamEvent(event)
		require.Nil(t, session.round)
		_, window = round.UpstreamWindow()
		require.Equal(t, tc.want, window)
	}
}
