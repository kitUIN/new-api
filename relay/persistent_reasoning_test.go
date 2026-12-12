package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestPersistentReasoningResponsesHTTP(t *testing.T) {
	service.InitHttpClient()
	const body = `{"model":"gpt-6.3-astra","input":"hello","tools":[{"type":"clock"}],"reasoning":{"summary":"auto","experimental":{"persistent":{"deadline":"24h","id":9007199254740993},"flag":false,"count":0}},"temperature":0,"top_p":0,"top_logprobs":0,"include":["message.output_text.logprobs","reasoning.encrypted_content"]}`
	for _, passthrough := range []bool{false, true} {
		received := make(chan string, 1)
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, _ := io.ReadAll(r.Body)
			received <- string(data)
			// Stop before settlement; this test only checks the outbound request.
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"test upstream"}}`)
		}))
		defer upstream.Close()
		c, _ := newResponsesWebSocketTestContext(t)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		defer common.CleanupBodyStorage(c)
		common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-6.3-astra")
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
		common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: passthrough})
		var req dto.OpenAIResponsesRequest
		require.NoError(t, common.UnmarshalBodyReusable(c, &req))
		info := relaycommon.GenRelayInfoResponses(c, &req)
		apiErr := ResponsesHelper(c, info)
		require.NotNil(t, apiErr)
		require.Contains(t, apiErr.Error(), "test upstream")
		payload := <-received
		other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 1, 0, 1)
		require.Equal(t, "persistent", other["reasoning_effort"])
		require.NotContains(t, other, "reasoning_effort_auto")
		if passthrough {
			require.Equal(t, body, payload)
			continue
		}
		require.Equal(t, gjson.Get(body, "reasoning").Raw, gjson.Get(payload, "reasoning").Raw)
		require.Equal(t, "clock", gjson.Get(payload, "tools.0.type").Str)
		require.JSONEq(t, `["reasoning.encrypted_content"]`, gjson.Get(payload, "include").Raw)
		for _, field := range []string{"temperature", "top_p", "top_logprobs"} {
			require.False(t, gjson.Get(payload, field).Exists())
		}
	}
}

func TestPersistentReasoningWebSocketRounds(t *testing.T) {
	for _, channelType := range []int{constant.ChannelTypeOpenAI, constant.ChannelTypeAzure, constant.ChannelTypeCodex} {
		c, info := newResponsesWebSocketTestContext(t)
		common.SetContextKey(c, constant.ContextKeyChannelType, channelType)
		common.SetContextKey(c, constant.ContextKeyChannelModelMapping, `{"gpt-4o":"gpt-6.3-astra-2026-12-11"}`)
		for i, tc := range []struct{ fields, effort string }{
			{`"model":"gpt-4o","reasoning":{"effort":"disabled"}`, "persistent"},
			{`"reasoning":{"experimental":{"persistent":{"deadline":"24h"}}}`, "persistent"},
			{`"reasoning":{"effort":"low"},"input":[{"type":"configuration_update","reasoning":{"effort":"disabled"}},{"type":"configuration_update","reasoning":{"effort":"bogus"}}]`, "persistent"},
			{`"input":[{"type":"configuration_update","reasoning":{"effort":"disabled"}}]`, "persistent"},
			{`"reasoning":{"effort":"low"},"input":[{"type":"configuration_update","reasoning":{"effort":"disabled"}},{"type":"configuration_update","reasoning":{"effort":"max"}}]`, "max"},
			{`"reasoning":{"effort":"medium"}`, "medium"},
		} {
			raw := []byte(`{"type":"response.create","generate":false,"logprobs":false,` + tc.fields + `}`)
			event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
			require.NoError(t, err)
			round, payload, apiErr := prepareResponsesWebSocketRound(c, info, event, raw, int64(i+1))
			require.Nil(t, apiErr)
			require.Equal(t, tc.effort, round.ReasoningEffort, "channel %d, frame %s", channelType, raw)
			require.False(t, round.ReasoningEffortAuto)
			require.Equal(t, tc.effort != "persistent", gjson.GetBytes(payload, "logprobs").Exists())
			require.Equal(t, "gpt-6.3-astra-2026-12-11", gjson.GetBytes(payload, "model").Str)
			for _, field := range []string{"reasoning", "input", "generate"} {
				require.Equal(t, gjson.GetBytes(raw, field).Raw, gjson.GetBytes(payload, field).Raw, "channel %d, frame %s", channelType, raw)
			}
		}
	}
}

func TestPersistentReasoningSteeringInheritsTurnUpdate(t *testing.T) {
	s, client, provider, db := newSteeringTestSession(t)
	common.SetContextKey(s.c, constant.ContextKeyChannelModelMapping, `{"gpt-4o":"gpt-6.3-astra"}`)
	create := []byte(`{"type":"response.create","model":"gpt-4o","reasoning":{"effort":"low"},"input":[{"type":"configuration_update","reasoning":{"effort":"disabled"}},{"role":"user","content":"start"}]}`)
	require.Nil(t, s.handleClientFrame(websocket.TextMessage, create))
	require.Equal(t, "low", gjson.Get(readSteeringFrame(t, provider), "reasoning.effort").Str)
	sendSteeringUpstreamEvent(t, s, client, `{"type":"response.created","response":{"id":"resp_1"}}`)
	sendSteeringSubmission(t, s, provider, "resp_1", "continue")
	sendSteeringUpstreamEvent(t, s, client, `{"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":20,"output_tokens":3,"total_tokens":23}}}`)
	sendSteeringUpstreamEvent(t, s, client, `{"type":"response.created","response":{"id":"resp_2","previous_response_id":"resp_1"}}`)
	require.Equal(t, "persistent", s.round.ReasoningEffort)
	require.False(t, s.round.ReasoningEffortAuto)
	require.JSONEq(t, `[{"role":"user","content":"continue"}]`, string(s.round.Request.(*dto.OpenAIResponsesRequest).Input))
	sendSteeringUpstreamEvent(t, s, client, `{"type":"response.completed","response":{"id":"resp_2","usage":{"input_tokens":21,"output_tokens":4,"total_tokens":25}}}`)
	assertSteeringBilling(t, db, []int{20, 21}, []int{3, 4})
}

func TestPersistentReasoningChatAndResponsesConversion(t *testing.T) {
	for _, fields := range []string{
		`"reasoning_effort":"disabled"`,
		`"reasoning":{"experimental":{"persistent":{}},"summary":"auto"}`,
	} {
		var req dto.GeneralOpenAIRequest
		require.NoError(t, common.UnmarshalJsonStr(`{"model":"gpt-6.3-astra","messages":[{"role":"user","content":"hello"}],`+fields+`}`, &req))
		converted, err := service.ChatCompletionsRequestToResponsesRequest(&req)
		require.NoError(t, err)
		require.Equal(t, "persistent", converted.GPT63TurnEffort())
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI, UpstreamModelName: req.Model}}
		_, err = (&openai.Adaptor{}).ConvertOpenAIRequest(nil, info, &req)
		require.NoError(t, err)
		require.Equal(t, "persistent", info.ReasoningEffort)
		require.False(t, info.ReasoningEffortAuto)
		if len(req.Reasoning) > 0 {
			require.Empty(t, req.ReasoningEffort)
			require.Equal(t, "auto", converted.Reasoning.Summary)
		} else {
			require.Equal(t, "disabled", req.ReasoningEffort)
			require.Equal(t, "disabled", converted.Reasoning.Effort)
		}
	}
}
