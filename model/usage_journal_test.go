package model

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMigrateDuplicateQuotaBuckets(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&QuotaData{}))
	row := QuotaData{UserID: 1, Username: "a", CreatedAt: 7200, Group: "g", ModelName: "m", Quota: 20, DividendQuota: 4, Count: 1, CacheWriteTokens: 3}
	require.NoError(t, db.Create(&[]QuotaData{row, row}).Error)
	for range 2 {
		require.NoError(t, migrateUsageJournal(db))
	}
	require.NoError(t, db.Clauses(usageUpsert(db)).Create(&row).Error)
	var rows []QuotaData
	require.NoError(t, db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.EqualValues(t, 60, rows[0].Quota)
	require.EqualValues(t, 12, rows[0].DividendQuota)
	require.Equal(t, 9, rows[0].CacheWriteTokens)
	require.Equal(t, 3, rows[0].Count)
}

func TestUsageJournalRollsBackAndSeparatesDimensions(t *testing.T) {
	truncateTables(t)
	recordQuotaData(QuotaData{UserID: 99, Username: "a", ModelName: "gpt-5-mini", Group: "vip", CreatedAt: 7200, Quota: 20, DividendQuota: 5})
	recordQuotaData(QuotaData{UserID: 99, Username: "a", ModelName: "gpt-5", Group: "mini-vip", CreatedAt: 7200, Quota: 40, DividendQuota: 10})
	var failTable string
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("test:quota_rollback", func(tx *gorm.DB) {
		if tx.Statement.Table == failTable {
			tx.AddError(errors.New("simulated flush failure"))
		}
	}))
	t.Cleanup(func() { DB.Callback().Create().Remove("test:quota_rollback") })
	for _, table := range []string{"quota_data", "usage_seconds"} {
		failTable = table
		require.Error(t, FlushUsage(t.Context()))
		var pending, hourly int64
		require.NoError(t, DB.Model(&UsageJournal{}).Count(&pending).Error)
		require.EqualValues(t, 2, pending)
		require.NoError(t, DB.Model(&QuotaData{}).Count(&hourly).Error)
		require.Zero(t, hourly)
	}
	failTable = ""
	for range 2 {
		require.NoError(t, FlushUsage(t.Context()))
	}
	rows, err := GetBillingGroupQuotas(7200, 10800)
	require.NoError(t, err)
	require.ElementsMatch(t, []BillingGroupQuota{{Group: "vip", Quota: 15}, {Group: "mini-vip", Quota: 30}}, rows)
	var seconds []usageSecond
	require.NoError(t, DB.Find(&seconds).Error)
	require.Len(t, seconds, 2)
	require.EqualValues(t, 45, seconds[0].Quota+seconds[1].Quota)
}

func TestUsageJournalIndependentOfLogs(t *testing.T) {
	truncateTables(t)
	logs, export := common.LogConsumeEnabled, common.DataExportEnabled
	common.LogConsumeEnabled, common.DataExportEnabled = false, false
	t.Cleanup(func() { common.LogConsumeEnabled, common.DataExportEnabled = logs, export })
	c, info := relayRequest(42, "g")
	require.Nil(t, BeginRequestLog(c, info, nil))
	for range 2 {
		RecordConsumeLog(c, 42, RecordConsumeLogParams{Group: "g", ModelName: "m", Quota: 20, DividendQuota: 8, PromptTokens: 12})
	}
	FinishRequestLog(c, info, nil)
	require.NoError(t, FlushUsage(t.Context()))
	rows, err := GetBillingGroupQuotas(0, time.Now().Unix()+1)
	require.NoError(t, err)
	require.Equal(t, []BillingGroupQuota{{Group: "g", Quota: 12}}, rows)
	var count int64
	require.NoError(t, DB.Model(&Log{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestUsageAppendFailureRetries(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("test:append_error", func(tx *gorm.DB) {
		if tx.Statement.Table == "usage_journals" {
			tx.AddError(errors.New("offline"))
		}
	}))
	recordQuotaData(QuotaData{UserID: 1, Group: "g", Quota: 11, CreatedAt: 3600})
	require.NoError(t, DB.Callback().Create().Remove("test:append_error"))
	require.NoError(t, FlushUsage(t.Context()))
	var row QuotaData
	require.NoError(t, DB.First(&row).Error)
	require.EqualValues(t, 11, row.Quota)
}

func TestChannelReloadKeepsLastSnapshot(t *testing.T) {
	truncateTables(t)
	old := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = old })
	require.NoError(t, DB.Create(&Channel{Id: 75, Group: "g", Models: "m", Status: common.ChannelStatusEnabled, Key: "test"}).Error)
	require.NoError(t, ReloadChannelCache(t.Context(), 0))
	before := GetChannelCacheStats()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.Error(t, ReloadChannelCache(ctx, 0))
	after := GetChannelCacheStats()
	require.Equal(t, before.Version, after.Version)
	require.Equal(t, before.Failures+1, after.Failures)
	row, err := GetRandomSatisfiedChannel("g", "m", 0)
	require.NoError(t, err)
	require.NotNil(t, row)
	require.Equal(t, 75, row.Id)
	require.NoError(t, DB.Delete(&Channel{}, 75).Error)
	require.NoError(t, ReloadChannelCache(t.Context(), 0))
	require.Zero(t, GetChannelCacheStats().Channels)
}
