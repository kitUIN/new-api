package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestOpenAIAccountUsageSnapshot(t *testing.T) {
	a := OpenAIAccount{WindowID: "codex-current", FetchedAt: 1704067200}
	for _, raw := range []string{"", "null", "{}", "{", `{"seven_day":{"utilization":"invalid"}}`} {
		a.UsageJSON = raw
		require.Nil(t, a.usageSnapshot(), raw)
	}

	a.UsageJSON = `{"seven_day":{"window_id":"saved","utilization":78,"window_stats":{"requests":0,"tokens":2400000000,"cost":1749.72,"user_cost":50}},"access_token":"private"}`
	usage := a.usageSnapshot()
	require.NotNil(t, usage)
	require.Nil(t, usage.FiveHour)
	require.Equal(t, "2024-01-01T00:00:00Z", usage.UpdatedAt)
	require.Equal(t, a.WindowID, usage.SevenDay.WindowID)
	require.Equal(t, int64(0), *usage.SevenDay.WindowStats.Requests)
	require.Equal(t, int64(2400000000), usage.SevenDay.WindowStats.Tokens)
	require.Equal(t, 1749.72, usage.SevenDay.WindowStats.Cost)
	raw, err := common.Marshal(usage)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "user_cost")
	require.NotContains(t, string(raw), "private")

	a.WindowID = ""
	require.Equal(t, "saved", a.usageSnapshot().SevenDay.WindowID)
	a.UsageJSON = `{"updated_at":"2024-01-02T01:02:03Z","five_hour":{"utilization":null,"utilization_unknown":true}}`
	usage = a.usageSnapshot()
	require.Equal(t, "2024-01-02T01:02:03Z", usage.UpdatedAt)
	require.Nil(t, usage.SevenDay)
	require.Nil(t, usage.FiveHour.Utilization)
	require.True(t, usage.FiveHour.UtilizationUnknown)
}
