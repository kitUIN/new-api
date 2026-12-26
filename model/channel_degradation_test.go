package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestChannelDegradationScheduleAndResults(t *testing.T) {
	truncateTables(t)
	const now = int64(1000000)
	ch := &Channel{Models: "a,b"}
	require.NoError(t, DB.Create(ch).Error)
	load := func() *Channel {
		stored, err := GetChannelById(ch.Id, false)
		require.NoError(t, err)
		return stored
	}
	due := func(at int64) []int {
		ids, err := DueDegradationChannelIDs(at)
		require.NoError(t, err)
		return ids
	}
	claim := func(ch *Channel, scheduled bool, at int64) bool {
		ok, err := ch.ClaimDegradation(scheduled, at)
		require.NoError(t, err)
		return ok
	}
	require.Zero(t, load().Degradation)
	require.True(t, load().Degradation.IsStream())
	require.Error(t, ch.SetDegradationSchedule("a", -1, now, false))
	require.Error(t, ch.SetDegradationSchedule("a", MaxCheckIntervalMinutes+1, now, false))
	require.NoError(t, ch.SetFingerprintSchedule("b", 30, now))
	fingerprint := load().Fingerprint
	require.NoError(t, ch.SetDegradationSchedule("a", 10, now, false))
	first := load()
	require.False(t, first.Degradation.IsStream())
	at := first.Degradation.NextCheckAt
	require.GreaterOrEqual(t, at, now+660)
	require.LessOrEqual(t, at, now+720)
	require.Empty(t, due(at-1))
	require.Equal(t, []int{ch.Id}, due(at))
	require.True(t, claim(first, true, at))
	require.False(t, claim(load(), false, at))
	scheduled := DegradationResult{Model: "a", TestedAt: at, Decision: "mismatch", Checks: []DegradationCheck{{Prompt: "ciallo", Expected: "(∠・ω< )", Status: "mismatch", Reply: "未命中", Truncated: true}}}
	require.NoError(t, first.FinishDegradation(true, scheduled))
	require.False(t, claim(first, true, at+1))
	manual := load()
	next := manual.Degradation.NextCheckAt
	require.GreaterOrEqual(t, next, at+660)
	require.LessOrEqual(t, next, at+720)
	require.True(t, claim(manual, false, at+1))
	require.NoError(t, manual.FinishDegradation(false, DegradationResult{Model: "b", Decision: "passed"}))
	require.NoError(t, ch.Save(), "stale channel save")
	stored := load()
	require.Equal(t, fingerprint, stored.Fingerprint)
	require.Equal(t, next, stored.Degradation.NextCheckAt)
	require.Equal(t, &scheduled, stored.Degradation.ScheduledResult)
	require.Equal(t, "b", stored.Degradation.ManualResult.Model)
	require.Zero(t, stored.Degradation.LeaseUntil)
	clone := *stored
	clone.Id = 0
	require.NoError(t, DB.Create(&clone).Error)
	copied, err := GetChannelById(clone.Id, false)
	require.NoError(t, err)
	require.Zero(t, copied.Degradation)
	require.Zero(t, copied.Fingerprint)

	require.NoError(t, DB.Model(ch).Update("status", common.ChannelStatusManuallyDisabled).Error)
	require.Empty(t, due(next))
	require.False(t, claim(stored, false, next))
	require.NoError(t, DB.Model(ch).Update("status", common.ChannelStatusEnabled).Error)
	require.NoError(t, ch.SetDegradationSchedule("", 0, next, true))
	require.False(t, claim(stored, true, next))
	require.Empty(t, due(next+3600))
	require.True(t, claim(stored, false, next))
	owner := load()
	require.True(t, claim(owner, false, stored.Degradation.LeaseUntil))
	require.NoError(t, stored.FinishDegradation(false, scheduled))
	require.Equal(t, owner.Degradation.LeaseUntil, load().Degradation.LeaseUntil)
}
