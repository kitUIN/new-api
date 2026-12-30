package model

import (
	"context"
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestUserLastUsedRefresh(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Omit("AffCode").Create(&[]User{
		{Id: 1, Username: "active", AccessedTime: 9999, LastUsedAt: 9999},
		{Id: 2, Username: "legacy"},
		{Id: 3, Username: "idle", AccessedTime: 9999},
	}).Error)
	// Use two nonzero hours. GORM fills a zero CreatedAt with the current time.
	require.NoError(t, DB.Create(&QuotaData{UserID: 2, Count: 1, CreatedAt: 7200}).Error)
	recordQuotaData(QuotaData{UserID: 2, CreatedAt: 7100})
	for _, at := range []int64{7201, 7489, 7321} {
		recordQuotaData(QuotaData{UserID: 1, CreatedAt: at})
	}
	// A quota correction has no associated new request.
	require.NoError(t, appendUsage(DB, QuotaData{UserID: 3, CreatedAt: 8100, Quota: -1}))
	require.NoError(t, FlushUsage(t.Context()))
	read := func(id int) User {
		t.Helper()
		var user User
		require.NoError(t, DB.First(&user, id).Error)
		return user
	}
	require.Zero(t, read(1).LastUsedAt)
	require.NoError(t, refreshUserLastUsed(t.Context()))
	require.EqualValues(t, 7489, read(1).LastUsedAt)
	require.EqualValues(t, 9999, read(1).AccessedTime)
	require.EqualValues(t, 7200, read(2).LastUsedAt)
	require.Zero(t, read(3).LastUsedAt)

	recordQuotaData(QuotaData{UserID: 1, CreatedAt: 7202})
	recordQuotaData(QuotaData{UserID: 2, CreatedAt: 7211})
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, refreshUserLastUsed(cancelled), context.Canceled)
	require.NoError(t, refreshUserLastUsed(t.Context()))
	require.EqualValues(t, 7489, read(1).LastUsedAt)
	require.EqualValues(t, 7211, read(2).LastUsedAt)
}

func TestUserLastUsedRefreshAcrossBatches(t *testing.T) {
	truncateTables(t)
	users := make([]User, 251)
	seconds := make([]usageSecond, len(users))
	for i := range users {
		users[i] = User{Id: i + 1, Username: fmt.Sprintf("user-%d", i)}
		seconds[i] = usageSecond{UserID: i + 1, CreatedAt: int64(9000 + i), Count: 1}
	}
	require.NoError(t, DB.Omit("AffCode").CreateInBatches(users, 20).Error)
	require.NoError(t, DB.CreateInBatches(seconds, 100).Error)
	require.NoError(t, refreshUserLastUsed(t.Context()))
	var count int64
	require.NoError(t, DB.Model(&User{}).Where("last_used_at = id + 8999").Count(&count).Error)
	require.EqualValues(t, len(users), count)
}

func TestUserListSortBeforePagination(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Omit("AffCode").Create(&[]User{
		{Id: 1, Username: "active-1", Group: "vip", Password: "hidden", Role: 10},
		{Id: 2, Username: "active-2", Group: "vip", Role: 10},
		{Id: 3, Username: "active-3", Group: "vip", Role: 10, Status: 2},
		{Id: 4, Username: "active-4", Group: "basic"},
		{Id: 5, Username: "idle", Group: "vip"},
	}).Error)
	for id, at := range map[int]int64{1: 8200, 2: 7400, 3: 8200, 4: 8100} {
		recordQuotaData(QuotaData{UserID: id, CreatedAt: at})
	}
	require.NoError(t, refreshUserLastUsed(t.Context()))
	check := func(opts UserListOptions, page, total int, want ...int) {
		t.Helper()
		users, n, err := ListUsers(&common.PageInfo{Page: page, PageSize: 2}, opts)
		require.NoError(t, err)
		require.EqualValues(t, total, n)
		var ids []int
		for _, user := range users {
			require.Empty(t, user.Password)
			ids = append(ids, user.Id)
		}
		require.Equal(t, want, ids)
	}
	check(UserListOptions{}, 1, 5, 3, 1)
	check(UserListOptions{SortBy: "last_used_at"}, 2, 5, 4, 2)
	check(UserListOptions{SortBy: "last_used_at", SortOrder: "asc"}, 1, 5, 2, 4)
	check(UserListOptions{SortBy: "last_used_at", SortOrder: "asc"}, 3, 5, 5)
	check(UserListOptions{Keyword: "active", Group: "vip", Role: 10, Status: 1}, 1, 2, 1, 2)
	check(UserListOptions{Keyword: "1"}, 1, 1, 1)
	check(UserListOptions{SortBy: "group", SortOrder: "asc"}, 1, 5, 4, 5)
	check(UserListOptions{SortBy: "id", SortOrder: "asc"}, 1, 5, 1, 2)
	check(UserListOptions{SortBy: "id ASC, id", SortOrder: "asc"}, 1, 5, 3, 1)
}
