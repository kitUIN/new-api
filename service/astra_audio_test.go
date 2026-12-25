package service

import (
	"encoding/base64"
	"encoding/binary"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAstraAudioTieredCachedPrefix(t *testing.T) {
	const expr = `tier("standard", p * 2 + cr + ai * 4)`
	info := &relaycommon.RelayInfo{OriginModelName: "gpt-6.3-astra", TieredBillingSnapshot: &billingexpr.BillingSnapshot{
		BillingMode: "tiered_expr", ExprString: expr, ExprHash: billingexpr.ExprHashString(expr),
		GroupRatio: 1, ExprVersion: billingexpr.ExprVersion(expr),
	}}
	usage := &dto.Usage{PromptTokens: 120, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 60, AudioTokens: 100}}
	summary := textQuotaSummary{}
	require.NotNil(t, applyTieredTextQuota(info, &summary, usage))
	require.Equal(t, "0.0003", summary.Quota.String())
}

func TestAstraAudioEstimate(t *testing.T) {
	count, media := constant.CountToken, constant.GetMediaToken
	constant.CountToken, constant.GetMediaToken = true, true
	t.Cleanup(func() { constant.CountToken, constant.GetMediaToken = count, media })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	info := &relaycommon.RelayInfo{OriginModelName: "gpt-6.3-astra", RelayFormat: types.RelayFormatOpenAIResponses, IsStream: true}
	common.SetContextKey(c, constant.ContextKeyOriginalModel, info.OriginModelName)
	// One second of mono 16-bit audio at 16 kHz.
	wav := make([]byte, 44+32000)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], 16000)
	binary.LittleEndian.PutUint32(wav[28:], 32000)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], 32000)
	pcm64 := base64.StdEncoding.EncodeToString(wav[44:])
	wav64 := base64.StdEncoding.EncodeToString(wav)
	for _, tc := range []struct {
		name, fields string
		want         int
	}{
		{"PCM", `"audio_url":"data:audio/pcm;base64,` + pcm64 + `","format":{"type":"audio/pcm","sample_rate":16000}`, 20},
		{"WAV", `"audio_url":"data:audio/wav;base64,` + wav64 + `"`, 20},
		{"legacy", `"input_audio":{"data":"` + wav64 + `","format":"wav"}`, 20},
		{"file", `"file_id":"file-opaque"`, 256},
		{"no fetch", `"audio_url":"https://invalid.example/audio.wav"`, 256},
		{"invalid", `"audio_url":"data:audio/wav;base64,!!!"`, 256},
		{"unknown sample rate", `"audio_url":"data:audio/pcm;base64,AAAA"`, 256},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := dto.OpenAIResponsesRequest{Input: []byte(`[{"role":"user","content":[{"type":"input_audio",` + tc.fields + `}]}]`)}
			meta := req.GetTokenCountMeta()
			got, err := EstimateRequestToken(c, meta, info)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.want, meta.EstimatedAudioTokens)
		})
	}
}

func TestAstraAudioSettlementUsesOnlyReportedDetails(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{OriginModelName: "alias", ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-6.3-astra"}, PriceData: types.PriceData{TokenPrices: &types.TokenPrices{Input: 2, Output: 4, CacheRead: common.GetPointer(float64(1))}, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}}}
	info.SetEstimatePromptTokens(2000)
	for _, tc := range []struct {
		ratio       float64
		audio, want int
	}{
		{1, 80, 124}, {2, 80, 204}, {2, 0, 124}, {2, 120, 224}, {0, 80, 44},
	} {
		info.PriceData.TokenPrices.AudioInput = common.GetPointer(2 * tc.ratio)
		usage := &dto.Usage{PromptTokens: 120, CompletionTokens: 7, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 20, AudioTokens: tc.audio}}
		summary := calculateTextQuotaSummary(c, info, usage)
		require.Equal(t, billingexpr.QuotaRound(float64(tc.want)*2e-6), summary.Quota)
		require.Equal(t, 120, summary.PromptTokens)
	}
}
