package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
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

func TestRelaySessionLockRenewsAndSurvivesDisabledChannel(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&RelaySession{}, &Channel{}))
	one := Channel{Name: "one", Key: "one", Status: common.ChannelStatusEnabled}
	require.NoError(t, DB.Create(&one).Error)
	t.Cleanup(func() {
		DB.Delete(&one)
		DB.Where("id = ?", t.Name()).Delete(&RelaySession{})
	})
	now := time.Now().Unix()
	old := &RelaySession{ID: t.Name(), LastGroup: "A", OverrideGroup: "A", CreatedAt: now - 3*86400, LastSeenAt: now - 23*3600, LastChannelID: one.Id}
	require.NoError(t, TouchRelaySession(old))
	require.NoError(t, DeleteExpiredRelaySessions())
	require.NoError(t, TouchRelaySession(&RelaySession{ID: t.Name(), LastGroup: "B", CreatedAt: now, LastSeenAt: now}))
	// An older request that arrives late cannot shorten the renewed lock.
	require.NoError(t, TouchRelaySession(old))
	locked, err := GetRelaySessionForRouting(old.ID)
	require.NoError(t, err)
	require.Equal(t, one.Id, locked.LastChannelID)
	require.Equal(t, "A", locked.LastGroup)
	require.Equal(t, "A", locked.OverrideGroup)
	require.Equal(t, old.CreatedAt, locked.CreatedAt)
	require.Equal(t, now, locked.LastSeenAt)
	for _, status := range []int{common.ChannelStatusManuallyDisabled, common.ChannelStatusAutoDisabled} {
		require.NoError(t, DB.Model(&one).Update("status", status).Error)
		_, err = GetRelaySessionForRouting(old.ID)
		require.Error(t, err)
		stored, err := GetActiveRelaySession(old.ID)
		require.NoError(t, err)
		require.Equal(t, one.Id, stored.LastChannelID)
		require.Equal(t, "A", stored.OverrideGroup)
	}
	require.NoError(t, DB.Delete(&one).Error)
	_, err = GetRelaySessionForRouting(old.ID)
	require.Error(t, err)
}

func TestRelaySessionLockIdleBoundaryAndReclaim(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&RelaySession{}))
	now := time.Now().Unix()
	for _, idle := range []int64{86400 - 1, 86400, 86400 + 1} {
		old := RelaySession{ID: t.Name(), LastGroup: "A", OverrideGroup: "A", LastChannelID: 11, CreatedAt: now - 3*86400, LastSeenAt: now - idle}
		require.NoError(t, DB.Create(&old).Error)
		// Expiry must be atomic with the touch, without waiting for cleanup.
		require.NoError(t, TouchRelaySession(&RelaySession{ID: old.ID, LastGroup: "B", CreatedAt: now, LastSeenAt: now}))
		current, err := GetActiveRelaySession(old.ID)
		require.NoError(t, err)
		require.Equal(t, now, current.LastSeenAt)
		if idle < 86400 {
			require.Equal(t, 11, current.LastChannelID)
			require.Equal(t, "A", current.LastGroup)
			require.Equal(t, "A", current.OverrideGroup)
			require.Equal(t, old.CreatedAt, current.CreatedAt)
		} else {
			require.Zero(t, current.LastChannelID)
			require.Equal(t, "B", current.LastGroup)
			require.Empty(t, current.OverrideGroup)
			require.Equal(t, now, current.CreatedAt)
			stale := RelaySession{ID: old.ID, CreatedAt: old.CreatedAt}
			require.Error(t, stale.ClaimRoute("A", 11))
			other := *current
			require.NoError(t, current.ClaimRoute("B", 12))
			require.NoError(t, other.ClaimRoute("A", 11))
			require.Equal(t, 12, other.LastChannelID)
			require.Equal(t, "B", other.LastGroup)
		}
		require.NoError(t, DB.Delete(&old).Error)
	}
}

func TestRelaySessionWinningSelectorSurvivesLateUpdates(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&RelaySession{}))
	now := time.Now().Unix()
	s := RelaySession{ID: t.Name(), RequestedGroup: "primary", CreatedAt: now, LastSeenAt: now, GroupRevision: 3}
	require.NoError(t, TouchRelaySession(&s))
	t.Cleanup(func() { DB.Delete(&s) })
	other := s
	s.RequestedGroup = "pool"
	require.NoError(t, s.ClaimRoute("member", 11))
	require.NoError(t, other.ClaimRoute("primary", 12))
	require.Equal(t, "pool", other.RequestedGroup)
	require.Equal(t, 11, other.LastChannelID)

	// A concurrent admin rebind wins over a delayed legacy repair.
	require.NoError(t, DB.Model(&s).Update("last_channel_id", 13).Error)
	require.NoError(t, other.RememberFailoverGroup("another-pool"))
	stored, err := GetActiveRelaySession(s.ID)
	require.NoError(t, err)
	require.Equal(t, "pool", stored.RequestedGroup)
	require.Equal(t, 13, stored.LastChannelID)
}

func TestRelaySessionGroupEditWhileReroutingDisabledKeepsLiveLock(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&RelaySession{}))
	previous := setting.SessionRerouteOnTokenGroupChangeEnabled.Swap(false)
	t.Cleanup(func() { setting.SessionRerouteOnTokenGroupChangeEnabled.Store(previous) })
	now := time.Now().Unix()
	locked := RelaySession{
		ID: t.Name(), RequestedGroup: "A", LastGroup: "B", OverrideGroup: "B",
		LastChannelID: 11, CreatedAt: now - 90000, LastSeenAt: now - 23*3600,
	}
	require.NoError(t, DB.Create(&locked).Error)
	t.Cleanup(func() { DB.Delete(&locked) })
	// The key was edited while enabled, but the switch was turned off
	// before the next request. The existing WebSocket can still renew it.
	next := RelaySession{
		ID: locked.ID, RequestedGroup: "C", LastGroup: "C", CreatedAt: now, LastSeenAt: now,
		GroupRevision: 1, RerouteSessions: true,
	}
	require.NoError(t, TouchRelaySession(&next))
	require.NoError(t, locked.RefreshActivity(now+1))
	stored, err := GetActiveRelaySession(locked.ID)
	require.NoError(t, err)
	require.Equal(t, now+1, stored.LastSeenAt)
	require.Equal(t, locked.CreatedAt, stored.CreatedAt)
	require.Equal(t, "A", stored.RequestedGroup)
	require.Equal(t, "B", stored.LastGroup)
	require.Equal(t, "B", stored.OverrideGroup)
	require.Equal(t, 11, stored.LastChannelID)
	require.Zero(t, stored.GroupRevision)
	require.Equal(t, 1, stored.SeenGroupRevision)

	// Re-enabling the option cannot replay an edit already evaluated while
	// disabled. Late requests must not roll back the observed revision.
	setting.SessionRerouteOnTokenGroupChangeEnabled.Store(true)
	locked.LastSeenAt = now + 60
	require.NoError(t, TouchRelaySession(&locked))
	next.LastSeenAt = now + 2
	require.NoError(t, TouchRelaySession(&next))
	stored, err = GetActiveRelaySession(locked.ID)
	require.NoError(t, err)
	require.Equal(t, now+2, stored.LastSeenAt)
	require.Equal(t, 11, stored.LastChannelID)
	require.Equal(t, "B", stored.OverrideGroup)

	next.GroupRevision++
	require.NoError(t, TouchRelaySession(&next))
	stored, err = GetActiveRelaySession(locked.ID)
	require.NoError(t, err)
	require.Zero(t, stored.LastChannelID)
	require.Empty(t, stored.OverrideGroup)
	require.Equal(t, 2, stored.GroupRevision)
	require.Equal(t, 2, stored.SeenGroupRevision)
}

func TestRelaySessionGroupEditRejectsLateClaimsAndActivity(t *testing.T) {
	previous := setting.SessionRerouteOnTokenGroupChangeEnabled.Swap(true)
	t.Cleanup(func() { setting.SessionRerouteOnTokenGroupChangeEnabled.Store(previous) })
	require.NoError(t, DB.AutoMigrate(&RelaySession{}))
	now := time.Now().Unix()
	old := RelaySession{ID: t.Name(), RequestedGroup: "A", LastGroup: "A", CreatedAt: now, LastSeenAt: now}
	require.NoError(t, TouchRelaySession(&old))
	t.Cleanup(func() { DB.Delete(&old) })
	pending := old
	require.NoError(t, old.ClaimRoute("A", 11))

	// All requests start in the same second, including a switch back to A.
	for i, group := range []string{"B", "A"} {
		next := RelaySession{ID: old.ID, GroupRevision: i + 1, RerouteSessions: true, RequestedGroup: group, LastGroup: group, CreatedAt: now, LastSeenAt: now}
		require.NoError(t, TouchRelaySession(&next))
		require.Error(t, pending.ClaimRoute("A", 11))
		other := next
		require.NoError(t, next.ClaimRoute(group, 22))
		require.NoError(t, other.ClaimRoute(group, 33))
		require.Equal(t, 22, other.LastChannelID)
		require.Error(t, pending.ClaimRoute("A", 11))
		require.NoError(t, old.RefreshActivity(now+60))
		pending.LastSeenAt = now + 120
		require.NoError(t, TouchRelaySession(&pending))
		stored, err := GetActiveRelaySession(old.ID)
		require.NoError(t, err)
		require.Equal(t, i+1, stored.GroupRevision)
		require.Equal(t, now, stored.LastSeenAt)
		require.Equal(t, group, stored.RequestedGroup)
		require.Equal(t, group, stored.LastGroup)
		require.Equal(t, 22, stored.LastChannelID)
	}
}

func TestTokenGroupRevisionTracksConfiguredGroups(t *testing.T) {
	setupRelayRedis(t, `{"user_default":1}`)
	token := Token{UserId: 1, Key: "edit-test", Group: "A"}
	require.NoError(t, token.Insert())
	stale := token
	token.Name = "renamed"
	token.RemainQuota = 123
	require.NoError(t, token.Update())
	require.Zero(t, token.GroupRevision)
	token.ModelGroupCombinationEnabled = true
	token.ModelGroupCombinationGroups = `["A","B"]`
	require.NoError(t, token.Update())
	require.Equal(t, 1, token.GroupRevision)
	require.False(t, token.RerouteSessions)
	previous := setting.SessionRerouteOnTokenGroupChangeEnabled.Swap(true)
	t.Cleanup(func() { setting.SessionRerouteOnTokenGroupChangeEnabled.Store(previous) })
	token.ModelGroupCombinationGroups = `["A","C"]`
	require.NoError(t, token.Update())
	require.Equal(t, 2, token.GroupRevision)
	require.True(t, token.RerouteSessions)
	require.Error(t, stale.Update())
	updated, err := UpdateTokenGroupByIds(token.Id, token.UserId, "A")
	require.NoError(t, err)
	require.Equal(t, 3, updated.GroupRevision)
	updated, err = UpdateTokenGroupByIds(token.Id, token.UserId, "A")
	require.NoError(t, err)
	require.Equal(t, 3, updated.GroupRevision)
	require.NoError(t, cacheSetToken(stale))
	cached, err := cacheGetTokenByKey(token.Key)
	require.NoError(t, err)
	require.Equal(t, updated.GroupRevision, cached.GroupRevision)
	require.True(t, cached.RerouteSessions)
}

func TestRelaySessionChannelBatchRollsBackOnConcurrentChange(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&RelaySession{}, &Channel{}))
	target := Channel{Name: "target", Key: "test", Status: common.ChannelStatusEnabled}
	require.NoError(t, DB.Create(&target).Error)
	now := time.Now().Unix()
	rows := []RelaySession{
		{ID: t.Name() + "a", LastSeenAt: now, LastGroup: "A", LastChannelID: target.Id + 1, ModelName: "m"},
		{ID: t.Name() + "b", LastSeenAt: now, LastGroup: "A", LastChannelID: target.Id + 2, ModelName: "m"},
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
	require.NoError(t, DB.Model(&rows[1]).Update("last_seen_at", now-86400).Error)
	require.ErrorIs(t, UpdateLockedRelaySessions(changes), errSessionChanged)
	require.NoError(t, DB.Model(&rows[1]).Updates(map[string]any{"last_seen_at": now, "created_at": now + 1}).Error)
	require.ErrorIs(t, UpdateLockedRelaySessions(changes), errSessionChanged)
	require.NoError(t, DB.Model(&rows[1]).Updates(map[string]any{"created_at": changes[1].Before.CreatedAt, "last_channel_id": target.Id + 3}).Error)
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
		{ID: "scope-locked", UserID: 17, SessionKey: "same", LastSeenAt: now - 7200, LastChannelID: 11},
		{ID: "scope-stale", UserID: 17, SessionKey: "same", LastSeenAt: now - 86400, LastChannelID: 11},
	}
	require.NoError(t, DB.Create(&sessions).Error)
	t.Cleanup(func() {
		DB.Delete(&sessions)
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
	items, total, err = ListRelaySessions(0, "Nickname", 0, 20, RelaySessionFilter{IncludeLocked: true})
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Equal(t, "scope-locked", items[1].ID)
	require.NoError(t, DeleteExpiredRelaySessions())
	var remaining []string
	require.NoError(t, DB.Model(&RelaySession{}).Where("session_key = ?", "same").Pluck("id", &remaining).Error)
	require.ElementsMatch(t, []string{"scope-owner", "scope-other", "scope-locked"}, remaining)
}
