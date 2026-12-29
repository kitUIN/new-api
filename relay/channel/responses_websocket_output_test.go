package channel

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Supply a frame through the same reader used for a checked-out connection.
func readOutputFrame(t *testing.T, b *responsesWebSocketBody, frame string) string {
	t.Helper()
	ch := make(chan wsFrame, 1)
	ch <- wsFrame{kind: websocket.TextMessage, data: []byte(frame)}
	b.firstRead = ch
	data, _, err := b.readEvent()
	require.NoError(t, err)
	return string(data)
}

func TestResponsesWebSocketOutputFallback(t *testing.T) {
	const done = `{"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"a"}}`
	const added = `{"type":"response.output_item.added","output_index":1,"item":{"type":"message","id":"b"}}`
	const terminal = `{"type":"response.completed","response":{"output":[]}}`
	for _, tc := range []struct {
		name    string
		frames  []string
		wantIDs string
	}{
		{"no done", []string{added, `{"type":"response.output_text.delta","output_index":1,"delta":"hi"}`}, "[]"},
		{"unfinished item", []string{done, added}, `["a"]`},
		{"sparse", []string{strings.Replace(done, ":0,", ":1000000000,", 1)}, `["a"]`},
		{"unindexed", []string{
			`{"type":"response.output_item.done","item":{"type":"reasoning","id":"r"}}`,
			`{"type":"response.output_item.done","item":{"type":"message","id":"m"}}`,
		}, `["r","m"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &responsesWebSocketBody{info: &relaycommon.RelayInfo{}, turn: &wsContinuation{count: 1}}
			for _, frame := range tc.frames {
				require.Equal(t, frame, readOutputFrame(t, b, frame))
			}
			result := readOutputFrame(t, b, terminal)
			require.Equal(t, tc.wantIDs, gjson.Get(result, "response.output.#.id").Raw)
			b.turn.complete([]byte(result))
			require.Zero(t, b.turn.count, "unproven output must not enable automatic continuation")
		})
	}
}

func TestResponsesWebSocketManagedDeltaOutput(t *testing.T) {
	b := &responsesWebSocketBody{info: &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 1}}, turn: &wsContinuation{count: 2}}
	readOutputFrame(t, b, `{"type":"response.output_text.delta","output_index":0,"delta":"hel","item_id":"msg"}`)
	readOutputFrame(t, b, `{"type":"response.output_text.delta","output_index":0,"delta":"lo","item_id":"msg"}`)
	result := readOutputFrame(t, b, `{"type":"response.done","response":{"output":[]}}`)
	require.Equal(t, "hello", gjson.Get(result, "response.output.0.content.0.text").Str)
	require.Equal(t, "msg", gjson.Get(result, "response.output.0.id").Str)
	require.Zero(t, b.turn.count)
}

func TestResponsesWebSocketManagedInterruptKeepsOnlyFinishedItems(t *testing.T) {
	b := &responsesWebSocketBody{info: &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 1}}}
	readOutputFrame(t, b, `{"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"done"}}`)
	readOutputFrame(t, b, `{"type":"response.output_text.delta","output_index":1,"item_id":"msg","delta":"unfinished"}`)
	readOutputFrame(t, b, `{"type":"response.output_item.interrupted","output_index":1,"item_id":"msg"}`)
	readOutputFrame(t, b, `{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","id":"fn"}}`)
	readOutputFrame(t, b, `{"type":"response.function_call_arguments.done","output_index":2,"item_id":"fn","arguments":"{}"}`)
	result := readOutputFrame(t, b, `{"type":"response.incomplete","response":{"output":[],"incomplete_details":{"reason":"interrupted"},"usage":{"total_tokens":20}}}`)
	require.JSONEq(t, `[{"type":"reasoning","id":"done"}]`, gjson.Get(result, "response.output").Raw)
	require.EqualValues(t, 20, gjson.Get(result, "response.usage.total_tokens").Int())
}

func TestResponsesWebSocketOutputSizeLimits(t *testing.T) {
	wsLimit, sseLimit := constant.ResponsesWebSocketMaxMessageMB, constant.StreamScannerMaxBufferMB
	t.Cleanup(func() {
		constant.ResponsesWebSocketMaxMessageMB, constant.StreamScannerMaxBufferMB = wsLimit, sseLimit
	})
	const terminal = `{"type":"response.completed","response":{"output":[],"usage":{"total_tokens":11}}}`
	constant.StreamScannerMaxBufferMB = 1
	for _, stream := range []bool{false, true} {
		constant.ResponsesWebSocketMaxMessageMB = 1
		if stream {
			constant.ResponsesWebSocketMaxMessageMB = 2
		}
		b := &responsesWebSocketBody{info: &relaycommon.RelayInfo{IsStream: stream}}
		image := strings.Repeat("a", 550<<10)
		for _, index := range []string{"0", "1", "2"} {
			frame := `{"type":"response.output_item.done","output_index":` + index + `,"item":{"type":"image_generation_call","result":"` + image + `"}}`
			require.Equal(t, frame, readOutputFrame(t, b, frame))
		}
		require.Equal(t, terminal, readOutputFrame(t, b, terminal))
	}
}

func TestManagedCodexWSProgressiveUsage(t *testing.T) {
	for _, kind := range []string{"response.done", "response.incomplete", "response.cancelled"} {
		b := &responsesWebSocketBody{info: &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 1}}}
		readOutputFrame(t, b, `{"type":"response.in_progress","usage":{"input_tokens":50,"input_tokens_details":{"cached_tokens":20}}}`)
		readOutputFrame(t, b, `{"type":"response.in_progress","response":{"usage":{"output_tokens":6}}}`)
		got := readOutputFrame(t, b, `{"type":"`+kind+`","response":{"usage":{"input_tokens":0},"output":[]}}`)
		require.EqualValues(t, 56, gjson.Get(got, "response.usage.total_tokens").Int())
		require.EqualValues(t, 20, gjson.Get(got, "response.usage.input_tokens_details.cached_tokens").Int())
	}
}

func TestManagedCodexWSMissingFields(t *testing.T) {
	const msg = `{"type":"message","id":"m","content":[{"type":"output_text","text":"","annotations":[{"x":9007199254740993}]}]}`
	b := &responsesWebSocketBody{info: &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 1}}, turn: &wsContinuation{count: 2}}
	readOutputFrame(t, b, `{"type":"response.output_text.delta","output_index":0,"item_id":"m","delta":"hello"}`)
	readOutputFrame(t, b, `{"type":"response.output_item.done","output_index":0,"item":`+msg+`}`)
	readOutputFrame(t, b, `{"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","name":"clock","id":"f","call_id":"c"}}`)
	readOutputFrame(t, b, `{"type":"response.function_call_arguments.done","item_id":"f","arguments":"{}"}`)
	got := readOutputFrame(t, b, `{"type":"response.done","response":{"output":[`+msg+`]}}`)
	require.Equal(t, "hello", gjson.Get(got, "response.output.0.content.0.text").Str)
	require.Equal(t, "9007199254740993", gjson.Get(got, "response.output.0.content.0.annotations.0.x").Raw)
	require.Equal(t, "{}", gjson.Get(got, "response.output.1.arguments").Str)
	require.Zero(t, b.turn.count)
}

func TestManagedCodexWSFailureClassification(t *testing.T) {
	for _, failure := range []string{
		`{"type":"response.failed","response":{"error":{"type":"usage_limit_reached","resets_in_seconds":120}}}`,
		`{"type":"error","error":{"type":"rate_limit_error"}}`,
		`{"type":"response.error","code":"rate_limit_exceeded"}`,
	} {
		b := &responsesWebSocketBody{info: &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 1}}}
		readOutputFrame(t, b, `{"type":"response.in_progress","usage":{"input_tokens":40,"output_tokens":2}}`)
		got := readOutputFrame(t, b, failure)
		require.EqualValues(t, 429, gjson.Get(got, "status").Int())
		require.EqualValues(t, 42, gjson.Get(got, "response.usage.total_tokens").Int())
	}
}

func TestManagedCodexCompletedMessageFillsBlankTerminal(t *testing.T) {
	const msg = `{"type":"message","id":"m","content":[{"type":"output_text","text":"done only"}]}`
	for _, tc := range []struct{ terminal, want string }{{"", "done only"}, {"authoritative", "authoritative"}} {
		b := &responsesWebSocketBody{info: &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 1}}}
		readOutputFrame(t, b, `{"type":"response.output_item.done","output_index":0,"item":`+msg+`}`)
		got := readOutputFrame(t, b, `{"type":"response.completed","response":{"output":[`+strings.Replace(msg, "done only", tc.terminal, 1)+`]}}`)
		require.Equal(t, tc.want, gjson.Get(got, "response.output.0.content.0.text").Str)
	}
}
