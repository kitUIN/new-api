package model

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// One scheduler entry per enabled detector, independent of normal channel
// writes and copies. The compatibility snapshot and claim guard live on the
// channel so manual and automatic checks still contend for the same lease.
type ChannelDetectorState struct {
	ChannelID int    `gorm:"primaryKey;autoIncrement:false"`
	Kind      string `gorm:"primaryKey;size:16;index:idx_detector_due,priority:1"`
	NextRunAt int64  `gorm:"index:idx_detector_due,priority:2"`
}

func (cols checkColumns) updateDue(tx *gorm.DB, id int, next int64) error {
	row := ChannelDetectorState{ChannelID: id, Kind: strings.TrimSuffix(string(cols), "_"), NextRunAt: next}
	if next == 0 {
		return tx.Delete(&row).Error
	}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "channel_id"}, {Name: "kind"}}, DoUpdates: clause.AssignmentColumns([]string{"next_run_at"})}).Create(&row).Error
}
func (cols checkColumns) dueIDs(now int64) ([]int, error) {
	var ids []int
	err := DB.Table("channel_detector_states AS d").Joins("JOIN channels AS c ON c.id=d.channel_id").
		Where("d.kind = ? AND d.next_run_at <= ?", strings.TrimSuffix(string(cols), "_"), now).
		Where("c.status = ? AND c."+string(cols)+"running_until <= ?", common.ChannelStatusEnabled, now).
		Order("d.next_run_at, d.channel_id").Pluck("d.channel_id", &ids).Error
	return ids, err
}
func backfillDetectors(_ int) error {
	for _, cols := range []checkColumns{fingerprintColumns, degradationColumns} {
		field := string(cols) + "next_run_at"
		var last int
		for {
			var rows []struct {
				ID  int
				Due int64
			}
			err := DB.Transaction(func(tx *gorm.DB) error {
				if err := tx.Model(&Channel{}).Clauses(clause.Locking{Strength: "UPDATE"}).Select("id,"+field+" AS due").Where("id > ? AND "+field+" > 0", last).Order("id").Limit(100).Find(&rows).Error; err != nil {
					return err
				}
				for _, row := range rows {
					if err := cols.updateDue(tx, row.ID, row.Due); err != nil {
						return err
					}
					last = row.ID
				}
				return nil
			})
			if err != nil {
				return err
			}
			if len(rows) < 100 {
				break
			}
		}
	}
	return nil
}
