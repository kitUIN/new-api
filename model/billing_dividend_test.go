package model

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDividendPreviewAndPayout(t *testing.T) {
	setupBillingCostTest(t)
	const cent = money.Dollar / 100
	oldLogs := LOG_DB
	LOG_DB = DB
	t.Cleanup(func() { LOG_DB = oldLogs })
	require.NoError(t, DB.AutoMigrate(&User{}, &QuotaData{}, &TopUp{}, &BillingDividend{}, &BillingAuditPreference{}, &Log{}))
	require.NoError(t, DB.Create(&[]User{
		{Id: 1, Username: "a", AffCode: "a", Quota: 20 * cent},
		{Id: 2, Username: "b", AffCode: "b"},
		{Id: 3, Username: "c", AffCode: "c"},
	}).Error)
	require.NoError(t, DB.Create(&[]QuotaData{
		{UserID: 1, Group: "A", Quota: 120 * cent, DividendQuota: 20 * cent, CreatedAt: 100},
		{UserID: 2, Group: "A", Quota: 101 * cent, CreatedAt: 199},
		{UserID: 1, Group: "B", Quota: 100 * cent, CreatedAt: 101},
		{UserID: 3, Group: "A", Quota: 10 * cent, CreatedAt: 105},
		{UserID: 2, Group: "A", Quota: 500 * cent, CreatedAt: 200},
	}).Error)
	const month = "2026-11"
	require.NoError(t, SaveBillingAuditExcludedGroups(month, []string{"B"}, 1))
	require.NoError(t, CreateBillingCost(month, "cost", "", 60, false, 1))
	filters := DividendFilters{ExcludedUsers: []int{3}}
	preview := func(id string) (*DividendPlan, error) { return MonthlyDividend(month, 100, 200, filters, id, 1) }
	p, err := preview("")
	require.NoError(t, err)
	require.Equal(t, "1.51", p.Profit.String())
	require.EqualValues(t, 201*cent, p.Eligible)
	require.Equal(t, []string{"B"}, p.ExcludedGroups)
	require.Equal(t, DividendUser{UserID: 1, Username: "a", Usage: 200 * cent, Eligible: 100 * cent, Dividend: 751243781}, p.Users[0])
	require.Equal(t, money.USD(758756219), p.Users[1].Dividend)
	require.Zero(t, p.Users[2].Dividend)
	none, err := MonthlyDividend(month, 100, 200, DividendFilters{ExcludedGroups: []string{"A", "B"}}, "", 1)
	require.NoError(t, err)
	require.Zero(t, none.Distributed)
	_, err = MonthlyDividend(month, 100, 200, none.DividendFilters, none.PreviewID, 1)
	require.ErrorIs(t, err, ErrNoDividend)
	require.NoError(t, CreateBillingCost(month, "additional cost", "", 1, false, 1))
	_, err = preview(p.PreviewID)
	require.ErrorIs(t, err, ErrDividendChanged)
	p, err = preview("")
	require.NoError(t, err)
	// Force a late write to fail after crediting both wallets.
	require.NoError(t, DB.Exec("CREATE TRIGGER reject_dividend BEFORE INSERT ON logs BEGIN SELECT RAISE(ABORT, 'test failure'); END").Error)
	_, err = preview(p.PreviewID)
	require.Error(t, err)
	require.NoError(t, DB.Exec("DROP TRIGGER reject_dividend").Error)
	checkBalance := func(id int, ordinary, dividend money.USD) {
		var user User
		require.NoError(t, DB.First(&user, id).Error)
		require.EqualValues(t, ordinary, user.Quota)
		require.EqualValues(t, dividend, user.DividendQuota)
	}
	checkBalance(1, 20*cent, 0)
	for range 2 {
		paid, err := preview(p.PreviewID)
		require.NoError(t, err)
		require.Positive(t, paid.PaidAt)
		require.Equal(t, p.PreviewID, paid.PreviewID)
	}
	checkBalance(1, 20*cent, 746268657)
	checkBalance(2, 0, 753731343)
	checkBalance(3, 0, 0)
	var logs []Log
	require.NoError(t, DB.Find(&logs).Error)
	require.Len(t, logs, 2)
	require.Equal(t, LogTypeTemporaryQuota, logs[0].Type)
	require.EqualValues(t, money.USD(746268657), logs[0].Quota)
	totals, err := GetBillingRechargeTotals(0, logs[0].CreatedAt+1)
	require.NoError(t, err)
	require.True(t, totals.Received.IsZero())
	groups, err := GetBillingGroupQuotas(100, 200)
	require.NoError(t, err)
	require.Equal(t, []BillingGroupQuota{{Group: "A", Quota: 211 * cent}, {Group: "B", Quota: 100 * cent}}, groups)
}

func TestDividendSeparateLogDBRecovery(t *testing.T) {
	setupBillingCostTest(t)
	logDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := logDB.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	old := LOG_DB
	LOG_DB = logDB
	t.Cleanup(func() { LOG_DB = old; _ = conn.Close() })
	require.NoError(t, DB.AutoMigrate(&User{}, &BillingDividend{}, &QuotaData{}, &BillingAuditPreference{}))
	require.NoError(t, DB.Create(&User{Id: 1, Username: "recipient"}).Error)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, Quota: 10, CreatedAt: 105}).Error)
	get := func(id string) (*DividendPlan, error) {
		return MonthlyDividend("2026-11", 100, 200, DividendFilters{}, id, 1)
	}
	p, err := get("")
	require.NoError(t, err)
	p, err = get(p.PreviewID) // Log database is unavailable at commit time.
	require.NoError(t, err)
	require.True(t, p.LogsPending)
	require.Positive(t, p.PaidAt)
	var batch BillingDividend
	require.NoError(t, DB.First(&batch).Error)
	require.True(t, batch.LogsPending)
	require.NoError(t, logDB.AutoMigrate(&Log{}, &DividendLogReceipt{}))
	p, err = get("")
	require.NoError(t, err)
	require.Positive(t, p.PaidAt)
	// Replay delivery after a simulated failure acknowledging the log commit.
	require.NoError(t, DB.Model(&batch).UpdateColumn("logs_pending", true).Error)
	_, err = get(p.PreviewID)
	require.NoError(t, err)
	var count int64
	require.NoError(t, logDB.Model(&Log{}).Where("type = ?", LogTypeTemporaryQuota).Count(&count).Error)
	require.EqualValues(t, 1, count)
	var u User
	require.NoError(t, DB.First(&u, 1).Error)
	require.EqualValues(t, 10, u.DividendQuota)
}
