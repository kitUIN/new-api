package relay

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const astraAudioResponse = `{"id":"resp_audio","object":"response","model":"gpt-6.3-astra","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"heard"}]}],"usage":{"input_tokens":120,"input_tokens_details":{"cached_tokens":20,"audio_tokens":80},"output_tokens":7,"total_tokens":127}}`

func TestAstraAudioRouteRespectsPassthroughAndTextPolicy(t *testing.T) {
	settings := model_setting.GetGlobalSettings()
	old := settings.ChatCompletionsToResponsesPolicy
	settings.ChatCompletionsToResponsesPolicy = model_setting.ChatCompletionsToResponsesPolicy{}
	t.Cleanup(func() { settings.ChatCompletionsToResponsesPolicy = old })
	info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeChatCompletions, ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI}}
	var req dto.GeneralOpenAIRequest
	require.NoError(t, common.UnmarshalJsonStr(`{"model":"gpt-6.3-astra","messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"format":"wav","data":"QQ=="}}]}]}`, &req))
	require.True(t, shouldConvertChatToResponses(info, &req, false))
	require.False(t, shouldConvertChatToResponses(info, &req, true))
	req.Model = "gpt-4o-audio-preview"
	require.False(t, shouldConvertChatToResponses(info, &req, false))
	req.Model = "gpt-6.3-astra"
	req.Messages[0].SetStringContent("hello")
	require.False(t, shouldConvertChatToResponses(info, &req, false))
}

func TestAstraAudioSub2APIRelay(t *testing.T) {
	service.InitHttpClient()
	for _, tc := range []struct {
		name                      string
		chat, stream, passthrough bool
	}{
		{name: "responses"}, {name: "stream", stream: true}, {name: "passthrough", passthrough: true},
		{name: "chat", chat: true}, {name: "chat stream", chat: true, stream: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _, db := newSteeringTestSession(t)
			c := s.c
			recorder := httptest.NewRecorder()
			downstream, _ := gin.CreateTestContext(recorder)
			c.Writer = downstream.Writer
			path := "/v1/responses"
			part := `"input":[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/mpeg;base64,QQ=="},{"type":"input_text","text":"listen"}]}]`
			if tc.chat {
				path = "/v1/chat/completions"
				part = `"messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"QQ==","format":"mp3"}},{"type":"text","text":"listen"}]}]`
			}
			modelName := "gpt-6.3-astra"
			if !tc.passthrough {
				modelName = "alias"
			}
			body := fmt.Sprintf(`{"model":%q,"stream":%t,%s}`, modelName, tc.stream, part)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/responses", r.URL.Path)
				assert.Equal(t, "Bearer upstream-key", r.Header.Get("Authorization"))
				data, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Equal(t, "gpt-6.3-astra", gjson.GetBytes(data, "model").Str)
				assert.JSONEq(t, `[{"type":"input_audio","audio_url":"data:audio/mpeg;base64,QQ=="},{"type":"input_text","text":"listen"}]`, gjson.GetBytes(data, "input.0.content").Raw)
				if tc.passthrough {
					assert.Equal(t, body, string(data))
				}
				if tc.stream {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"heard\"}\n\ndata: {\"type\":\"response.completed\",\"response\":%s}\n\n", astraAudioResponse)
				} else {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, astraAudioResponse)
				}
			}))
			defer upstream.Close()
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
			common.SetContextKey(c, constant.ContextKeyChannelModelMapping, `{"alias":"gpt-6.3-astra"}`)
			common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: tc.passthrough})
			c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			defer common.CleanupBodyStorage(c)
			var info *relaycommon.RelayInfo
			relay := ResponsesHelper
			if tc.chat {
				var req dto.GeneralOpenAIRequest
				require.NoError(t, common.UnmarshalBodyReusable(c, &req))
				info = relaycommon.GenRelayInfoOpenAI(c, &req)
				relay = TextHelper
			} else {
				var req dto.OpenAIResponsesRequest
				require.NoError(t, common.UnmarshalBodyReusable(c, &req))
				info = relaycommon.GenRelayInfoResponses(c, &req)
			}
			info.PriceData = types.PriceData{TokenPrices: &types.TokenPrices{Input: 2, Output: 4, CacheRead: common.GetPointer(float64(1)), AudioInput: common.GetPointer(float64(2))}, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}}
			require.Nil(t, service.PreConsumeBilling(c, 500, info))
			require.Nil(t, relay(c, info))
			require.Equal(t, http.StatusOK, c.Writer.Status())
			result := recorder.Body.String()
			require.Contains(t, result, "heard")
			switch {
			case tc.stream && tc.chat:
				require.Contains(t, result, "chat.completion.chunk")
				require.Contains(t, result, "[DONE]")
			case tc.chat:
				require.Equal(t, "heard", gjson.Get(result, "choices.0.message.content").Str)
			case tc.stream:
				require.Contains(t, result, "event: response.completed")
			default:
				require.JSONEq(t, astraAudioResponse, result)
			}
			var logs []model.Log
			require.NoError(t, db.Where("type = ?", model.LogTypeConsume).Find(&logs).Error)
			require.Len(t, logs, 1)
			log := logs[0]
			require.Equal(t, 120, log.PromptTokens)
			require.EqualValues(t, "0.000248", log.Quota.String()) // (120 - 20) + 20 * .5 + 7 * 2; no extra audio charge
			require.True(t, gjson.Get(log.Other, "audio").Bool())
			require.EqualValues(t, 80, gjson.Get(log.Other, "audio_input").Int())
			require.EqualValues(t, 80, gjson.Get(log.Other, "audio_input_token_count").Int())
			require.NotContains(t, log.Other, "base64")
			var user model.User
			require.NoError(t, db.First(&user, 1).Error)
			require.Equal(t, steeringTestQuota-log.Quota, user.Quota)
		})
	}
}

func TestAstraAudioResponsesWebSocket(t *testing.T) {
	s, client, provider, db := newSteeringTestSession(t)
	common.SetContextKey(s.c, constant.ContextKeyChannelModelMapping, `{"gpt-4o":"gpt-6.3-astra-2026-12-11"}`)
	const input = `[{"role":"user","content":[{"type":"input_audio","audio_url":"data:audio/pcm;base64,AAAAAA==","format":{"type":"audio/pcm","sample_rate":16000}},{"type":"input_audio","file_id":"file-clip"}]}]`
	require.Nil(t, s.handleClientFrame(websocket.TextMessage, []byte(`{"type":"response.create","model":"gpt-4o","input":`+input+`}`)))
	require.JSONEq(t, input, gjson.Get(readSteeringFrame(t, provider), "input").Raw)
	sendSteeringUpstreamEvent(t, s, client, `{"type":"response.created","response":{"id":"resp_audio"}}`)
	sendSteeringUpstreamEvent(t, s, client, `{"type":"response.completed","response":`+astraAudioResponse+`}`)
	assertSteeringBilling(t, db, []int{120}, []int{7})
	var log model.Log
	require.NoError(t, db.Where("type = ?", model.LogTypeConsume).First(&log).Error)
	require.EqualValues(t, 80, gjson.Get(log.Other, "audio_input").Int())
}
