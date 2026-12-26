package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestLogMigrationLeavesExistingWindowIndexesAlone(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	// Replace a new installation's optional indexes with the legacy lookup.
	require.NoError(t, migrateLogTable(db))
	m := db.Migrator()
	indexes := []string{"idx_logs_window_activity", "idx_logs_window_totals", "idx_logs_five_hour_key"}
	for _, name := range indexes {
		require.True(t, m.HasIndex(&Log{}, name))
		require.NoError(t, m.DropIndex(&Log{}, name))
	}
	require.NoError(t, db.Exec("CREATE INDEX idx_logs_window_key ON logs(upstream_window_key)").Error)
	row := Log{Type: LogTypeConsume, Quota: 17, UpstreamWindow: &UpstreamWindow{WindowKey: "history"}}
	require.NoError(t, db.Create(&row).Error)

	// Upgrading a complete log schema must not need any write access, even
	// on a restart with just one optional index provisioned by an operator.
	for _, name := range indexes {
		require.NoError(t, db.Exec("PRAGMA query_only = ON").Error)
		require.NoError(t, migrateLogTable(db))
		require.NoError(t, db.Exec("PRAGMA query_only = OFF").Error)
		require.False(t, m.HasIndex(&Log{}, name))
		require.NoError(t, m.CreateIndex(&Log{}, name))
	}
	require.True(t, m.HasIndex(&Log{}, "idx_logs_window_key"))
	require.True(t, m.HasIndex(&Log{}, indexes[0]))
	var stored Log
	require.NoError(t, db.First(&stored, row.Id).Error)
	require.EqualValues(t, row.Quota, stored.Quota)
	require.Equal(t, row.UpstreamWindow, stored.UpstreamWindow)
}

func TestLogMigrationAddsMissingColumnsAndRequiredIndexes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	legacy := struct {
		Id    int
		Quota int
	}{Id: 1, Quota: 19}
	require.NoError(t, db.Table("logs").AutoMigrate(&legacy))
	require.NoError(t, db.Table("logs").Create(&legacy).Error)
	for range 2 {
		require.NoError(t, migrateLogTable(db))
	}
	m := db.Migrator()
	require.True(t, m.HasColumn(&Log{}, "upstream_window_key"))
	require.True(t, m.HasColumn(&Log{}, "upstream_five_hour_key"))
	require.True(t, m.HasColumn(&Log{}, "upstream_standard_cost"))
	require.True(t, m.HasColumn(&Log{}, "upstream_context_surcharge"))
	require.False(t, m.HasIndex(&Log{}, "idx_logs_five_hour_key"))
	require.True(t, m.HasColumn(&Log{}, "heartbeat_at"))
	require.True(t, m.HasIndex(&Log{}, "uidx_log_lifecycle"))
	require.True(t, m.HasIndex(&Log{}, "idx_logs_pending"))
	var stored Log
	require.NoError(t, db.First(&stored, legacy.Id).Error)
	require.EqualValues(t, legacy.Quota, stored.Quota.Float64())
}
