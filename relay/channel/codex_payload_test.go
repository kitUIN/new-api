package channel

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestManagedCodexBasePolicy(t *testing.T) {
	for _, ws := range []bool{false, true} {
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 1}}
		normalize := func(raw string) gjson.Result {
			var fields map[string]json.RawMessage
			require.NoError(t, common.UnmarshalJsonStr(raw, &fields))
			fields["model"] = []byte(`"openai/gpt-6.3-astra-2026-12-11"`)
			require.NoError(t, PrepareCodexAccountFields(fields, info, ws, false))
			out, err := common.Marshal(fields)
			require.NoError(t, err)
			return gjson.ParseBytes(out)
		}
		data := normalize(`{"input":"hello","service_tier":"fast"}`)
		require.Equal(t, "developer", data.Get("input.0.role").Str)
		require.Equal(t, "user", data.Get("input.1.role").Str)
		require.Equal(t, 18161, len(data.Get("input.0.content.0.text").Str))
		require.Empty(t, info.ResponsesInstructionsEcho)
		require.Equal(t, "priority", data.Get("service_tier").Str)
		require.Equal(t, "model=openai/gpt-6.3-astra-2026-12-11;tier=priority", info.CodexRoutingHint)
		require.JSONEq(t, data.Raw, normalize(data.Raw).Raw)
		prefix := normalize(`{"input":[{"type":"configuration_update"},{"type":"additional_tools","role":"developer","tools":[]},{"role":"user","content":"test"}]}`)
		require.Equal(t, "additional_tools", prefix.Get("input.1.type").Str)
		require.Equal(t, "developer", prefix.Get("input.2.role").Str)
		require.Equal(t, "test", prefix.Get("input.3.content").Str)
		require.False(t, prefix.Get("service_tier").Exists())
		require.NotContains(t, info.CodexRoutingHint, "tier=")
		for _, raw := range []string{
			`{"input":[{"role":"developer","content":"custom"},{"role":"user","content":"test"}]}`,
			`{"input":[{"role":"system","content":"custom"},{"role":"user","content":"test"}]}`,
			`{"instructions":"custom","input":"test"}`,
			`{"conversation":"conv","input":"test"}`,
			`{"input":[{"type":"function_call_output","call_id":"a","output":"out"}]}`,
		} {
			require.NotContains(t, normalize(raw).Raw, "You are Codex")
		}
		if ws {
			require.NotContains(t, normalize(`{"type":"response.create","input":"hi","generate":false}`).Raw, "You are Codex")
		}
	}
}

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

func TestManagedCodexHeaderPolicy(t *testing.T) {
	t.Setenv("CODEX_CLIENT_VERSION", "0.180.0")
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 9}}
	for _, tc := range []struct{ model, tier, want string }{
		{"gpt-test", "fast", "model=gpt-test;tier=priority"},
		{"gpt-test", "flex", "model=gpt-test;tier=flex"},
		{"gpt-test", "ultrafast", "model=gpt-test;tier=ultrafast"},
		{"gpt-test", "auto", "model=gpt-test"},
		{"gpt-test", "default", "model=gpt-test"},
		{"gpt-test;tier=flex", "", ""},
		{"gpt-test\r\nfake", "", ""},
	} {
		require.Equal(t, tc.want, codexRoutingHint(tc.model, tc.tier))
	}
	in := http.Header{}
	in.Add("X-Codex-Beta-Features", "feature_a")
	in.Add("X-Codex-Beta-Features", "feature_b")
	h := http.Header{}
	finalizeCodexHeaders(info, h, in, true)
	require.Equal(t, "feature_a,feature_b", h.Get("X-Codex-Beta-Features"))
	fields := map[string]json.RawMessage{"model": []byte(`"mapped"`), "input": []byte(`[{"type":"compaction_trigger"}]`)}
	require.NoError(t, PrepareCodexAccountFields(fields, info, true, false))
	finalizeCodexHeaders(info, h, in, true)
	require.Equal(t, "model=mapped", h.Get("X-Codex-Routing-Hint"))
	require.Equal(t, "feature_a,feature_b,remote_compaction_v2", h.Get("X-Codex-Beta-Features"))
	require.Equal(t, []string{"feature_a", "feature_b"}, in.Values("X-Codex-Beta-Features"))
	info.OpenAIAccountID = 0
	manual := http.Header{"User-Agent": {"custom"}}
	finalizeCodexHeaders(info, manual, in, false)
	require.Equal(t, http.Header{"User-Agent": {"custom"}}, manual)
}

func TestManagedCodexTurnStateOwnership(t *testing.T) {
	info := &relaycommon.RelayInfo{UserId: 11, TokenId: 22, UsingGroup: "default", ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 33}}
	state := fmt.Sprintf("opaque-%d", time.Now().UnixNano())
	check := func(want string) {
		t.Helper()
		h, in := http.Header{}, http.Header{}
		in.Set(codexTurnStateHeader, state)
		finalizeCodexHeaders(info, h, in, true)
		require.Equal(t, want, h.Get(codexTurnStateHeader))
		fields := map[string]json.RawMessage{"client_metadata": []byte(fmt.Sprintf(`{"x-codex-turn-state":%q}`, state))}
		require.NoError(t, PrepareCodexAccountFields(fields, info, true, false))
		require.Equal(t, want, gjson.GetBytes(fields["client_metadata"], "x-codex-turn-state").Str)
	}
	check("")
	require.True(t, service.BindCodexTurnState(info, state))
	check(state)
	info.OpenAIAccountID++
	check("")
	info.OpenAIAccountID--
	info.TokenId++
	check("")
}

func TestManagedCodexRelatedIDs(t *testing.T) {
	info := &relaycommon.RelayInfo{UserId: 1, TokenId: 2, ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 3}}
	const root = `{"session_id":"main","thread_id":"main","turn_id":"first","root_turn_id":"first","context_window_id":"context"}`
	const child = `{"session_id":"main","thread_id":"child","parent_thread_id":"main","forked_from_thread_id":"main","parent_turn_id":"first","root_turn_id":"first","turn_id":"next"}`
	project := func(thread, turn, nested string) gjson.Result {
		t.Helper()
		outer := map[string]string{
			"session_id": "main", "thread_id": thread, "turn_id": turn, "root_turn_id": "first",
			codexTurnField: nested,
		}
		if thread != "main" {
			outer["x-codex-parent-thread-id"] = "main"
			outer["parent_turn_id"] = "first"
		}
		meta, err := common.Marshal(outer)
		require.NoError(t, err)
		fields := map[string]json.RawMessage{"client_metadata": meta, "prompt_cache_key": []byte(`"main"`)}
		require.NoError(t, PrepareCodexAccountFields(fields, info, true, false))
		headers := http.Header{}
		headers.Set("Thread-Id", thread)
		headers.Set("X-Client-Request-Id", thread)
		headers.Set(codexTurnHeader, nested)
		scopeCodexHeaders(info, headers)
		body := gjson.ParseBytes(fields["client_metadata"])
		require.Equal(t, info.CodexSessionID, body.Get("session_id").Str)
		require.Equal(t, headers.Get("Thread-Id"), body.Get("thread_id").Str)
		require.Equal(t, headers.Get("X-Client-Request-Id"), body.Get("thread_id").Str)
		require.JSONEq(t, headers.Get(codexTurnHeader), body.Get(codexTurnField).Str)
		inner := gjson.Parse(headers.Get(codexTurnHeader))
		for _, key := range []string{"session_id", "thread_id", "turn_id", "root_turn_id"} {
			require.NotEmpty(t, inner.Get(key).Str)
			require.Equal(t, body.Get(key).Str, inner.Get(key).Str)
			require.NotEqual(t, gjson.Get(nested, key).Str, inner.Get(key).Str)
		}
		if thread != "main" {
			require.Equal(t, inner.Get("parent_thread_id").Str, body.Get("x-codex-parent-thread-id").Str)
			require.Equal(t, inner.Get("parent_turn_id").Str, body.Get("parent_turn_id").Str)
		}
		return inner
	}
	parent := project("main", "first", root)
	require.Equal(t, parent.Get("session_id").Str, parent.Get("thread_id").Str)
	require.Equal(t, parent.Get("turn_id").Str, parent.Get("root_turn_id").Str)
	require.NotEmpty(t, parent.Get("context_window_id").Str)
	require.NotEqual(t, "context", parent.Get("context_window_id").Str)
	fork := project("child", "next", child)
	require.NotEqual(t, fork.Get("thread_id").Str, fork.Get("session_id").Str)
	require.NotEqual(t, fork.Get("turn_id").Str, fork.Get("root_turn_id").Str)
	for _, key := range []string{"session_id", "parent_thread_id", "forked_from_thread_id"} {
		require.Equal(t, parent.Get("thread_id").Str, fork.Get(key).Str)
	}
	for _, key := range []string{"parent_turn_id", "root_turn_id"} {
		require.Equal(t, parent.Get("turn_id").Str, fork.Get(key).Str)
	}
	info.UserId++
	other := project("main", "first", root)
	require.NotEqual(t, parent.Get("root_turn_id").Str, other.Get("root_turn_id").Str)
	require.NotEqual(t, parent.Get("thread_id").Str, other.Get("thread_id").Str)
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
	fields["prompt_cache_options"] = []byte(`{"ttl":"12h"}`)
	fields["stream_options"] = []byte(`{"reasoning_summary_delivery":"sequential_cutoff"}`)
	require.NoError(t, PrepareCodexAccountFields(fields, info, false, false))
	require.Equal(t, `""`, string(fields["instructions"]))
	for _, k := range []string{"text", "tools", "parallel_tool_calls", "previous_response_id"} {
		require.Contains(t, fields, k)
	}
	for _, k := range []string{"stream", "stream_options", "store", "prompt_cache_key", "prompt_cache_options", "include"} {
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
