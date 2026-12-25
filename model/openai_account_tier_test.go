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
