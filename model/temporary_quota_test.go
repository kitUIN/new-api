package model

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupTemporaryQuota(t *testing.T) {
	t.Helper()
	setupBillingCostTest(t)
	oldLogs, oldGift := LOG_DB, common.QuotaForNewUser
	LOG_DB, common.QuotaForNewUser = DB, 0
	t.Cleanup(func() { LOG_DB, common.QuotaForNewUser = oldLogs, oldGift })
	require.NoError(t, DB.AutoMigrate(&User{}, &QuotaData{}, &Log{}, &TemporaryDistribution{}, &TemporaryQuotaOutbox{}))
	require.NoError(t, DB.Create(&User{Id: 1, Username: "one", Quota: 25, DividendQuota: 10, AffCode: "one"}).Error)
}

func TestTemporaryQuotaChargeAndRefund(t *testing.T) {
	setupTemporaryQuota(t)
	require.NoError(t, GrantTemporaryQuota(1, 70, "later", 7, 2))
	require.NoError(t, GrantTemporaryQuota(1, 30, "first", 1, 2))
	var lots types.TemporaryLots
	change, err := AdjustWalletCharge(1, 120, 0, 0, &lots)
	require.NoError(t, err)
	require.Equal(t, money.USD(110), change)
	require.Len(t, lots, 2)
	require.Equal(t, "first", lots[0].Description)
	later := lots[1].ExpiresAt
	change, err = AdjustWalletCharge(1, -75, 120, 110, &lots)
	require.NoError(t, err)
	require.Equal(t, money.USD(-65), change)
	u, err := GetUserById(1, false)
	require.NoError(t, err)
	require.EqualValues(t, 25, u.Quota)
	require.EqualValues(t, 65, u.DividendQuota)
	require.Equal(t, types.TemporaryLots{{Quota: 55, Description: "later", ExpiresAt: later}}, u.TemporaryLots)
	require.Equal(t, later, u.NextQuotaExpiry)
	lots[0].ExpiresAt = common.GetTimestamp()
	change, err = AdjustWalletCharge(1, -45, 45, 45, &lots)
	require.NoError(t, err)
	require.Equal(t, money.USD(-45), change)
	require.Empty(t, lots)
	quota, err := GetUserQuota(1, true)
	require.NoError(t, err)
	require.Equal(t, money.USD(105), quota)
	var log Log
	require.NoError(t, DB.Where("quota = ?", money.USD(-30)).First(&log).Error)
	require.Contains(t, log.Content, "first")
	require.Contains(t, log.Content, "过期")
}

func TestTemporaryQuotaExpiration(t *testing.T) {
	for _, trigger := range []string{"worker", "read", "debit"} {
		t.Run(trigger, func(t *testing.T) {
			setupTemporaryQuota(t)
			now := common.GetTimestamp()
			require.NoError(t, DB.Model(&User{}).Where("id = 1").UpdateColumns(map[string]any{
				"temporary_lots": types.TemporaryLots{{Quota: 9, Description: "expired", ExpiresAt: now}}, "next_quota_expiry": now,
			}).Error)
			want := 26
			switch trigger {
			case "worker":
				require.NoError(t, expireTemporaryQuotas())
			case "debit":
				charged, err := AdjustWalletCharge(1, 5, 0, 0, nil)
				require.NoError(t, err)
				require.Equal(t, money.USD(1), charged)
				want -= 5
			}
			quota, err := GetUserQuota(1, true)
			require.NoError(t, err)
			require.Equal(t, money.USD(want), quota)
			require.NoError(t, expireTemporaryQuotas())
			var logs []Log
			require.NoError(t, DB.Find(&logs).Error)
			require.Len(t, logs, 1)
			require.EqualValues(t, -9, logs[0].Quota)
			require.Equal(t, LogTypeTemporaryQuota, logs[0].Type)
		})
	}
}

func TestTemporaryQuotaSignup(t *testing.T) {
	setupTemporaryQuota(t)
	common.QuotaForNewUser = 800
	for _, name := range []string{"normal", "oauth"} {
		user := User{Username: name}
		start := common.GetTimestamp()
		if name == "normal" {
			require.NoError(t, user.Insert(0))
		} else {
			require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return user.InsertWithTx(tx, 0) }))
			user.FinalizeCreation(0)
		}
		got, err := GetUserById(user.Id, false)
		require.NoError(t, err)
		require.Zero(t, got.Quota)
		require.EqualValues(t, 800, got.DividendQuota)
		require.Len(t, got.TemporaryLots, 1)
		require.GreaterOrEqual(t, got.NextQuotaExpiry, start+7*86400)
		require.LessOrEqual(t, got.NextQuotaExpiry, common.GetTimestamp()+7*86400)
		var logs []Log
		require.NoError(t, DB.Where("user_id = ?", user.Id).Find(&logs).Error)
		require.Len(t, logs, 1)
		require.Equal(t, LogTypeTemporaryQuota, logs[0].Type)
	}
}

func TestTemporaryQuotaInvitedSignup(t *testing.T) {
	setupTemporaryQuota(t)
	old := common.QuotaForInvitee
	t.Cleanup(func() { common.QuotaForInvitee = old })
	common.QuotaForNewUser, common.QuotaForInvitee = 80, 20
	user := User{Username: "invited"}
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return user.InsertWithTx(tx, 1) }))
	u, err := GetUserById(user.Id, false)
	require.NoError(t, err)
	require.Zero(t, u.Quota)
	require.EqualValues(t, 100, u.DividendQuota)
	require.Len(t, u.TemporaryLots, 2)
	require.Equal(t, u.TemporaryLots[0].ExpiresAt, u.TemporaryLots[1].ExpiresAt)
}

func TestTemporaryQuotaDistribution(t *testing.T) {
	setupTemporaryQuota(t)
	require.NoError(t, DB.Create(&User{Id: 2, Username: "two", AffCode: "two"}).Error)
	require.NoError(t, DB.Create(&[]QuotaData{
		{UserID: 1, Quota: 100, CreatedAt: 99}, {UserID: 1, Quota: 60, DividendQuota: 10, CreatedAt: 100, ModelName: "a"},
		{UserID: 1, Quota: 100, CreatedAt: 101, ModelName: "b"}, {UserID: 2, Quota: 100, CreatedAt: 199, ModelName: "a"},
		{UserID: 2, Quota: 300, CreatedAt: 180, Group: "excluded", ModelName: "a"}, {UserID: 2, Quota: 400, CreatedAt: 200},
	}).Error)
	f := DividendFilters{AmountUSD: "3", Description: "early access", ValidDays: 4, RequestKey: "test-distribution-01", ExcludedGroups: []string{"excluded"}, ExcludedModels: []string{"b"}}
	_, err := DistributeTemporaryQuota("", 0, 0, f, "", 3)
	require.Error(t, err)
	p, err := DistributeTemporaryQuota("", 100, 200, f, "", 3)
	require.NoError(t, err)
	require.EqualValues(t, int64(150), p.Eligible)
	require.Equal(t, money.Dollar, p.Users[0].Dividend)
	require.Equal(t, 2*money.Dollar, p.Users[1].Dividend)
	require.Equal(t, []string{"a", "b"}, p.Models)
	f.ValidDays++
	_, err = DistributeTemporaryQuota("", 100, 200, f, p.PreviewID, 3)
	require.ErrorIs(t, err, ErrDividendChanged)
	f.ValidDays--
	for range 2 {
		paid, err := DistributeTemporaryQuota("", 100, 200, f, p.PreviewID, 3)
		require.NoError(t, err)
		require.Positive(t, paid.PaidAt)
		user, err := GetUserById(1, false)
		require.NoError(t, err)
		require.EqualValues(t, money.Dollar+10, user.DividendQuota)
		require.Equal(t, paid.PaidAt+4*86400, user.NextQuotaExpiry)
	}
	var logs []Log
	require.NoError(t, DB.Find(&logs).Error)
	require.Len(t, logs, 2)
	require.Contains(t, logs[0].Content, f.Description)
}

func TestTemporaryQuotaLogRetry(t *testing.T) {
	setupTemporaryQuota(t)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	LOG_DB = db
	require.NoError(t, GrantTemporaryQuota(1, 42, "test", 0, 3))
	require.Error(t, deliverTemporaryQuotaLogs())
	var pending TemporaryQuotaOutbox
	require.NoError(t, DB.First(&pending).Error)
	require.NoError(t, LOG_DB.AutoMigrate(&Log{}))
	require.NoError(t, deliverTemporaryQuotaLogs())
	require.NoError(t, DB.Create(&pending).Error)
	require.NoError(t, deliverTemporaryQuotaLogs())
	var logs []Log
	require.NoError(t, LOG_DB.Find(&logs).Error)
	require.Len(t, logs, 1)
	require.EqualValues(t, 42, logs[0].Quota)
}
