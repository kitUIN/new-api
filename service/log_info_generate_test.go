package service

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAppendBillingInfoIncludesOpenAIFastModeMetadata(t *testing.T) {
	other := map[string]interface{}{}
	appendBillingInfo(&relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeOpenAI,
		},
		ServiceTier:                  "priority",
		ServiceTierBillingMultiplier: relaycommon.OpenAIFastModeBillingMultiplier,
	}, other)

	require.Equal(t, "fast", other["service_tier"])
	require.Equal(t, relaycommon.OpenAIFastModeBillingMultiplier, other["service_tier_multiplier"])
}

func TestAppendBillingInfoIncludesOpenAIUltrafastServiceTierMetadata(t *testing.T) {
	other := map[string]interface{}{}
	appendBillingInfo(&relaycommon.RelayInfo{
		ChannelMeta:                  &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI},
		ServiceTier:                  "ultrafast",
		ServiceTierBillingMultiplier: relaycommon.OpenAIUltrafastModeBillingMultiplier,
	}, other)
	require.Equal(t, "ultrafast", other["service_tier"])
	require.Equal(t, 8.0, other["service_tier_multiplier"])
}

func TestAppendBillingInfoIncludesOpenAIDefaultServiceTierMetadata(t *testing.T) {
	other := map[string]interface{}{}
	appendBillingInfo(&relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeOpenAI,
		},
		ServiceTier:                  "ultrafast",
		ServiceTierBillingMultiplier: 1,
	}, other)

	require.Equal(t, "default", other["service_tier"])
	require.Equal(t, float64(1), other["service_tier_multiplier"])
}

func TestAppendBillingInfoOmitsServiceTierMetadataForOtherChannels(t *testing.T) {
	other := map[string]interface{}{}
	appendBillingInfo(&relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeAzure,
		},
		ServiceTier:                  "fast",
		ServiceTierBillingMultiplier: relaycommon.OpenAIFastModeBillingMultiplier,
	}, other)

	require.NotContains(t, other, "service_tier")
	require.NotContains(t, other, "service_tier_multiplier")
}

func TestAppendRelayTransportInfoMarksOnlyWebSocket(t *testing.T) {
	webSocketOther := map[string]interface{}{}
	AppendRelayTransportInfo(&relaycommon.RelayInfo{
		Transport: types.RelayTransportWebSocket,
	}, webSocketOther)
	require.Equal(t, true, webSocketOther["ws"])
	require.NotContains(t, webSocketOther, "ws_warmup")

	httpOther := map[string]interface{}{}
	AppendRelayTransportInfo(&relaycommon.RelayInfo{
		Transport: types.RelayTransportHTTP,
	}, httpOther)
	require.NotContains(t, httpOther, "ws")
}

func TestResponsesCompactionLogMarker(t *testing.T) {
	for _, tc := range []struct {
		name, input  string
		stream, want bool
	}{
		{"trigger", `[{"type":"message"},{"type":"compaction_trigger"}]`, true, true},
		{"escaped and not last", `[{"type":"compaction\u005ftrigger"},{"type":"message"}]`, true, true},
		{"not streaming", `[{"type":"compaction_trigger"}]`, false, false},
		{"replay", `[{"type":"compaction","encrypted_content":"opaque"}]`, true, false},
		{"nested", `[{"type":"message","content":[{"type":"compaction_trigger"}]}]`, true, false},
		{"quoted example", `[{"type":"function_call_output","output":"{\"type\":\"compaction_trigger\"}"}]`, true, false},
		{"ordinary summary", `"summarize compaction_trigger"`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
			c.Request.Header.Set("X-Codex-Beta-Features", "remote_compaction_v2")
			req := &dto.OpenAIResponsesRequest{Input: []byte(tc.input), Stream: common.GetPointer(tc.stream)}
			info := relaycommon.GenRelayInfoResponses(c, req)
			require.Equal(t, tc.input, string(req.Input))
			pending := map[string]any{}
			AppendRelayTransportInfo(info, pending)
			info.ChannelMeta = &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI}
			info.UpstreamTransport = types.RelayTransportWebSocket
			settled := GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 1, 0, 1)
			for _, other := range []map[string]any{pending, settled} {
				if tc.want {
					require.Equal(t, true, other["native_compaction_v2"])
				} else {
					require.NotContains(t, other, "native_compaction_v2")
				}
			}
		})
	}
}

func TestAppendRelayTimingSplitsPreparation(t *testing.T) {
	start := time.Now().Add(-time.Second)
	for _, tc := range []struct {
		name      string
		received  time.Time
		receiveMs int64
		prepareMs int64
		split     bool
	}{
		{"normal", start.Add(40 * time.Millisecond), 40, 60, true},
		{"zero", start, 0, 100, true},
		{"legacy", time.Time{}, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			other := map[string]interface{}{}
			AppendRelayTimingInfo(nil, &relaycommon.RelayInfo{StartTime: start, RequestBodyReceivedTime: tc.received, UpstreamRequestStartTime: start.Add(100 * time.Millisecond)}, other)
			require.Equal(t, int64(100), other["pre_upstream_ms"])
			if tc.split {
				require.Equal(t, tc.receiveMs, other["request_body_receive_ms"])
				require.Equal(t, tc.prepareMs, other["upstream_prepare_ms"])
				require.Equal(t, formatRelayTiming(tc.received), other["request_body_received_at"])
			} else {
				require.NotContains(t, other, "request_body_receive_ms")
				require.NotContains(t, other, "upstream_prepare_ms")
			}
		})
	}
}

func TestAppendRelayTimingRecordsBodyReceiptSeparately(t *testing.T) {
	start := time.Now().Add(-10 * time.Second)
	info := &relaycommon.RelayInfo{
		StartTime:                  start,
		UpstreamRequestStartTime:   start.Add(100 * time.Millisecond),
		UpstreamResponseHeaderTime: start.Add(200 * time.Millisecond),
		UpstreamFirstByteTime:      start.Add(500 * time.Millisecond),
		UpstreamRequestEndTime:     start.Add(5 * time.Second),
	}
	other := map[string]interface{}{}
	info.RecordPreparationDuration("responses_copy", 1500*time.Microsecond)
	AppendRelayTimingInfo(nil, info, other)
	require.Equal(t, map[string]float64{"responses_copy": 1.5}, other["prepare_stages_ms"])
	require.Equal(t, 2, other["relay_timing_version"])
	require.Equal(t, int64(100), other["upstream_header_ms"])
	require.Equal(t, int64(400), other["upstream_first_byte_ms"])
	require.Equal(t, int64(4900), other["upstream_total_ms"])
	require.Equal(t, formatRelayTiming(info.UpstreamFirstByteTime), other["upstream_first_byte_at"])
	require.Equal(t, formatRelayTiming(info.UpstreamRequestEndTime), other["upstream_request_end_at"])
}
