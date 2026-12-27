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
	"github.com/QuantumNous/new-api/relay/channel/codex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestManagedCodexClientParity(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	const delta = `{"type":"response.output_text.delta","output_index":0,"delta":"Checking."}`
	const msg = `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Checking."}]}`
	const fn = `{"type":"function_call","id":"fc_1","call_id":"call_1","name":"clock","arguments":"{}"}`
	const usage = `"usage":{"input_tokens":100,"output_tokens":10,"total_tokens":110}`
	const add = `{"type":"response.output_item.added","output_index":1,"item":` + fn + `}`
	const done = `{"type":"response.output_item.done","output_index":1,"item":` + fn + `}`
	const image = `{"type":"response.output_item.done","output_index":0,"item":{"type":"image_generation_call","id":"img_1","status":"completed","result":"aW1n","quality":"high","size":"1024x1024"}}`
	const imageUsage = `"tool_usage":{"image_gen":{"output_tokens":1234}}`
	complete := func(items string) string {
		return `{"type":"response.completed","response":{"id":"resp_1","status":"completed","output":[` + items + `],` + usage + `}}`
	}
	incomplete := func(reason string) string {
		return `{"type":"response.incomplete","response":{"id":"resp_1","status":"incomplete","incomplete_details":{"reason":"` + reason + `"},"output":[` + msg + `],` + usage + `}}`
	}
	for _, tc := range []struct {
		name   string
		chat   bool
		events []string
	}{
		{"mixed", true, []string{delta, add, done, complete(msg + "," + fn)}},
		{"empty_message", true, []string{delta, complete(strings.Replace(msg, "Checking.", "", 1))}},
		{"terminal_text", true, []string{complete(msg)}},
		{"refusal", true, []string{`{"type":"response.refusal.delta","output_index":0,"delta":"Unavailable"}`, complete(`{"type":"message","role":"assistant","content":[{"type":"refusal","refusal":"Unavailable."}]}`)}},
		{"arguments_done", true, []string{
			`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"clock","arguments":""}}`,
			`{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":0,"delta":"{\"unit\":"}`,
			`{"type":"response.function_call_arguments.done","item_id":"fc_1","output_index":0,"arguments":"{\"unit\":\"seconds\"}"}`, complete("")}},
		{"max_output_tokens", true, []string{delta, incomplete("max_output_tokens")}},
		{"content_filter", true, []string{delta, incomplete("content_filter")}},
		{"partial_output", false, []string{delta, `{"type":"response.output_item.done","output_index":0,"item":` + msg + `}`, add, done, complete(msg)}},
		{"image_done", false, []string{image, strings.Replace(complete(""), usage, usage+","+imageUsage, 1)}},
		{"image_early_usage", false, []string{image, `{"type":"response.in_progress","response":{` + imageUsage + `}}`, complete("")}},
		{"cancel_usage", false, []string{delta, `{"type":"response.cancelled","response":{"id":"resp_1","status":"cancelled",` + usage + `}}`}},
		{"early_usage", false, []string{`{"type":"response.in_progress","response":{"id":"resp_1",` + usage + `}}`, `{"type":"response.completed","response":{"id":"resp_1","status":"completed","output":[` + msg + `]}}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Set-Cookie", "upstream=test")
				w.Header().Set("X-Internal", "test")
				w.Header().Set("X-Request-Id", "trace")
				for _, event := range tc.events {
					_, _ = io.WriteString(w, "data: "+event+"\n\n")
				}
			}))
			defer up.Close()
			for _, stream := range []bool{false, true} {
				path := "/v1/responses"
				if tc.chat {
					path = "/v1/chat/completions"
				}
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest("POST", path, nil)
				common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
				common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, 3)
				common.SetContextKey(c, constant.ContextKeyChannelKey, `{"access_token":"dummy","account_id":"test"}`)
				common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, up.URL)
				common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-5")
				a := &codex.Adaptor{}
				var u *dto.Usage
				var e *types.NewAPIError
				var info *relaycommon.RelayInfo
				if tc.chat {
					r := &dto.GeneralOpenAIRequest{Model: "gpt-5", Stream: &stream, Messages: []dto.Message{{Role: "user", Content: "Hi"}}}
					info = relaycommon.GenRelayInfoOpenAI(c, r)
					info.InitChannelMeta(c)
					u, e = chatCompletionsViaResponses(c, info, a, r)
				} else {
					req := &dto.OpenAIResponsesRequest{Model: "gpt-5", Stream: &stream, Input: []byte(`"Hi"`)}
					info = relaycommon.GenRelayInfoResponses(c, req)
					info.InitChannelMeta(c)
					data, marshalErr := common.Marshal(req)
					require.NoError(t, marshalErr)
					result, err := a.DoRequest(c, info, strings.NewReader(string(data)))
					if err != nil {
						require.Equal(t, "cancel_usage", tc.name)
						require.NotNil(t, info.CodexInterruptedUsage)
						require.Equal(t, 110, info.CodexInterruptedUsage.TotalTokens)
						continue
					}
					res, errResp := a.DoResponse(c, result.(*http.Response), info)
					e = errResp
					u, _ = res.(*dto.Usage)
				}
				total := -1
				if u != nil {
					total = u.TotalTokens
				}
				body := rec.Body.String()
				reason := gjson.Get(body, "choices.0.finish_reason").Str
				out := gjson.Get(body, "output.#").Int()
				if stream {
					for _, line := range strings.Split(body, "\n") {
						d := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
						if v := gjson.Get(d, "choices.0.finish_reason").Str; v != "" {
							reason = v
						}
						if gjson.Get(d, "type").Str == "response.completed" {
							out = gjson.Get(d, "response.output.#").Int()
						}
					}
				}
				if tc.name == "cancel_usage" {
					require.NotNil(t, e)
					require.NotNil(t, info.CodexInterruptedUsage)
					require.Equal(t, 110, info.CodexInterruptedUsage.TotalTokens)
					continue
				}
				require.Nil(t, e, tc.name)
				require.Equal(t, 110, total, tc.name)
				require.Empty(t, rec.Header().Get("Set-Cookie"))
				require.Empty(t, rec.Header().Get("X-Internal"))
				if !stream {
					require.Equal(t, "trace", rec.Header().Get("X-Request-Id"))
				}
				switch tc.name {
				case "empty_message", "terminal_text":
					require.Equal(t, 1, strings.Count(body, "Checking."))
				case "refusal", "arguments_done":
					var refusal, args strings.Builder
					if stream {
						for _, line := range strings.Split(body, "\n") {
							d := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
							refusal.WriteString(gjson.Get(d, "choices.0.delta.refusal").Str)
							args.WriteString(gjson.Get(d, "choices.0.delta.tool_calls.0.function.arguments").Str)
						}
					} else {
						refusal.WriteString(gjson.Get(body, "choices.0.message.refusal").Str)
						args.WriteString(gjson.Get(body, "choices.0.message.tool_calls.0.function.arguments").Str)
					}
					if tc.name == "refusal" {
						require.Equal(t, "Unavailable.", refusal.String())
					} else {
						require.Equal(t, `{"unit":"seconds"}`, args.String())
						require.Equal(t, "tool_calls", reason)
					}
				case "mixed":
					require.Equal(t, 1, strings.Count(body, "Checking."))
					require.Contains(t, body, "call_1")
					require.Equal(t, "tool_calls", reason)
				case "max_output_tokens":
					require.Equal(t, "length", reason)
				case "content_filter":
					require.Equal(t, "content_filter", reason)
				case "partial_output":
					require.EqualValues(t, 2, out)
					require.Contains(t, body, "call_1")
				case "image_done", "image_early_usage":
					require.True(t, c.GetBool("image_generation_call"))
					require.Equal(t, "high", c.GetString("image_generation_call_quality"))
					require.Len(t, info.GeneratedImages, 1)
					require.NotNil(t, info.ImageGenerationUsage)
					require.Equal(t, 1234, info.ImageGenerationUsage.OutputTokens)
					info.PriceData.GroupRatioInfo.GroupRatio = 1
					require.Equal(t, "0.03702", service.ChannelTestCost(c, info, u).String())
				}
			}
		})
	}
}

func TestManagedCodexSparkInstructionsAndTools(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	payload := make(chan string, 1)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		payload <- string(data)
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"local test"}}`)
	}))
	defer up.Close()
	const raw = `{"model":"gpt-5.3-codex-spark","input":"Hi","instructions":"Use concise language.","tools":[{"type":"image_generation"}]}`
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", strings.NewReader(raw))
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
	common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, 3)
	common.SetContextKey(c, constant.ContextKeyChannelKey, `{"access_token":"local","account_id":"test"}`)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, up.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-5.3-codex-spark")
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{DisableResponsesImageGenerationFilter: true})
	var r dto.OpenAIResponsesRequest
	if err := common.UnmarshalJsonStr(raw, &r); err != nil {
		t.Fatal(err)
	}
	e := ResponsesHelper(c, relaycommon.GenRelayInfoResponses(c, &r))
	if len(payload) == 0 {
		t.Fatalf("no request: %v", e)
	}
	data := <-payload
	require.False(t, gjson.Get(data, "tools").Exists())
	require.False(t, gjson.Get(data, "instructions").Exists())
	require.Equal(t, "developer", gjson.Get(data, "input.0.role").Str)
	require.Equal(t, "Use concise language.", gjson.Get(data, "input.0.content.0.text").Str)
}

func TestManagedCodexMessagesBridge(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	sent := make(chan string, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		sent <- string(data)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"stop before billing"}}`)
	}))
	defer upstream.Close()
	for _, path := range []string{"/v1/messages/count_tokens", "/v1/messages"} {
		const raw = `{"model":"gpt-5","messages":[{"role":"user","content":"How are you?"}],"max_tokens":128}`
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(raw))
		common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeCodex)
		common.SetContextKey(c, constant.ContextKeyChannelOpenAIAccountID, 1)
		common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{RequestBodyCompression: "none"})
		common.SetContextKey(c, constant.ContextKeyChannelKey, `{"access_token":"local","account_id":"test"}`)
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
		common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-5")
		var req dto.ClaudeRequest
		require.NoError(t, common.UnmarshalJsonStr(raw, &req))
		info := relaycommon.GenRelayInfoClaude(c, &req)
		err := ClaudeHelper(c, info)
		if info.IsCountTokens {
			require.Nil(t, err)
			require.Positive(t, gjson.Get(rec.Body.String(), "input_tokens").Int())
			require.Empty(t, sent)
			continue
		}
		require.NotNil(t, err)
		require.Equal(t, http.StatusBadRequest, err.UpstreamStatusCode)
		require.Len(t, sent, 1)
		body := <-sent
		require.Contains(t, body, "How are you?")
		require.Equal(t, "developer", gjson.Get(body, "input.0.role").Str)
		require.Equal(t, "user", gjson.Get(body, "input.1.role").Str)
		require.True(t, gjson.Get(body, "stream").Bool())
	}
}
