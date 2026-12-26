package model

import (
	"context"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/money"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// In batch mode the channel row is a periodically refreshed projection. Never
// lose a channel delta between a successful charge and a process restart.
type ChannelRuntime struct {
	ChannelID    int `gorm:"primaryKey;autoIncrement:false"`
	PendingQuota money.USD
}

func applyChannelDelta(tx *gorm.DB, id int, amount money.USD) error {
	if id <= 0 || amount == 0 {
		return nil
	}
	if !common.BatchUpdateEnabled {
		return tx.Model(&Channel{}).Where("id = ?", id).UpdateColumn("used_quota", gorm.Expr("used_quota + ?", amount)).Error
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "channel_id"}},
		DoUpdates: clause.Assignments(map[string]any{"pending_quota": gorm.Expr("channel_runtimes.pending_quota + ?", amount)}),
	}).Create(&ChannelRuntime{ChannelID: id, PendingQuota: amount}).Error
}

func flushChannelRuntime(ctx context.Context) error {
	db := DB.WithContext(ctx)
	var ids []int
	if err := db.Model(&ChannelRuntime{}).Order("channel_id").Pluck("channel_id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		err := db.Transaction(func(tx *gorm.DB) error {
			var row ChannelRuntime
			res := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("channel_id = ?", id).Find(&row)
			if res.Error != nil || res.RowsAffected == 0 {
				return res.Error
			}
			claim := tx.Where("channel_id = ? AND pending_quota = ?", id, row.PendingQuota).Delete(&ChannelRuntime{})
			if claim.Error != nil || claim.RowsAffected == 0 {
				return claim.Error
			}
			return tx.Model(&Channel{}).Where("id = ?", id).UpdateColumn("used_quota", gorm.Expr("used_quota + ?", row.PendingQuota)).Error
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func applyUsageCounters(tx *gorm.DB, userID, channelID int, amount money.USD, count int) error {
	if err := tx.Model(&User{}).Where("id = ?", userID).Updates(map[string]any{
		"used_quota":    gorm.Expr("used_quota + ?", amount),
		"request_count": gorm.Expr("request_count + ?", count),
	}).Error; err != nil {
		return err
	}
	return applyChannelDelta(tx, channelID, amount)
}
