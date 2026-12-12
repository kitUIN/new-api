package codex

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const replayInstructions = `" Project rules\nsecond line "`

func openCodeReplay(t *testing.T, recorder *httptest.ResponseRecorder) (*gin.Context, *relaycommon.RelayInfo, *dto.OpenAIResponsesRequest) {
	t.Helper()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Request.Header.Set("User-Agent", "OpenCode/latest ai-sdk")
	req := &dto.OpenAIResponsesRequest{
		Model: "gpt-6.3-astra", Store: []byte(`false`), PromptCacheKey: []byte(`"session"`),
		Instructions: []byte(replayInstructions), Input: []byte(`[{"role":"user","content":"one"}]`),
	}
	info := relaycommon.GenRelayInfoResponses(c, req)
	info.ChannelMeta = &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeCodex, UpstreamModelName: req.Model}
	return c, info, req
}

func TestOpenCodeReplayPrefixAndInstructionsEcho(t *testing.T) {
	for _, stream := range []bool{false, true} {
		recorder := httptest.NewRecorder()
		c, info, req := openCodeReplay(t, recorder)
		info.IsStream, info.DisablePing = stream, true
		adapter := &Adaptor{}
		converted, err := adapter.ConvertOpenAIResponsesRequest(c, info, *req)
		require.NoError(t, err)
		first := converted.(dto.OpenAIResponsesRequest)
		require.Equal(t, `""`, string(first.Instructions))
		require.Equal(t, replayInstructions, string(req.Instructions))
		require.JSONEq(t, `[{"type":"message","role":"developer","content":`+replayInstructions+`},{"role":"user","content":"one"}]`, string(first.Input))

		req.Input = []byte(`[{"role":"user","content":"one"},{"type":"reasoning","extra":9007199254740993},{"type":"function_call","call_id":"a"},{"type":"function_call_output","call_id":"a","output":"ok"},{"type":"message","role":"assistant","content":"answer"},{"role":"user","content":"two"}]`)
		converted, err = adapter.ConvertOpenAIResponsesRequest(c, info, *req)
		require.NoError(t, err)
		next := converted.(dto.OpenAIResponsesRequest)
		require.Equal(t, `"session"`, string(next.PromptCacheKey))
		require.Equal(t, gjson.ParseBytes(first.Input).Value(), gjson.ParseBytes(next.Input).Value().([]any)[:2])
		require.Equal(t, "9007199254740993", gjson.GetBytes(next.Input, "2.extra").Raw)

		body := `{"id":"resp_1","instructions":"","extra":9007199254740993,"usage":{"input_tokens":7,"output_tokens":2,"total_tokens":9}}`
		if stream {
			body = "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\"}}\n\ndata: {\"type\":\"response.completed\",\"response\":" + body + "}\n\n"
		}
		usage, apiErr := adapter.DoResponse(c, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, info)
		require.Nil(t, apiErr)
		require.Equal(t, 9, usage.(*dto.Usage).TotalTokens)
		result := recorder.Body.String()
		require.Equal(t, 1, strings.Count(result, `"instructions":`+replayInstructions))
		require.Contains(t, result, `"extra":9007199254740993`)
	}
}

func TestOpenCodeReplayPreservesTurnInstructions(t *testing.T) {
	for _, tc := range []struct {
		name, patch string
		configure   func(*gin.Context, *relaycommon.RelayInfo)
	}{
		{"old model", `{"model":"gpt-6.1-sol"}`, nil},
		{"stored", `{"store":true}`, nil},
		{"chained", `{"previous_response_id":"resp_previous"}`, nil},
		{"conversation", `{"conversation":"conv_1"}`, nil},
		{"prompt", `{"prompt":{"id":"pmpt_1"}}`, nil},
		{"blank key", `{"prompt_cache_key":" "}`, nil},
		{"missing key", `{"prompt_cache_key":null}`, nil},
		{"blank instructions", `{"instructions":" "}`, nil},
		{"string input", `{"input":"one"}`, nil},
		{"mixed guidance", `{"input":[{"role":"user"},{"role":"developer"}]}`, nil},
		{"tool first", `{"input":[{"type":"function_call_output","output":"ok"}]}`, nil},
		{"opaque history", `{"input":[{"role":"user"},{"type":"item_reference","id":"msg_1"}]}`, nil},
		{"unspecified store", "", func(_ *gin.Context, info *relaycommon.RelayInfo) {
			info.Request.(*dto.OpenAIResponsesRequest).Store = nil
		}},
		{"other client", "", func(c *gin.Context, _ *relaycommon.RelayInfo) {
			c.Request.Header.Set("User-Agent", "openai-python")
		}},
		{"client ws", "", func(_ *gin.Context, info *relaycommon.RelayInfo) {
			info.Transport = types.RelayTransportWebSocket
		}},
		{"upstream ws", "", func(_ *gin.Context, info *relaycommon.RelayInfo) {
			info.ChannelOtherSettings.UseResponsesWebSocket = true
		}},
		{"compact", "", func(_ *gin.Context, info *relaycommon.RelayInfo) {
			info.RelayMode = relayconstant.RelayModeResponsesCompact
		}},
		{"chat", "", func(_ *gin.Context, info *relaycommon.RelayInfo) {
			info.RelayFormat = types.RelayFormatOpenAI
		}},
		{"channel override", "", func(_ *gin.Context, info *relaycommon.RelayInfo) {
			info.ChannelSetting = dto.ChannelSettings{SystemPrompt: "site", SystemPromptOverride: true}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, info, req := openCodeReplay(t, httptest.NewRecorder())
			if tc.configure != nil {
				tc.configure(c, info)
			} else {
				require.NoError(t, common.UnmarshalJsonStr(tc.patch, req))
			}
			converted, err := (&Adaptor{}).ConvertOpenAIResponsesRequest(c, info, *req)
			require.NoError(t, err)
			out := converted.(dto.OpenAIResponsesRequest)
			require.Equal(t, req.Instructions, out.Instructions)
			require.Empty(t, info.ResponsesInstructionsEcho)
			if info.ChannelSetting.SystemPromptOverride {
				require.Equal(t, "site", gjson.GetBytes(out.Input, "0.content").Str)
			} else {
				require.Equal(t, req.Input, out.Input)
			}
		})
	}
}
