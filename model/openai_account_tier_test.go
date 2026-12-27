package model

import (
	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestManagedCodexServiceTierDefaults(t *testing.T) {
	ch := Channel{Type: constant.ChannelTypeCodex}
	require.False(t, ch.GetOtherSettings().AllowServiceTier)
	ch.OpenAIAccountID = 10
	for _, settings := range []string{"", "{}", `{"use_responses_websocket":true}`} {
		ch.OtherSettings = settings
		require.True(t, ch.GetOtherSettings().AllowServiceTier)
	}
	settings := ch.GetOtherSettings()
	settings.AllowServiceTier = false
	ch.SetOtherSettings(settings)
	require.False(t, ch.GetOtherSettings().AllowServiceTier)
	require.True(t, ch.GetOtherSettings().UseResponsesWebSocket)
}

func TestChannelValidatesServiceTierMode(t *testing.T) {
	for _, mode := range []string{"", "disabled", "passthrough", "fast", "ultrafast"} {
		ch := Channel{OtherSettings: `{"service_tier_mode":"` + mode + `"}`}
		require.NoError(t, ch.ValidateSettings())
		require.Equal(t, mode, string(ch.GetOtherSettings().ServiceTierMode))
	}
	for _, settings := range []string{`{"service_tier_mode":"typo"}`, `{"service_tier_mode":true}`} {
		require.Error(t, (&Channel{OtherSettings: settings}).ValidateSettings())
	}
}

func TestChannelServiceTierSchedule(t *testing.T) {
	ch := Channel{OtherSettings: `{"service_tier_mode":"fast","service_tier_schedule":{"at":1840000021,"mode":"passthrough"}}`}
	require.NoError(t, ch.ValidateSettings())
	settings := ch.GetOtherSettings()
	require.NotNil(t, settings.ServiceTierSchedule)
	ch.SetOtherSettings(settings)
	require.Equal(t, settings, ch.GetOtherSettings())
	require.Equal(t, "fast", string(settings.WithServiceTierAt(1840000020).ServiceTierMode))
	require.Equal(t, "passthrough", string(settings.WithServiceTierAt(1840000021).ServiceTierMode))
	require.Equal(t, "passthrough", string(settings.WithServiceTierAt(1840000022).ServiceTierMode))
	require.Equal(t, "fast", string(settings.ServiceTierMode))
	for _, change := range []string{
		`{}`, `{"mode":"fast"}`, `{"at":1840000021}`, `{"at":1840000021,"mode":"bad"}`,
		`{"at":-1,"mode":"disabled"}`, `{"at":1840000021000,"mode":"passthrough"}`,
	} {
		ch.OtherSettings = `{"service_tier_schedule":` + change + `}`
		require.Error(t, ch.ValidateSettings(), change)
	}
}
