package model

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"time"
)

// Table discovery and additive DDL still run at boot. These markers are for
// resumable data migrations on the master, never for inferring a DB dialect.
type SchemaMigration struct {
	Version    string `gorm:"primaryKey;size:64"`
	Checksum   string `gorm:"size:64"`
	StartedAt  int64
	FinishedAt int64
	Status     string `gorm:"size:16"`
	Cursor     int
}

func (SchemaMigration) TableName() string { return "gateway_schema_migrations" }

func runMigration(db *gorm.DB, version, description string, run func(int) error) error {
	checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(description)))
	var row SchemaMigration
	err := db.Where("version = ?", version).Take(&row).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		row = SchemaMigration{Version: version, Checksum: checksum, StartedAt: time.Now().Unix(), Status: "running"}
		if err = db.Create(&row).Error; err != nil {
			return err
		}
	case err != nil:
		return err
	case row.Checksum != checksum:
		return fmt.Errorf("migration %s changed, add a new version", version)
	case row.Status == "done":
		return nil
	}
	if err := run(row.Cursor); err != nil {
		return errors.Join(err, db.Model(&row).Update("status", "failed").Error)
	}
	return db.Model(&row).Updates(map[string]any{"status": "done", "finished_at": time.Now().Unix()}).Error
}

const membershipVersion = "003_channel_memberships"

func backfillMemberships(cursor int) error {
	for {
		var rows []Channel
		err := DB.Transaction(func(tx *gorm.DB) error {
			if err := routeRows(tx).Where("id > ?", cursor).Limit(50).Find(&rows).Error; err != nil {
				return err
			}
			for i := range rows {
				if err := rows[i].replaceMemberships(tx); err != nil {
					return err
				}
				cursor = rows[i].Id
			}
			if len(rows) == 0 {
				return nil
			}
			return tx.Model(&SchemaMigration{}).Where("version = ?", membershipVersion).Update("cursor", cursor).Error
		})
		if err != nil || len(rows) < 50 {
			return err
		}
	}
}

// Recognize an existing, immediate single-column constraint on PostgreSQL.
// Otherwise restart would recreate the index removed by the maintenance script.
func hasLifecycleConstraint(db *gorm.DB) (bool, error) {
	if db.Dialector.Name() != "postgres" {
		return false, nil
	}
	var present bool
	err := db.Raw(`SELECT EXISTS (
 SELECT 1 FROM pg_constraint c JOIN pg_attribute a ON a.attrelid=c.conrelid
 WHERE c.conrelid='logs'::regclass AND c.contype='u' AND NOT c.condeferrable
 AND c.convalidated AND c.conkey=ARRAY[a.attnum] AND a.attname='lifecycle_id')`).Scan(&present).Error
	return present, err
}
