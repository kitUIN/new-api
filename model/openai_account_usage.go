package model

import (
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func LimitOpenAIAccount(id int, until int64) error {
	if id <= 0 || DB == nil || until <= time.Now().Unix() {
		return nil
	}
	return DB.Model(&OpenAIAccount{}).Where("id = ? AND limited_until < ?", id, until).UpdateColumn("limited_until", until).Error
}

// Serialize header, event and usage-probe observations without taking the
// credential refresh lease or changing the retry timestamp.
func UpdateOpenAIUsage(id int, observe func(*OpenAIAccount) (*UpstreamWindowSnapshot, error)) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var a OpenAIAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "usage_json", "window_id", "window_end", "fetched_at", "limited_until").First(&a, "id = ?", id).Error; err != nil {
			return err
		}
		snapshot, err := observe(&a)
		if err != nil {
			return err
		}
		if snapshot != nil {
			if err = snapshot.save(tx); err != nil {
				return err
			}
		}
		return tx.Model(&a).UpdateColumns(map[string]any{"usage_json": a.UsageJSON, "window_id": a.WindowID, "window_end": a.WindowEnd, "fetched_at": a.FetchedAt, "limited_until": a.LimitedUntil}).Error
	})
}

func OpenAIWindowAccounts(ids []int64) ([]UpstreamUsageAccount, error) {
	var result []UpstreamUsageAccount
	slices.Sort(ids)
	for batch := range slices.Chunk(slices.Compact(ids), 500) {
		var rows []OpenAIAccount
		if err := DB.Select("id", "name", "email", "usage_json", "fetched_at").Where("id IN ?", batch).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, a := range rows {
			result = append(result, UpstreamUsageAccount{ID: a.ID, AccountID: int64(a.ID), Name: a.Name, Email: a.Email, UsageJSON: a.UsageJSON, FetchedAt: a.FetchedAt})
		}
	}
	return result, nil
}

func LocalOpenAIWindowID(id int) string {
	var a OpenAIAccount
	if DB == nil {
		return ""
	}
	err := DB.Select("window_id", "window_end").First(&a, "id = ?", id).Error
	if err != nil {
		common.SysError("读取 OpenAI 账号额度窗口失败")
		return ""
	}
	if a.WindowEnd <= time.Now().Unix() {
		return ""
	}
	return a.WindowID
}
