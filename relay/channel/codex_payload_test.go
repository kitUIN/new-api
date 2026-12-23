package channel

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestManagedCodexIdentityAndReplay(t *testing.T) {
	build := func(token, account int, ws bool) string {
		var fields map[string]json.RawMessage
		require.NoError(t, common.UnmarshalJsonStr(`{"input":[{"role":"system","content":"rules","internal_chat_message_metadata_passthrough":{}},{"role":"assistant","content":"prior"}],"reasoning":{"effort":"high"},"include":["ext"],"prompt_cache_key":"session","previous_response_id":"resp_1","client_metadata":{"session_id":"session","thread_id":"thread","x-codex-turn-metadata":"{\"thread_id\":\"thread\"}","extra":9007199254740993}}`, &fields))
		info := &relaycommon.RelayInfo{UserId: 1, TokenId: token, UsingGroup: "test", ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: account}}
		service.BindCodexResponse(info, "resp_1")
		require.NoError(t, PrepareCodexAccountFields(fields, info, ws, false))
		headers := http.Header{}
		headers.Set("Session-Id", "session")
		headers.Set("Thread-Id", "thread")
		headers.Set("X-Codex-Turn-Metadata", `{"thread_id":"thread"}`)
		scopeCodexHeaders(info, headers)
		body, err := common.Marshal(fields)
		require.NoError(t, err)
		data := gjson.ParseBytes(body)
		key := data.Get("prompt_cache_key").Str
		require.NotEqual(t, "session", key)
		require.Equal(t, key, headers.Get("Session-Id"))
		require.Equal(t, key, headers.Get("session_id"))
		require.Equal(t, key, data.Get("client_metadata.session_id").Str)
		thread := data.Get("client_metadata.thread_id").Str
		require.NotEqual(t, "thread", thread)
		require.Equal(t, thread, headers.Get("Thread-Id"))
		require.Equal(t, thread, gjson.Get(headers.Get(codexTurnHeader), "thread_id").Str)
		require.Equal(t, thread, gjson.Get(data.Get("client_metadata.x-codex-turn-metadata").Str, "thread_id").Str)
		require.Equal(t, "9007199254740993", data.Get("client_metadata.extra").Raw)
		require.Equal(t, "developer", data.Get("input.0.role").Str)
		require.Equal(t, "rules", data.Get("input.0.content.0.text").Str)
		require.False(t, data.Get("input.0.internal_chat_message_metadata_passthrough").Exists())
		require.JSONEq(t, `["ext","reasoning.encrypted_content"]`, data.Get("include").Raw)
		require.Equal(t, ws, data.Get("previous_response_id").Exists())
		return key
	}
	key := build(1, 1, false)
	require.Equal(t, key, build(1, 1, true))
	require.NotEqual(t, key, build(2, 1, false))
	require.NotEqual(t, key, build(1, 2, true))
}

func TestManagedCodexLiteAndCompact(t *testing.T) {
	info := &relaycommon.RelayInfo{UserId: 1, TokenId: 2, UsingGroup: "test", ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 1}}
	var fields map[string]json.RawMessage
	require.NoError(t, common.UnmarshalJsonStr(`{"input":"hi","parallel_tool_calls":true,"reasoning":{"context":"current_turn"},"tools":[{"type":"namespace","name":"ns","tools":[{"type":"function","name":"example"}]},{"type":"function","name":"clock"}]}`, &fields))
	require.NoError(t, PrepareCodexAccountFields(fields, info, false, true))
	require.Equal(t, "all_turns", gjson.GetBytes(fields["reasoning"], "context").Str)
	require.Equal(t, "false", string(fields["parallel_tool_calls"]))
	require.Equal(t, "ns", gjson.GetBytes(fields["input"], "1.tools.0.name").Str)
	require.Equal(t, "clock", gjson.GetBytes(fields["tools"], "0.name").Str)
	fields["tools"] = []byte(`[{"type":"namespace","name":"ns","tools":[{"type":"function","name":"example"}]}]`)
	require.NoError(t, normalizeCodexLite(fields))
	require.Len(t, gjson.ParseBytes(fields["input"]).Array(), 2)
	fields["tools"] = []byte(`[{"type":"web_search"}]`)
	require.Error(t, normalizeCodexLite(fields))
	service.BindCodexResponse(info, "parent")
	fields["previous_response_id"] = []byte(`"parent"`)
	require.ErrorContains(t, PrepareCodexAccountFields(fields, info, false, false), "full history")
	info.RelayMode = relayconstant.RelayModeResponsesCompact
	fields["text"] = []byte(`{"verbosity":"low"}`)
	fields["prompt_cache_key"] = []byte(`"cache"`)
	require.NoError(t, PrepareCodexAccountFields(fields, info, false, false))
	for _, k := range []string{"text", "tools", "parallel_tool_calls", "previous_response_id"} {
		require.Contains(t, fields, k)
	}
	for _, k := range []string{"stream", "store", "prompt_cache_key", "include"} {
		require.NotContains(t, fields, k)
	}
}

func TestManagedCodexParentAuthorization(t *testing.T) {
	info := &relaycommon.RelayInfo{UserId: 33, TokenId: 71, UsingGroup: "group", OriginModelName: "gpt-5", ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 11, ChannelId: 13}}
	service.BindCodexResponse(info, "resp_bound")
	attempt := func(parent string, ws bool) error {
		fields := map[string]json.RawMessage{"previous_response_id": []byte(parent), "input": []byte(`[{"role":"assistant","content":"prior"}]`)}
		return PrepareCodexAccountFields(fields, info, ws, false)
	}
	for _, ws := range []bool{false, true} {
		require.NoError(t, attempt(`"resp_bound"`, ws))
		require.NoError(t, attempt(`null`, ws))
		require.Error(t, attempt(`"resp_unknown"`, ws))
		require.Error(t, attempt(`{"id":"resp_bound"}`, ws))
		info.UserId++
		require.Error(t, attempt(`"resp_bound"`, ws))
		info.UserId--
		info.TokenId++
		require.Error(t, attempt(`"resp_bound"`, ws))
		info.TokenId--
		info.OpenAIAccountID++
		require.Error(t, attempt(`"resp_bound"`, ws))
		info.OpenAIAccountID--
		info.UsingGroup = "other"
		require.Error(t, attempt(`"resp_bound"`, ws))
		info.UsingGroup = "group"
	}
	info.RelayMode = relayconstant.RelayModeResponsesCompact
	require.Error(t, attempt(`"resp_unknown"`, false))
	require.NoError(t, attempt(`"resp_bound"`, false))
}
