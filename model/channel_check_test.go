package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestChannelCheckHistory(t *testing.T) {
	truncateTables(t)
	ch := &Channel{Models: "a,b"}
	require.NoError(t, DB.Create(ch).Error)
	old := FingerprintResult{Model: "a", Decision: "partial", TestedAt: 100, UsedOutputs: 1}
	require.NoError(t, DB.Table("channels").Where("id = ?", ch.Id).Update("fingerprint_manual", old).Error)
	require.NoError(t, ch.SetFingerprintSchedule("a", 1, 100))
	ch, err := GetChannelById(ch.Id, false)
	require.NoError(t, err)
	now := ch.Fingerprint.NextRunAt
	ok, err := ch.ClaimFingerprint(true, now)
	require.NoError(t, err)
	require.True(t, ok)
	scheduled := FingerprintResult{Model: "a", Decision: "request_error", TestedAt: now}
	require.NoError(t, ch.FinishFingerprint(true, scheduled))
	for i := 1; i <= checkHistoryLimit+2; i++ {
		ok, err = ch.ClaimFingerprint(false, now+int64(i))
		require.NoError(t, err)
		require.True(t, ok)
		result := FingerprintResult{Model: "b", Decision: "scored", Probability: common.GetPointer(0.0), UsedOutputs: 3, TestedAt: now + int64(i)}
		require.NoError(t, ch.FinishFingerprint(false, result))
		require.NoError(t, ch.FinishFingerprint(false, old), "replaying a completion must do nothing")
		if i == 1 {
			require.NoError(t, ch.LoadCheckHistory("fingerprint"))
			require.Len(t, ch.Fingerprint.History, 3)
			require.Equal(t, old, ch.Fingerprint.History[1].Result)
			require.Equal(t, result, ch.Fingerprint.History[2].Result)
		}
	}
	stored, err := GetChannelById(ch.Id, false)
	require.NoError(t, err)
	require.Empty(t, stored.Fingerprint.History)
	require.Error(t, stored.LoadCheckHistory("unknown"))
	require.NoError(t, stored.LoadCheckHistory("fingerprint"))
	items := stored.Fingerprint.History
	require.Len(t, items, checkHistoryLimit+1)
	require.True(t, items[0].Scheduled)
	require.Equal(t, scheduled, items[0].Result)
	require.Equal(t, now+3, items[1].Result.TestedAt)
	require.Equal(t, *stored.Fingerprint.Manual, items[len(items)-1].Result)

	ok, err = ch.ClaimDegradation(false, now)
	require.NoError(t, err)
	require.True(t, ok)
	stale := *ch
	ok, err = ch.ClaimDegradation(false, ch.Degradation.LeaseUntil)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, stale.FinishDegradation(false, DegradationResult{Decision: "passed"}))
	check := DegradationResult{Model: "a", Decision: "mismatch", TestedAt: now, Checks: []DegradationCheck{
		{Prompt: "ciallo", Expected: "(∠・ω< )", Status: "mismatch", Reply: "ciallo", Truncated: true},
	}}
	require.NoError(t, ch.FinishDegradation(false, check))
	require.NoError(t, stored.LoadCheckHistory("degradation"))
	require.Len(t, stored.Degradation.History, 1)
	require.Equal(t, check, stored.Degradation.History[0].Result)
	clone := *stored
	clone.Id = 0
	require.NoError(t, DB.Create(&clone).Error)
	require.NoError(t, clone.LoadCheckHistory("degradation"))
	require.Empty(t, clone.Degradation.History)
	require.NoError(t, clone.LoadCheckHistory("fingerprint"))
	require.Empty(t, clone.Fingerprint.History)
	require.NoError(t, ch.Delete())
	var count int64
	require.NoError(t, DB.Model(&ChannelCheckRecord{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestChannelCheckHistoryRollback(t *testing.T) {
	truncateTables(t)
	ch := &Channel{}
	require.NoError(t, DB.Create(ch).Error)
	ok, err := ch.ClaimFingerprint(false, 1000)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, DB.Migrator().DropTable(&ChannelCheckRecord{}))
	t.Cleanup(func() { require.NoError(t, DB.AutoMigrate(&ChannelCheckRecord{})) })
	require.Error(t, ch.FinishFingerprint(false, FingerprintResult{Decision: "partial"}))
	stored, err := GetChannelById(ch.Id, false)
	require.NoError(t, err)
	require.Equal(t, ch.Fingerprint.RunningUntil, stored.Fingerprint.RunningUntil)
	require.Nil(t, stored.Fingerprint.Manual)
}

func TestDisabledChannelCleanupIsolatesHistory(t *testing.T) {
	truncateTables(t)
	channels := []*Channel{{}, {}, {}}
	for _, ch := range channels {
		require.NoError(t, DB.Create(ch).Error)
		ok, err := ch.ClaimDegradation(false, 1000)
		require.NoError(t, err)
		require.True(t, ok)
		require.NoError(t, ch.FinishDegradation(false, DegradationResult{Decision: "passed", TestedAt: 1001}))
	}
	require.NoError(t, DB.Model(channels[0]).Update("status", common.ChannelStatusAutoDisabled).Error)
	require.NoError(t, DB.Model(channels[1]).Update("status", common.ChannelStatusManuallyDisabled).Error)
	count, err := DeleteDisabledChannel()
	require.NoError(t, err)
	require.EqualValues(t, 2, count)
	var ids []int
	require.NoError(t, DB.Model(&ChannelCheckRecord{}).Pluck("channel_id", &ids).Error)
	require.Equal(t, []int{channels[2].Id}, ids)
}
