package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestUserCacheProjectionAndExpiry(t *testing.T) {
	truncateTables(t)
	now := common.GetTimestamp()
	user := User{Username: "cache-user", Group: "vip", Status: common.UserStatusDisabled,
		QQId: "123", Email: "user@example.com", Setting: `{"language":"en"}`, ConcurrencyLimit: common.GetPointer(0),
		Quota: 20, DividendQuota: 12, NextQuotaExpiry: now + 3600,
		TemporaryLots: types.TemporaryLots{{Quota: 12, ExpiresAt: now + 3600, Description: "grant"}}}
	require.NoError(t, DB.Create(&user).Error)
	got, err := GetUserCache(user.Id)
	require.NoError(t, err)
	require.Equal(t, user.ToBaseUser(), got)

	user.TemporaryLots[0].ExpiresAt = now
	require.NoError(t, DB.Model(&user).UpdateColumns(map[string]any{
		"next_quota_expiry": now, "temporary_lots": user.TemporaryLots,
	}).Error)
	got, err = GetUserCache(user.Id)
	require.NoError(t, err)
	require.Equal(t, user.Quota, got.Quota)
	require.Zero(t, got.NextQuotaExpiry)
	require.NoError(t, DB.Delete(&user).Error)
	_, err = GetUserCache(user.Id)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestPartialCacheHashesAreMisses(t *testing.T) {
	s := setupRelayRedis(t, `{"user_default":1}`)
	s.HSet(getUserCacheKey(13), "Quota", "25")
	_, err := cacheGetUserBase(13)
	require.Error(t, err)
	s.HSet("usd:token:"+common.GenerateHMAC("test"), "RemainQuota", "5")
	_, err = cacheGetTokenByKey("test")
	require.Error(t, err)
}
