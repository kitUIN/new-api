package model

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"math/rand"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Only fixed column prefixes from this package may be used in these queries.
type checkColumns string

const (
	fingerprintColumns      checkColumns = "fingerprint_"
	degradationColumns      checkColumns = "degradation_"
	MaxCheckIntervalMinutes              = 7 * 24 * 60
	ChannelCheckTimeout                  = 8 * time.Minute
	checkHistoryLimit                    = 20
)

// Keep reply history out of channel lists, the relay cache and ordinary saves.
type ChannelCheckRecord struct {
	ID        int64  `gorm:"primaryKey;index:idx_channel_check_history,priority:4"`
	ChannelID int    `gorm:"index:idx_channel_check_history,priority:1"`
	Kind      string `gorm:"size:16;index:idx_channel_check_history,priority:2"`
	Scheduled bool   `gorm:"index:idx_channel_check_history,priority:3"`
	Result    string `gorm:"type:text;not null"`
}

type CheckHistoryItem[R any] struct {
	ID        int64 `json:"id"`
	Scheduled bool  `json:"scheduled"`
	Result    R     `json:"result" gorm:"type:text"`
}

func (ch *Channel) LoadCheckHistory(kind string) error {
	query := DB.Model(&ChannelCheckRecord{}).Select("id", "scheduled", "result").
		Where("channel_id = ? AND kind = ?", ch.Id, kind).Order("id ASC")
	switch kind {
	case "fingerprint":
		return query.Find(&ch.Fingerprint.History).Error
	case "degradation":
		return query.Find(&ch.Degradation.History).Error
	default:
		return errors.New("invalid channel detector")
	}
}

func nextCheckRunAt(now int64, minutes int) int64 {
	// Offset each round by 60 to 120 seconds, including the first one.
	return now + int64(minutes)*60 + int64(60+rand.Intn(61))
}

func (cols checkColumns) setSchedule(id int, name string, minutes int, now int64, stream bool) error {
	var next int64
	if minutes == 0 {
		name = ""
	} else {
		if name == "" || minutes < 1 || minutes > MaxCheckIntervalMinutes {
			return errors.New("invalid channel check schedule")
		}
		next = nextCheckRunAt(now, minutes)
	}
	p := string(cols)
	return DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Table("channels").Where("id = ?", id).Updates(map[string]any{
			p + "model": name, p + "interval_minutes": minutes, p + "next_run_at": next, p + "stream": stream,
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var n int64
			if err := tx.Model(&Channel{}).Where("id = ?", id).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				return gorm.ErrRecordNotFound
			}
		}
		return cols.updateDue(tx, id, next)
	})
}

// Claim a round atomically across manual requests and scheduler instances.
// Expire abandoned claims after a restart. Only scheduled attempts advance
// the schedule, including on failure, to avoid a retry loop.
func (cols checkColumns) claim(id int, scheduled bool, now int64, name string, minutes int, next int64, runningUntil *int64) (bool, error) {
	until := now + int64(ChannelCheckTimeout/time.Second) + 60
	p := string(cols)
	if scheduled && (minutes < 1 || minutes > MaxCheckIntervalMinutes || next <= 0 || next > now) {
		return false, nil
	}
	won := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		q := tx.Table("channels").Where("id = ? AND status = ?", id, common.ChannelStatusEnabled).Where(p+"running_until <= ?", now)
		patch := map[string]any{p + "running_until": until}
		var due int64
		if scheduled {
			q = q.Where(map[string]any{p + "model": name, p + "interval_minutes": minutes, p + "next_run_at": next})
			due = nextCheckRunAt(now, minutes)
			patch[p+"next_run_at"] = due
		}
		result := q.Updates(patch)
		if result.Error != nil || result.RowsAffected != 1 {
			return result.Error
		}
		won = true
		if scheduled {
			return cols.updateDue(tx, id, due)
		}
		return nil
	})
	if err == nil && won {
		*runningUntil = until
	}
	return won && err == nil, err
}

func (cols checkColumns) finish(id int, until int64, scheduled bool, result driver.Valuer) error {
	if until <= 0 {
		return nil
	}
	p := string(cols)
	column := p + "manual"
	if scheduled {
		column = p + "scheduled"
	}
	data, err := common.Marshal(result)
	if err != nil {
		return err
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		// Acquire the row with the lease guard before reading the old snapshot.
		// Neither the release nor a new record is visible until both writes commit.
		release := tx.Table("channels").Where("id = ? AND "+p+"running_until = ?", id, until).
			Update(p+"running_until", 0)
		if release.Error != nil || release.RowsAffected != 1 {
			return release.Error
		}
		kind := strings.TrimSuffix(p, "_")
		var ids []int64
		if err := tx.Model(&ChannelCheckRecord{}).
			Where("channel_id = ? AND kind = ? AND scheduled = ?", id, kind, scheduled).
			Order("id DESC").Pluck("id", &ids).Error; err != nil {
			return err
		}
		add := func(snapshot string) error {
			return tx.Create(&ChannelCheckRecord{ChannelID: id, Kind: kind, Scheduled: scheduled, Result: snapshot}).Error
		}
		if len(ids) == 0 {
			// Preserve the last pre-upgrade result on the first run of each source.
			var previous sql.NullString
			if err := tx.Table("channels").Select(column).Where("id = ?", id).Row().Scan(&previous); err != nil {
				return err
			}
			if previous.Valid && previous.String != "" {
				if err := add(previous.String); err != nil {
					return err
				}
			}
		}
		if err := add(string(data)); err != nil {
			return err
		}
		if len(ids) >= checkHistoryLimit {
			if err := tx.Delete(&ChannelCheckRecord{}, ids[checkHistoryLimit-1:]).Error; err != nil {
				return err
			}
		}
		return tx.Table("channels").Where("id = ?", id).Update(column, string(data)).Error
	})
}
