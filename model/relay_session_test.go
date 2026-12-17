package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestRelaySessionActivityPreservesOverrideAndExpires(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&RelaySession{}))
	now := time.Now().Unix()
	session := &RelaySession{ID: t.Name(), UserID: 7, TokenID: 11, SessionKey: "conversation", LastGroup: "A", LastSeenAt: now, CreatedAt: now}
	t.Cleanup(func() { DB.Where("id = ?", session.ID).Delete(&RelaySession{}) })
	require.NoError(t, TouchRelaySession(session))
	updated, err := UpdateRelaySessionGroup(session.ID, "B")
	require.NoError(t, err)
	require.True(t, updated)

	// A request holding old activity data must never overwrite the manual setting.
	require.NoError(t, TouchRelaySession(session))
	require.Error(t, session.ClaimRoute("A", 1))
	stored, err := GetActiveRelaySession(session.ID)
	require.NoError(t, err)
	require.Equal(t, "B", stored.OverrideGroup)
	require.Equal(t, "A", stored.LastGroup)

	require.NoError(t, DB.Model(&RelaySession{}).Where("id = ?", session.ID).Update("last_seen_at", now-RelaySessionIdleSeconds).Error)
	_, err = GetActiveRelaySession(session.ID)
	require.Error(t, err)
	updated, err = UpdateRelaySessionGroup(session.ID, "A")
	require.NoError(t, err)
	require.False(t, updated)
	require.NoError(t, TouchRelaySession(session))
	stored, err = GetActiveRelaySession(session.ID)
	require.NoError(t, err)
	require.Empty(t, stored.OverrideGroup)
	require.Zero(t, stored.LastChannelID)
}

func TestRelaySessionPermanentLockAndDisabledClaim(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&RelaySession{}, &Channel{}))
	one := Channel{Name: "one", Key: "one", Status: common.ChannelStatusEnabled}
	two := Channel{Name: "two", Key: "two", Status: common.ChannelStatusEnabled}
	require.NoError(t, DB.Create(&one).Error)
	require.NoError(t, DB.Create(&two).Error)
	t.Cleanup(func() {
		DB.Where("id IN ?", []int{one.Id, two.Id}).Delete(&Channel{})
		DB.Where("id = ?", t.Name()).Delete(&RelaySession{})
	})
	now := time.Now().Unix()
	old := &RelaySession{ID: t.Name(), LastGroup: "A", OverrideGroup: "A", CreatedAt: now - 86400, LastSeenAt: now - 86400, LastChannelID: one.Id}
	require.NoError(t, TouchRelaySession(old))
	require.NoError(t, DeleteExpiredRelaySessions())
	require.NoError(t, TouchRelaySession(&RelaySession{ID: t.Name(), LastGroup: "B", CreatedAt: now, LastSeenAt: now}))
	locked, err := GetRelaySessionForRouting(old.ID)
	require.NoError(t, err)
	require.Equal(t, one.Id, locked.LastChannelID)
	require.Equal(t, "A", locked.LastGroup)
	require.Equal(t, "A", locked.OverrideGroup)
	require.Equal(t, old.CreatedAt, locked.CreatedAt)
	require.NoError(t, DB.Model(&one).Update("status", common.ChannelStatusAutoDisabled).Error)
	replacement, err := GetRelaySessionForRouting(old.ID)
	require.NoError(t, err)
	require.Equal(t, one.Id, replacement.DisabledChannelID)
	other := *replacement
	require.NoError(t, DB.Model(&one).Update("status", common.ChannelStatusEnabled).Error)
	require.Error(t, replacement.ClaimRoute("A", two.Id))
	require.NoError(t, DB.Model(&one).Update("status", common.ChannelStatusAutoDisabled).Error)
	require.NoError(t, replacement.ClaimRoute("A", two.Id))
	require.NoError(t, other.ClaimRoute("B", 99999))
	require.Equal(t, two.Id, other.LastChannelID)
	require.Equal(t, "A", other.LastGroup)
	require.NoError(t, DB.Delete(&two).Error)
	_, err = GetRelaySessionForRouting(old.ID)
	require.Error(t, err)
}

func TestRelaySessionChannelBatchRollsBackOnConcurrentChange(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&RelaySession{}, &Channel{}))
	target := Channel{Name: "target", Key: "test", Status: common.ChannelStatusEnabled}
	require.NoError(t, DB.Create(&target).Error)
	rows := []RelaySession{
		{ID: t.Name() + "a", LastGroup: "A", LastChannelID: target.Id + 1, ModelName: "m"},
		{ID: t.Name() + "b", LastGroup: "A", LastChannelID: target.Id + 2, ModelName: "m"},
	}
	t.Cleanup(func() {
		DB.Where("id IN ?", []string{rows[0].ID, rows[1].ID}).Delete(&RelaySession{})
		DB.Delete(&target)
	})
	require.NoError(t, DB.Create(&rows).Error)
	changes := []RelaySessionChange{
		{Before: rows[0], Group: "B", OverrideGroup: "B", ChannelID: target.Id},
		{Before: rows[1], Group: "B", OverrideGroup: "B", ChannelID: target.Id},
	}
	require.NoError(t, DB.Model(&rows[1]).Update("last_channel_id", target.Id+3).Error)
	require.ErrorIs(t, UpdateLockedRelaySessions(changes), errSessionChanged)
	var first RelaySession
	require.NoError(t, DB.First(&first, "id = ?", rows[0].ID).Error)
	require.Equal(t, rows[0].LastChannelID, first.LastChannelID)
	require.Empty(t, first.OverrideGroup)
	require.Equal(t, "A", first.LastGroup)
}

func TestRelaySessionListScopesBeforeSearchAndPagination(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&RelaySession{}))
	require.NoError(t, DB.Create(&User{Id: 17, Username: "owner", DisplayName: "Session Nickname"}).Error)
	now := time.Now().Unix()
	sessions := []RelaySession{
		{ID: "scope-owner", UserID: 17, SessionKey: "same", LastSeenAt: now},
		{ID: "scope-other", UserID: 18, SessionKey: "same", LastSeenAt: now},
		{ID: "scope-expired", UserID: 17, SessionKey: "same", LastSeenAt: now - RelaySessionIdleSeconds},
	}
	require.NoError(t, DB.Create(&sessions).Error)
	t.Cleanup(func() {
		DB.Where("id IN ?", []string{"scope-owner", "scope-other", "scope-expired"}).Delete(&RelaySession{})
	})
	items, total, err := GetActiveRelaySessions(17, "same", 0, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	require.Equal(t, 17, items[0].UserID)
	items, total, err = GetActiveRelaySessions(0, "same", 1, 1)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, items, 1)
	items, total, err = GetActiveRelaySessions(0, "Nickname", 0, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	require.Equal(t, "Session Nickname", items[0].DisplayName)
}
