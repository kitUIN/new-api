package openai

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type responsesFlushRecorder struct {
	*httptest.ResponseRecorder
	onFlush func()
}

func (w *responsesFlushRecorder) Flush() {
	w.ResponseRecorder.Flush()
	if w.onFlush != nil {
		w.onFlush()
	}
}

// Feed one frame per read and sample the previous frame's timestamp on the
// scanner goroutine, without relying on sleeps or downstream flush timing.
type responsesTimingReader struct {
	info   *relaycommon.RelayInfo
	events []string
	before []time.Time
}

func (r *responsesTimingReader) Read(p []byte) (int, error) {
	if len(r.events) == 0 {
		return 0, io.EOF
	}
	r.before = append(r.before, r.info.FirstResponseTime)
	frame := "data: " + r.events[0] + "\n\n"
	r.events = r.events[1:]
	if len(frame) > len(p) {
		return 0, io.ErrShortBuffer
	}
	return copy(p, frame), nil
}

func TestResponsesSemanticTTFT(t *testing.T) {
	for _, upstream := range []types.RelayTransport{types.RelayTransportHTTP, types.RelayTransportWebSocket} {
		for _, chat := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/chat=%t", upstream, chat), func(t *testing.T) {
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
				info := relaycommon.GenRelayInfoResponses(c, &dto.OpenAIResponsesRequest{})
				info.IsStream, info.DisablePing = true, true
				info.ChannelMeta = &relaycommon.ChannelMeta{UpstreamModelName: "gpt-test"}
				info.UpstreamTransport = upstream
				info.StartTime = time.Now().Add(-time.Second)
				info.MarkUpstreamRequestStart()
				info.MarkUpstreamFirstByte()
				_, _, firstByte, _ := info.UpstreamTiming()
				handler := OaiResponsesStreamHandler
				if chat {
					info.RelayFormat = types.RelayFormatOpenAI
					handler = OaiResponsesToChatStreamHandler
				}
				body := &responsesTimingReader{info: info, events: []string{
					`{"type":"response.created","response":{"id":"resp_1"}}`,
					`{"type":"response.in_progress"}`,
					`{"type":"response.output_item.added","item":{"type":"reasoning","summary":[]}}`,
					`{"type":"response.output_text.delta","delta":"hello"}`,
					`{"type":"response.completed","response":{"usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}}`,
				}}
				usage, apiErr := handler(c, info, &http.Response{Body: io.NopCloser(body)})
				require.Nil(t, apiErr)
				require.Equal(t, 7, usage.TotalTokens)
				require.Equal(t, 5, info.ReceivedResponseCount)
				require.Len(t, body.before, 5)
				require.Equal(t, body.before[0], body.before[2], "preamble must not set TTFT")
				require.False(t, body.before[3].Before(firstByte), "empty output item must set TTFT")
				require.Equal(t, body.before[3], info.FirstResponseTime, "later deltas cannot move TTFT")
				_, _, recordedFirstByte, _ := info.UpstreamTiming()
				require.Equal(t, firstByte, recordedFirstByte)
				other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 1, 0, 1)
				require.Equal(t, float64(body.before[3].UnixMilli()-info.StartTime.UnixMilli()), other["frt"])
				require.Contains(t, recorder.Body.String(), "hello")
				if !chat {
					require.Contains(t, recorder.Body.String(), "response.created")
					require.Contains(t, recorder.Body.String(), "response.output_item.added")
				}
			})
		}
	}
}

func TestResponsesSemanticEventRules(t *testing.T) {
	httpInfo := &relaycommon.RelayInfo{UpstreamTransport: types.RelayTransportHTTP}
	wsInfo := &relaycommon.RelayInfo{UpstreamTransport: types.RelayTransportWebSocket}
	for _, info := range []*relaycommon.RelayInfo{httpInfo, wsInfo} {
		for _, kind := range []string{"response.queued", "response.metadata", "codex.rate_limits", "codex.response.metadata", "keepalive", "error", "response.failed", "response.error"} {
			require.False(t, startsResponsesTTFT(info, fmt.Sprintf(`{"type":%q}`, kind)), kind)
		}
		require.False(t, startsResponsesTTFT(info, `not-json`))
		require.True(t, startsResponsesTTFT(info, `{"type":"response.content_part.added"}`))
		require.True(t, startsResponsesTTFT(info, `{"type":"response.output_text.delta","delta":"hi"}`))
	}
	require.True(t, startsResponsesTTFT(httpInfo, `{"type":"response.completed"}`))
	require.False(t, startsResponsesTTFT(wsInfo, `{"type":"response.completed"}`))
	require.False(t, startsResponsesTTFT(wsInfo, `{"type":"codex.notice"}`))
}

// Keep the upstream body open after the event. A terminal event or client
// cancellation must finish the relay without waiting for an upstream EOF.
func runResponsesStreamEvent(t *testing.T, event string, cancelOnFlush bool) (*httptest.ResponseRecorder, *relaycommon.RelayInfo, *dto.Usage, *types.NewAPIError, relaycommon.StreamEndReason) {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	reader, writer := io.Pipe()
	t.Cleanup(func() {
		cancel()
		_ = reader.Close()
		_ = writer.Close()
	})
	recorder := httptest.NewRecorder()
	var reasonAtFlush relaycommon.StreamEndReason
	responseWriter := &responsesFlushRecorder{ResponseRecorder: recorder}
	c, _ := gin.CreateTestContext(responseWriter)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)
	info := relaycommon.GenRelayInfoResponses(c, &dto.OpenAIResponsesRequest{})
	info.ChannelMeta = &relaycommon.ChannelMeta{}
	info.IsStream, info.DisablePing = true, true
	responseWriter.onFlush = func() {
		reasonAtFlush = info.StreamStatus.EndReason
		if cancelOnFlush {
			cancel()
		}
	}
	info.MarkUpstreamRequestStart()

	go func() {
		_, _ = fmt.Fprintf(writer, "data: %s\n\n", event)
	}()
	var usage *dto.Usage
	var streamErr *types.NewAPIError
	done := make(chan struct{})
	go func() {
		usage, streamErr = OaiResponsesStreamHandler(c, info, &http.Response{Body: reader})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		cancel()
		_ = reader.Close()
		_ = writer.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("stream did not stop after closing the upstream body")
		}
		t.Fatal("stream waited for upstream EOF instead of finishing promptly")
	}
	return recorder, info, usage, streamErr, reasonAtFlush
}

func TestOaiResponsesStreamHandler_TerminalEvent(t *testing.T) {
	for _, eventType := range []string{"response.completed", "response.incomplete"} {
		for _, cancelOnFlush := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/cancel_on_flush=%t", eventType, cancelOnFlush), func(t *testing.T) {
				event := fmt.Sprintf(`{"type":%q,"response":{"usage":{"input_tokens":120,"output_tokens":7,"total_tokens":127,"input_tokens_details":{"cached_tokens":100,"audio_tokens":15}}}}`, eventType)
				recorder, info, usage, streamErr, reasonAtFlush := runResponsesStreamEvent(t, event, cancelOnFlush)

				require.Nil(t, streamErr)
				require.NotNil(t, usage)
				require.Equal(t, 120, usage.PromptTokens)
				require.Equal(t, 7, usage.CompletionTokens)
				require.Equal(t, 127, usage.TotalTokens)
				require.Equal(t, 100, usage.PromptTokensDetails.CachedTokens)
				require.Equal(t, 15, usage.PromptTokensDetails.AudioTokens)
				require.Contains(t, recorder.Body.String(), "event: "+eventType)
				require.Contains(t, recorder.Body.String(), "data: "+event)
				require.Equal(t, relaycommon.StreamEndReasonDone, reasonAtFlush, "completion must be recorded before the client receives the terminal event")
				require.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
				require.Nil(t, info.StreamStatus.EndError)
				require.False(t, info.StreamStatus.HasErrors())
				_, _, _, end := info.UpstreamTiming()
				require.False(t, end.IsZero(), "upstream receipt must finish before the relay returns")
			})
		}
	}
}

func TestOaiResponsesStreamHandler_ClientGoneBeforeTerminal(t *testing.T) {
	event := `{"type":"response.created","response":{"id":"resp_test"}}`
	recorder, info, usage, streamErr, reasonAtFlush := runResponsesStreamEvent(t, event, true)

	require.Nil(t, streamErr)
	require.NotNil(t, usage)
	require.Zero(t, usage.TotalTokens)
	require.Contains(t, recorder.Body.String(), event)
	require.True(t, info.HasSendResponse(), "a forwarded preamble must still prevent failover")
	require.False(t, info.HasFirstResponseTime())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 1, 0, 1)
	require.NotContains(t, other, "frt")
	require.NotContains(t, other, "first_response_ms")
	require.NotContains(t, other, "upstream_to_first_response_ms")
	require.Equal(t, relaycommon.StreamEndReasonNone, reasonAtFlush)
	require.Equal(t, relaycommon.StreamEndReasonClientGone, info.StreamStatus.EndReason)
	require.ErrorIs(t, info.StreamStatus.EndError, context.Canceled)
}

func TestOaiResponsesStreamHandler_UpstreamFailure(t *testing.T) {
	event := `{"type":"response.failed","response":{"error":{"type":"server_error","code":"upstream_failed","message":"generation failed"}}}`
	recorder, info, usage, streamErr, _ := runResponsesStreamEvent(t, event, false)

	require.Nil(t, usage)
	require.NotNil(t, streamErr)
	require.Contains(t, streamErr.Error(), "generation failed")
	require.Empty(t, recorder.Body.String())
	require.Equal(t, relaycommon.StreamEndReasonHandlerStop, info.StreamStatus.EndReason)
	require.True(t, info.StreamStatus.HasErrors())
}
