package model

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Thresholds are used percentages. Zero disables that window. Version is
// independent of credential rotation and ordinary usage observations.
type OpenAIReset struct {
	Version      int64               `json:"version" gorm:"not null;default:0"`
	FiveHour     float64             `json:"five_hour" gorm:"not null;default:0"`
	SevenDay     float64             `json:"seven_day" gorm:"not null;default:0"`
	ScheduledAt  int64               `json:"scheduled_at" gorm:"not null;default:0;index"`
	BusyUntil    int64               `json:"busy_until" gorm:"not null;default:0"`
	AutoHold     bool                `json:"auto_hold" gorm:"not null;default:false"`
	Source       string              `json:"source" gorm:"size:16"`
	Result       string              `json:"result" gorm:"size:32"`
	LastAt       int64               `json:"last_at" gorm:"not null;default:0"`
	Windows      int                 `json:"windows" gorm:"not null;default:0"`
	SnapshotJSON string              `json:"-" gorm:"type:text"`
	Snapshot     *OpenAICardSnapshot `json:"snapshot,omitempty" gorm:"-"`
}

type OpenAICardSnapshot struct {
	Expires   []int64 `json:"expires_at"`
	Balance   *string `json:"balance,omitempty"`
	FetchedAt int64   `json:"fetched_at"`
}

// Never cache a positive count without its expirations, or a read that
// started before another operator redeemed a card.
func SaveOpenAICardSnapshot(id int, version int64, snapshot OpenAICardSnapshot) error {
	raw, err := common.Marshal(snapshot)
	if err != nil {
		return err
	}
	return DB.Model(&OpenAIAccount{}).Where("id = ? AND reset_version = ?", id, version).
		UpdateColumn("reset_snapshot_json", string(raw)).Error
}

var ErrOpenAIResetChanged = errors.New("重置卡设置已变更或正在执行，请刷新账号后重试")

func updateOpenAIReset(q *gorm.DB, changes map[string]any) error {
	changes["reset_version"] = gorm.Expr("reset_version + 1")
	result := q.UpdateColumns(changes)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrOpenAIResetChanged
	}
	return nil
}

func idleOpenAIReset(id int, version int64) *gorm.DB {
	return DB.Model(&OpenAIAccount{}).Where("id = ? AND reset_version = ? AND reset_busy_until <= ?", id, version, time.Now().Unix())
}

func ConfigureOpenAIReset(id int, config OpenAIReset) error {
	q := idleOpenAIReset(id, config.Version)
	if config.ScheduledAt != 0 || config.FiveHour > 0 || config.SevenDay > 0 {
		q = q.Where("reauth_required = ?", false)
	}
	return updateOpenAIReset(q, map[string]any{
		"reset_five_hour": config.FiveHour, "reset_seven_day": config.SevenDay,
		"reset_scheduled_at": config.ScheduledAt, "reset_auto_hold": false,
	})
}

// The durable claim precedes the only non-repeatable HTTP request. If the
// process exits afterwards, the pending schedule is gone and auto stays held.
func BeginOpenAIReset(id int, version int64, source string) error {
	now := time.Now().Unix()
	changes := map[string]any{
		"reset_busy_until": now + 90, "reset_auto_hold": true, "reset_source": source,
		"reset_last_at": now, "reset_result": "unknown", "reset_windows": 0, "reset_snapshot_json": "",
	}
	if source == "scheduled" {
		changes["reset_scheduled_at"] = 0
	}
	return updateOpenAIReset(idleOpenAIReset(id, version).Where("reauth_required = ? AND retry_after <= ?", false, now), changes)
}

func FinishOpenAIReset(id int, version int64, result string, windows int) error {
	return updateOpenAIReset(DB.Model(&OpenAIAccount{}).Where("id = ? AND reset_version = ?", id, version), map[string]any{
		"reset_busy_until": 0, "reset_result": result, "reset_windows": windows,
		"reset_auto_hold": result != "no_credit",
	})
}

// A missed schedule, an empty balance or incomplete details never cause a POST.
func SkipOpenAIReset(id int, version int64, source, result string) error {
	changes := map[string]any{"reset_last_at": time.Now().Unix(), "reset_result": result, "reset_source": source, "reset_windows": 0}
	if source == "scheduled" {
		changes["reset_scheduled_at"] = 0
	}
	return updateOpenAIReset(idleOpenAIReset(id, version), changes)
}

func RearmOpenAIReset(id int, version int64) error {
	return updateOpenAIReset(idleOpenAIReset(id, version), map[string]any{"reset_auto_hold": false})
}

func DueOpenAIQuotaAccounts(scheduled bool, limit int) ([]int, error) {
	var ids []int
	now := time.Now().Unix()
	q := DB.Model(&OpenAIAccount{}).Where("reset_busy_until <= ?", now)
	if scheduled {
		q = q.Where("reset_scheduled_at > 0 AND reset_scheduled_at <= ?", now).Order("reset_scheduled_at").Limit(limit)
	} else {
		q = q.Where("reauth_required = ? AND retry_after <= ? AND (reset_scheduled_at = 0 OR reset_scheduled_at > ?)", false, now, now).
			Where(DB.Where("reset_five_hour > 0 OR reset_seven_day > 0").Or(DB.Where("usage_probe_after <= ?", now).Where(openAIProbeTargets())))
	}
	err := q.Order("id").Pluck("id", &ids).Error
	return ids, err
}
