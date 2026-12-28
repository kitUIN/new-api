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
	"github.com/QuantumNous/new-api/relay/channel/codex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIAccountChatViaHTTP(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/backend-api/codex/responses", r.URL.Path)
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.True(t, gjson.GetBytes(body, "stream").Bool())
		assert.Equal(t, "false", gjson.GetBytes(body, "store").Raw)
		assert.Equal(t, "developer", gjson.GetBytes(body, "input.0.role").Str)
		assert.Equal(t, "user", gjson.GetBytes(body, "input.1.role").Str)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, `event: response.created
data: {"type":"response.created","response":{"id":"resp_a","model":"gpt-5"}}

data: {"type":"response.output_text.delta","delta":"world"}

data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"world"}]}}

data: {"type":"response.completed","response":{"id":"resp_a","object":"response","model":"gpt-5","status":"completed","output":[],"usage":{"input_tokens":7,"output_tokens":3,"total_tokens":10}}}

`)
	}))
	defer server.Close()
	for _, stream := range []bool{false, true} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
		common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, 5)
		common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{RequestBodyCompression: "none"})
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
		common.SetContextKey(c, constant.ContextKeyChannelKey, `{"access_token":"access","account_id":"account"}`)
		common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-5")
		request := &dto.GeneralOpenAIRequest{Model: "gpt-5", Stream: &stream, Messages: []dto.Message{{Role: "user", Content: "hello"}}}
		info := relaycommon.GenRelayInfoOpenAI(c, request)
		info.InitChannelMeta(c)
		require.True(t, shouldConvertChatToResponses(info, request, true))
		require.True(t, shouldConvertChatToResponses(info, request, false))
		usage, apiErr := chatCompletionsViaResponses(c, info, &codex.Adaptor{}, request)
		require.Nil(t, apiErr)
		require.Equal(t, 10, usage.TotalTokens)
		require.Equal(t, stream, info.IsStream)
		if stream {
			require.Contains(t, rec.Body.String(), "chat.completion.chunk")
			require.Contains(t, rec.Body.String(), "[DONE]")
			require.Contains(t, rec.Body.String(), "world")
		} else {
			require.Equal(t, "world", gjson.Get(rec.Body.String(), "choices.0.message.content").Str, rec.Body.String())
			require.NotContains(t, rec.Body.String(), "data:")
		}
	}
}

func TestOpenAIAccountChatViaResponsesRejectsForcedImageGeneration(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
	common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, 5)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, "http://127.0.0.1:0")
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-5")
	var req dto.GeneralOpenAIRequest
	require.NoError(t, common.UnmarshalJsonStr(`{"model":"gpt-5","messages":[{"role":"user","content":"hello"}],
		"tools":[{"type":"image_generation"}],"tool_choice":"required"}`, &req))
	requireImageGenerationBlocked(t, TextHelper(c, relaycommon.GenRelayInfoOpenAI(c, &req)))
}

func TestOpenAIAccountNativeWSFields(t *testing.T) {
	c, info := newResponsesWebSocketTestContext(t)
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
	common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, 4)
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{UseResponsesWebSocket: false})
	raw := []byte(`{"type":"response.create","model":"gpt-6.3-astra","input":"hello","stream_options":{"include_usage":true},"store":true,"parallel_tool_calls":false,"generate":false}`)
	event, err := dto.ParseOpenAIResponsesWebSocketEvent(raw)
	require.NoError(t, err)
	_, payload, apiErr := prepareResponsesWebSocketRound(c, info, event, raw, 1)
	require.Nil(t, apiErr)
	for _, name := range []string{"store", "generate", "parallel_tool_calls"} {
		require.Equal(t, "false", gjson.GetBytes(payload, name).Raw)
	}
	require.Equal(t, "hello", gjson.GetBytes(payload, "input.0.content").Str)
	require.False(t, gjson.GetBytes(payload, "stream_options").Exists())
	require.Equal(t, "response.create", gjson.GetBytes(payload, "type").Str)
}

func TestOpenAIAccountHTTPFailuresAndCompact(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/compact") {
			assert.False(t, gjson.GetBytes(raw, "stream").Exists())
			assert.False(t, gjson.GetBytes(raw, "store").Exists())
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"compact"}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if gjson.GetBytes(raw, "model").Str == "failed" {
			_, _ = io.WriteString(w, `data: {"type":"error","status":429,"error":{"code":"rate_limit_exceeded","message":"slow down"}}`)
		} else {
			_, _ = io.WriteString(w, `data: {"type":"response.created"}`)
		}
	}))
	defer server.Close()
	for _, model := range []string{"compact", "incomplete", "failed"} {
		c, _ := newResponsesWebSocketTestContext(t)
		path := "/v1/responses"
		if model == "compact" {
			path += "/compact"
		}
		c.Request = httptest.NewRequest(http.MethodPost, path, nil)
		common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, 3)
		common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
		common.SetContextKey(c, constant.ContextKeyChannelKey, `{"access_token":"access","account_id":"account"}`)
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
		info := relaycommon.GenRelayInfoResponses(c, &dto.OpenAIResponsesRequest{Model: model})
		if model == "compact" {
			info = relaycommon.GenRelayInfoResponsesCompaction(c, &dto.OpenAIResponsesCompactionRequest{Model: model})
		}
		info.InitChannelMeta(c)
		reply, err := (&codex.Adaptor{}).DoRequest(c, info, strings.NewReader(fmt.Sprintf(`{"model":%q,"input":"hi","stream":false}`, model)))
		if model == "incomplete" {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		resp := reply.(*http.Response)
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		if model == "compact" {
			require.Equal(t, "compact", gjson.GetBytes(data, "id").Str)
		} else {
			require.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
			require.Equal(t, "slow down", gjson.GetBytes(data, "error.message").Str)
		}
	}
}
