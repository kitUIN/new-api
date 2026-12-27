package model

import (
	"context"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestUsageSQLDialects(t *testing.T) {
	pool, err := DB.DB()
	require.NoError(t, err)
	for _, dialect := range []gorm.Dialector{
		mysql.New(mysql.Config{Conn: pool, SkipInitializeWithVersion: true}),
		postgres.New(postgres.Config{Conn: pool}),
	} {
		t.Run(dialect.Name(), func(t *testing.T) {
			db, err := gorm.Open(dialect, &gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
			require.NoError(t, err)
			result := db.Clauses(usageUpsert(db)).Create(&[]QuotaData{{UserID: 1, Group: "g", Quota: 4, DividendQuota: 1, CreatedAt: 3600}})
			require.NoError(t, result.Error)
			sql := result.Statement.SQL.String()
			seconds := db.Clauses(usageSecondUpsert(db)).Create(&[]usageSecond{{UserID: 1, Group: "g", Quota: 3, CreatedAt: 3601}})
			require.NoError(t, seconds.Error)
			secondSQL := seconds.Statement.SQL.String()
			if dialect.Name() == "mysql" {
				require.Contains(t, sql, "ON DUPLICATE KEY UPDATE")
				require.Contains(t, sql, "VALUES(`dividend_quota`)")
				require.Contains(t, secondSQL, "ON DUPLICATE KEY UPDATE")
				require.Contains(t, secondSQL, "VALUES(`quota`)")
			} else {
				require.Contains(t, sql, `ON CONFLICT ("user_id","created_at","username","model_name","group")`)
				require.Contains(t, sql, `COALESCE("quota_data"."dividend_quota",0) + "excluded"."dividend_quota"`)
				require.Contains(t, secondSQL, `ON CONFLICT ("created_at","user_id","model_name","group")`)
				require.Contains(t, secondSQL, `COALESCE("usage_seconds"."quota",0) + "excluded"."quota"`)
			}
		})
	}
}

func TestDatabasePoolOverrides(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()
	t.Setenv("SQL_MAX_OPEN_CONNS", "17")
	t.Setenv("LOG_SQL_MAX_OPEN_CONNS", "3")
	require.NoError(t, configurePool(db, false))
	require.Equal(t, 17, sqlDB.Stats().MaxOpenConnections)
	require.NoError(t, configurePool(db, true))
	require.Equal(t, 3, sqlDB.Stats().MaxOpenConnections)
}

func TestBufferedCountersRetryButTokenQuotaIsImmediate(t *testing.T) {
	truncateTables(t)
	old := common.BatchUpdateEnabled
	common.BatchUpdateEnabled = true
	t.Cleanup(func() { common.BatchUpdateEnabled = old })
	require.NoError(t, DB.Create(&User{Id: 12, Username: "quota-counter"}).Error)
	require.NoError(t, DB.Create(&Token{Id: 12, UserId: 12, Key: "test-counter", RemainQuota: 50}).Error)
	require.NoError(t, DecreaseTokenQuota(12, "test-counter", 5))
	var token Token
	require.NoError(t, DB.First(&token, 12).Error)
	require.EqualValues(t, 45, token.RemainQuota)
	UpdateUserUsedQuotaAndRequestCount(12, 5)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.Error(t, FlushCounters(ctx))
	UpdateUserUsedQuotaAndRequestCount(12, 3)
	require.NoError(t, FlushCounters(t.Context()))
	var user User
	require.NoError(t, DB.First(&user, 12).Error)
	require.EqualValues(t, 8, user.UsedQuota)
	require.Equal(t, 2, user.RequestCount)
}
