package relay

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func requireImageGenerationBlocked(t *testing.T, err *types.NewAPIError) {
	t.Helper()
	require.NotNil(t, err)
	require.Equal(t, http.StatusBadRequest, err.StatusCode)
	require.Equal(t, types.ErrorCodeInvalidRequest, err.GetErrorCode())
	require.Contains(t, err.ToOpenAIErrorForResponse().Message, "image_generation")
	require.True(t, types.IsSkipRetryError(err))
	require.Zero(t, err.UpstreamStatusCode)
}

func TestResponsesImageGenerationPolicy(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	const image = `"tools":[{"type":"image_generation"}]`
	const forced = image + `,"tool_choice":{"type":"image_generation"}`
	for _, tc := range []struct {
		name, fields                          string
		passthrough, override, allow, forward bool
	}{
		{name: "forced", fields: forced},
		{name: "required", fields: image + `,"tool_choice":"required"`},
		{name: "missing tools", fields: `"tool_choice":"image_generation"`},
		{name: "passthrough", fields: forced, passthrough: true},
		{name: "override", fields: `"tool_choice":"auto"`, override: true},
		{name: "optional", fields: image + `,"tool_choice":"auto"`, forward: true},
		{name: "passthrough optional", fields: image, passthrough: true, forward: true},
		{name: "filter off", fields: forced, allow: true, forward: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent := make(chan string, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				sent <- string(body)
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"stop before billing"}}`)
			}))
			defer upstream.Close()
			raw := `{"model":"gpt-6-luna","input":"hello",` + tc.fields + `}`
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(raw))
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-6-luna")
			common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: tc.passthrough, RequestBodyCompression: "none"})
			common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, dto.ChannelOtherSettings{DisableResponsesImageGenerationFilter: tc.allow})
			if tc.override {
				common.SetContextKey(c, constant.ContextKeyChannelParamOverride, map[string]any{
					"tools": []any{map[string]any{"type": "image_generation"}}, "tool_choice": "required",
				})
			}
			var req dto.OpenAIResponsesRequest
			require.NoError(t, common.UnmarshalJsonStr(raw, &req))
			apiErr := ResponsesHelper(c, relaycommon.GenRelayInfoResponses(c, &req))
			if !tc.forward {
				require.Empty(t, sent)
				requireImageGenerationBlocked(t, apiErr)
				return
			}
			require.Len(t, sent, 1)
			body := <-sent
			require.Equal(t, tc.allow, gjson.Get(body, "tools").Exists())
			if tc.allow {
				require.Equal(t, "image_generation", gjson.Get(body, "tools.0.type").Str)
				require.Equal(t, "image_generation", gjson.Get(body, "tool_choice.type").Str)
			}
			require.NotEmpty(t, req.Tools, "filtering must only mutate the attempt copy")
		})
	}
}

func TestResponsesImageGenerationToolChoice(t *testing.T) {
	const mixed = `"tools":[{"type":"image_generation"},{"type":"function","name":"f"}]`
	for _, tc := range []struct {
		name, choice, want string
	}{
		{"required with another tool", `"required"`, `"required"`},
		{"unrelated function", `{"type":"function","name":"f"}`, `{"type":"function","name":"f"}`},
		{"forced image with another tool", `{"type":"image_generation"}`, ""},
		{"required image only", `{"type":"allowed_tools","mode":"required","tools":[{"type":"image_generation"}]}`, ""},
		{"optional image only", `{"type":"allowed_tools","mode":"auto","tools":[{"type":"image_generation"}]}`, `"none"`},
		{"mixed allowlist", `{"type":"allowed_tools","mode":"required",` + mixed + `}`,
			`{"type":"allowed_tools","mode":"required","tools":[{"type":"function","name":"f"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{` + mixed + `,"tool_choice":` + tc.choice + `}`)
			out, err := removeResponsesImageGenerationToolsFromBody(body)
			if tc.want == "" {
				require.ErrorIs(t, err, dto.ErrResponsesImageGenerationDisabled)
				return
			}
			require.NoError(t, err)
			require.JSONEq(t, tc.want, gjson.GetBytes(out, "tool_choice").Raw)
			require.JSONEq(t, `[{"type":"function","name":"f"}]`, gjson.GetBytes(out, "tools").Raw)
		})
	}
}

func TestRemoveResponsesToolsPreservesNoOpAndRawValues(t *testing.T) {
	for _, input := range []string{
		`{ "input": {"id":9007199254740993,"value":0,"flag":false} }`,
		`{ "input": "hi", "tools": [{"type":"function","name":"keep"}] }`,
		`{"tools":["image_generation"],"tool_choice":{"type":"custom","name":"image_generation"}}`,
		`{"tools":[{"type":"function","name":"image_generation"}],"tool_choice":"required"}`,
		`{"input":[{"type":"image_generation_call","id":"ig_1"},{"type":"input_image","file_id":"file_1"}]}`,
		`{ "input": "hi", "tools": null }`,
	} {
		body := []byte(input)
		out, err := removeResponsesImageGenerationToolsFromBody(body)
		require.NoError(t, err)
		require.True(t, bytes.Equal(body, out))
		require.True(t, &body[0] == &out[0])
	}
	input := []byte(`{"tools":[{"type":"image_generation"}],"input":{"id":9007199254740993,"value":0,"flag":false}}`)
	out, err := removeResponsesImageGenerationToolsFromBody(input)
	require.NoError(t, err)
	require.Equal(t, gjson.GetBytes(input, "input").Raw, gjson.GetBytes(out, "input").Raw)
	require.False(t, gjson.GetBytes(out, "tools").Exists())
	duplicate := []byte(`{"tools":[{"type":"function","name":"first"}],"tools":[{"type":"image_generation"}]}`)
	out, err = removeResponsesImageGenerationToolsFromBody(duplicate)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(out, "tools").Exists(), "filter the last duplicate key, matching JSON decoding")
	out, err = removeResponsesImageGenerationToolsFromBody([]byte(`{"tool_choice":{"type":"image_generation"},"tool_choice":"auto"}`))
	require.NoError(t, err)
	require.JSONEq(t, `{"tool_choice":"auto"}`, string(out))
	_, err = removeResponsesImageGenerationToolsFromBody([]byte(`{"tool_choice":"auto","tool_choice":{"type":"image_generation"}}`))
	require.ErrorIs(t, err, dto.ErrResponsesImageGenerationDisabled)
	_, err = removeResponsesImageGenerationToolsFromBody([]byte(`{"tools":`))
	require.Error(t, err)
}

func TestGetFilteredResponsesToolTypesWebSearchDefaultsToEnabled(t *testing.T) {
	require.Equal(t,
		[]string{dto.OpenAIResponsesToolTypeImageGeneration},
		getFilteredResponsesToolTypes(dto.ChannelOtherSettings{}),
	)

	require.Equal(t,
		[]string{
			dto.OpenAIResponsesToolTypeImageGeneration,
			dto.OpenAIResponsesToolTypeWebSearch,
		},
		getFilteredResponsesToolTypes(dto.ChannelOtherSettings{DisableResponsesWebSearchTool: true}),
	)
}

func TestRemoveResponsesImageGenerationToolsFromBody(t *testing.T) {
	input := []byte(`{
		"model":"gpt-5.5",
		"input":"hi",
		"unknown_field":{"keep":true},
		"tools":[
			{"type":"function","name":"shell_command"},
			{"type":"image_generation","output_format":"png"},
			{"type":"web_search","search_content_types":["text","image"]}
		]
	}`)

	output, err := removeResponsesImageGenerationToolsFromBody(input)
	require.NoError(t, err)

	require.False(t, gjson.GetBytes(output, `tools.#[type="image_generation"]`).Exists())
	require.Equal(t, "function", gjson.GetBytes(output, "tools.0.type").String())
	require.Equal(t, "web_search", gjson.GetBytes(output, "tools.1.type").String())
	require.True(t, gjson.GetBytes(output, "unknown_field.keep").Bool())
}

func TestRemoveResponsesImageGenerationToolsFromBodyDeletesToolsWhenEmpty(t *testing.T) {
	input := []byte(`{
		"model":"gpt-5.5",
		"input":"hi",
		"tools":[{"type":"image_generation","output_format":"png"}]
	}`)

	output, err := removeResponsesImageGenerationToolsFromBody(input)
	require.NoError(t, err)

	require.False(t, gjson.GetBytes(output, "tools").Exists())
	require.Equal(t, "gpt-5.5", gjson.GetBytes(output, "model").String())
}

func TestRemoveResponsesWebSearchToolsFromBody(t *testing.T) {
	input := []byte(`{
		"model":"deepseek-v4-flash",
		"input":"hi",
		"unknown_field":{"keep":true},
		"tools":[
			{"type":"function","name":"shell_command"},
			{"type":"web_search","external_web_access":false},
			{"type":"web_search_preview","search_context_size":"medium"}
		]
	}`)

	output, err := removeResponsesWebSearchToolsFromBody(input)
	require.NoError(t, err)

	require.False(t, gjson.GetBytes(output, `tools.#[type="web_search"]`).Exists())
	require.Equal(t, "function", gjson.GetBytes(output, "tools.0.type").String())
	require.Equal(t, "web_search_preview", gjson.GetBytes(output, "tools.1.type").String())
	require.True(t, gjson.GetBytes(output, "unknown_field.keep").Bool())
}

func TestRemoveResponsesWebSearchToolsFromBodyDeletesToolsWhenEmpty(t *testing.T) {
	input := []byte(`{
		"model":"deepseek-v4-flash",
		"input":"hi",
		"tools":[{"type":"web_search","external_web_access":false}]
	}`)

	output, err := removeResponsesWebSearchToolsFromBody(input)
	require.NoError(t, err)

	require.False(t, gjson.GetBytes(output, "tools").Exists())
	require.Equal(t, "deepseek-v4-flash", gjson.GetBytes(output, "model").String())
}
