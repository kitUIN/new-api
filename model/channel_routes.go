package model

import (
	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"strings"
)

// Separate memberships preserve groups with no models and models on unassigned
// channels. The CSV fields remain compatible with existing readers and exports.
type ChannelGroup struct {
	ChannelID int    `gorm:"primaryKey;autoIncrement:false"`
	GroupName string `gorm:"size:64;primaryKey;index"`
	Priority  *int64
	Weight    *uint
}
type ChannelModel struct {
	ChannelID int    `gorm:"primaryKey;autoIncrement:false"`
	Model     string `gorm:"size:255;primaryKey;index"`
}

func deleteChannelStatuses(status []int64) (int64, error) {
	var ids []int
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&Channel{}).Clauses(clause.Locking{Strength: "UPDATE"}).Where("status IN ?", status).Order("id").Pluck("id", &ids).Error; err != nil {
			return err
		}
		return deleteChannels(tx, ids)
	})
	if err != nil {
		return 0, err
	}
	return int64(len(ids)), nil
}

func removeChannelRelations(tx *gorm.DB, ids []int) error {
	for _, row := range []any{&ChannelGroup{}, &ChannelModel{}} {
		if err := tx.Where("channel_id IN ?", ids).Delete(row).Error; err != nil {
			return err
		}
	}
	return nil
}

func (ch *Channel) replaceMemberships(tx *gorm.DB) error {
	if err := removeChannelRelations(tx, []int{ch.Id}); err != nil {
		return err
	}
	groups := make([]ChannelGroup, 0)
	models := make([]ChannelModel, 0)
	for _, name := range ch.GetGroups() {
		if name == "" {
			continue
		}
		o := ch.GroupOverrides[name]
		groups = append(groups, ChannelGroup{ch.Id, name, o.Priority, o.Weight})
	}
	for _, name := range strings.Split(ch.Models, ",") {
		if name != "" {
			models = append(models, ChannelModel{ch.Id, name})
		}
	}
	if len(groups) > 0 {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(groups, 100).Error; err != nil {
			return err
		}
	}
	if len(models) > 0 {
		return tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(models, 100).Error
	}
	return nil
}

func routeRows(tx *gorm.DB) *gorm.DB {
	return tx.Model(&Channel{}).Select("id", "Group", "group_overrides", "models", "priority", "weight", "status", "tag").Order("id").Clauses(clause.Locking{Strength: "UPDATE"})
}

func updateChannelSet(filter func(*gorm.DB) *gorm.DB, patch any) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var ids []int
		if err := filter(tx.Model(&Channel{})).Order("id").Clauses(clause.Locking{Strength: "UPDATE"}).Pluck("id", &ids).Error; err != nil {
			return err
		}
		for batch := range slices.Chunk(ids, 200) {
			if err := tx.Model(&Channel{}).Where("id IN ?", batch).Updates(patch).Error; err != nil {
				return err
			}
			var rows []Channel
			if err := routeRows(tx).Where("id IN ?", batch).Find(&rows).Error; err != nil {
				return err
			}
			for i := range rows {
				if err := rows[i].UpdateAbilities(tx); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func UpdateChannelModels(id int, settings string, models *string) error {
	patch := map[string]any{"settings": settings}
	if models == nil {
		return DB.Model(&Channel{}).Where("id = ?", id).Updates(patch).Error
	}
	patch["models"] = *models
	return updateChannelSet(func(tx *gorm.DB) *gorm.DB { return tx.Where("id = ?", id) }, patch)
}

func updateByTag(tag string, patch any) error {
	return updateChannelSet(func(tx *gorm.DB) *gorm.DB { return tx.Where("tag = ?", tag) }, patch)
}

func setChannelStatus(id int, key string, status int, reason string) (bool, error) {
	changed := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		var ch Channel
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ch, id).Error; err != nil {
			return err
		}
		patch := map[string]any{}
		if ch.ChannelInfo.IsMultiKey {
			handlerMultiKeyUpdate(&ch, key, status, reason)
			patch["channel_info"] = ch.ChannelInfo
		} else {
			if ch.Status == status {
				return nil
			}
			info := ch.GetOtherInfo()
			info["status_reason"] = reason
			info["status_time"] = common.GetTimestamp()
			ch.SetOtherInfo(info)
			ch.Status = status
		}
		patch["other_info"] = ch.OtherInfo
		patch["status"] = ch.Status
		if err := tx.Model(&Channel{}).Where("id = ?", id).Updates(patch).Error; err != nil {
			return err
		}
		changed = true
		return tx.Model(&Ability{}).Where("channel_id = ?", id).Update("enabled", ch.Status == common.ChannelStatusEnabled).Error
	})
	return changed && err == nil, err
}
