package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestNewChannelDetectionDefaults(t *testing.T) {
	truncateTables(t)
	ch := &Channel{OtherSettings: `{"custom":1234567890123456789,"juice_test_enabled":null,"auto_test_enabled":null}`}
	require.NoError(t, DB.Create(ch).Error)
	require.False(t, ch.IsAutoTestEnabled())
	require.False(t, ch.IsJuiceTestEnabled())
	require.Contains(t, ch.OtherSettings, "1234567890123456789")
	enabled := &Channel{OtherSettings: `{"juice_test_enabled":true}`, Setting: common.GetPointer(`{"responses_image_urls":true}`)}
	require.NoError(t, DB.Create(enabled).Error)
	require.True(t, enabled.IsJuiceTestEnabled())
	require.False(t, enabled.IsAutoTestEnabled())
	require.True(t, enabled.GetSetting().ResponsesImageURLs)
	scheduled := &Channel{OtherSettings: `{"auto_test_enabled":true}`}
	require.NoError(t, DB.Create(scheduled).Error)
	require.True(t, scheduled.IsAutoTestEnabled())
	require.False(t, scheduled.IsJuiceTestEnabled())
	require.True(t, (&Channel{OtherSettings: "{}"}).IsAutoTestEnabled(), "legacy channels keep their schedule")
}

func TestChannelFingerprintScheduleAndResults(t *testing.T) {
	truncateTables(t)
	const now = int64(1000000)
	ch := &Channel{Models: "a,b", Status: common.ChannelStatusEnabled}
	require.NoError(t, DB.Create(ch).Error)
	load := func() *Channel {
		stored, err := GetChannelById(ch.Id, false)
		require.NoError(t, err)
		return stored
	}
	due := func(at int64) []int {
		ids, err := DueFingerprintChannelIDs(at)
		require.NoError(t, err)
		return ids
	}
	claim := func(ch *Channel, auto bool, at int64) bool {
		ok, err := ch.ClaimFingerprint(auto, at)
		require.NoError(t, err)
		return ok
	}
	require.Empty(t, due(now))
	require.Error(t, ch.SetFingerprintSchedule("a", -1, now))
	require.Error(t, ch.SetFingerprintSchedule("a", MaxCheckIntervalMinutes+1, now))
	require.NoError(t, ch.SetFingerprintSchedule("a", 10, now))
	first := load()
	require.Empty(t, due(now+599))
	require.GreaterOrEqual(t, first.Fingerprint.NextRunAt, now+660)
	require.LessOrEqual(t, first.Fingerprint.NextRunAt, now+720)
	claimAt := first.Fingerprint.NextRunAt
	require.Equal(t, []int{ch.Id}, due(claimAt))
	require.False(t, claim(first, true, claimAt-1))
	require.True(t, claim(first, true, claimAt))
	require.False(t, claim(load(), false, claimAt))
	require.Empty(t, due(claimAt))
	scheduled := FingerprintResult{Model: "a", Decision: "scored", Prediction: "candidate", Probability: common.GetPointer(0.0), UsedOutputs: 3, TestedAt: claimAt + 1}
	require.NoError(t, first.FinishFingerprint(true, scheduled))
	require.False(t, claim(first, true, claimAt+2), "stale scheduler cannot run twice")
	manual := load()
	require.True(t, claim(manual, false, claimAt+2))
	require.NoError(t, manual.FinishFingerprint(false, FingerprintResult{Model: "b", Decision: "request_error"}))
	require.NoError(t, ch.Save(), "stale channel save")
	state := load().Fingerprint
	require.Equal(t, &scheduled, state.Scheduled)
	require.Equal(t, "b", state.Manual.Model)
	require.GreaterOrEqual(t, state.NextRunAt, claimAt+660)
	require.LessOrEqual(t, state.NextRunAt, claimAt+720)
	require.Zero(t, state.RunningUntil)
	copy := *load()
	copy.Id = 0
	require.NoError(t, DB.Create(&copy).Error)
	storedCopy, err := GetChannelById(copy.Id, false)
	require.NoError(t, err)
	require.Zero(t, storedCopy.Fingerprint)

	require.NoError(t, DB.Model(ch).Update("status", common.ChannelStatusManuallyDisabled).Error)
	require.Empty(t, due(now+1200))
	require.False(t, claim(load(), false, now+1200))
	require.NoError(t, DB.Model(ch).Update("status", common.ChannelStatusEnabled).Error)
	stale := load()
	require.NoError(t, ch.SetFingerprintSchedule("", 0, now+1200))
	require.False(t, claim(stale, true, now+1200))
	require.Empty(t, due(now+3600))
	require.True(t, claim(stale, false, now+1201))
	next := load()
	require.True(t, claim(next, false, stale.Fingerprint.RunningUntil), "restart after abandoned claim")
	require.NoError(t, stale.FinishFingerprint(false, scheduled))
	require.Equal(t, next.Fingerprint.RunningUntil, load().Fingerprint.RunningUntil)
}
