package model

import (
	"database/sql/driver"
	"errors"
	"math/rand"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// Only fixed column prefixes from this package may be used in these queries.
type checkColumns string

const (
	fingerprintColumns      checkColumns = "fingerprint_"
	degradationColumns      checkColumns = "degradation_"
	MaxCheckIntervalMinutes              = 7 * 24 * 60
	ChannelCheckTimeout                  = 8 * time.Minute
)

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
	return DB.Table("channels").Where("id = ?", id).Updates(map[string]any{
		p + "model":            name,
		p + "interval_minutes": minutes,
		p + "next_run_at":      next,
		p + "stream":           stream,
	}).Error
}

func (cols checkColumns) dueIDs(now int64) ([]int, error) {
	var ids []int
	p := string(cols)
	err := DB.Model(&Channel{}).
		Where("status = ?", common.ChannelStatusEnabled).
		Where(p+"next_run_at > 0 AND "+p+"next_run_at <= ? AND "+p+"running_until <= ?", now, now).
		Order(p+"next_run_at ASC").Pluck("id", &ids).Error
	return ids, err
}

// Claim a round atomically across manual requests and scheduler instances.
// Expire abandoned claims after a restart. Only scheduled attempts advance
// the schedule, including on failure, to avoid a retry loop.
func (cols checkColumns) claim(id int, scheduled bool, now int64, name string, minutes int, next int64, runningUntil *int64) (bool, error) {
	until := now + int64(ChannelCheckTimeout/time.Second) + 60
	p := string(cols)
	query := DB.Table("channels").Where("id = ? AND status = ?", id, common.ChannelStatusEnabled).
		Where(p+"running_until <= ?", now)
	updates := map[string]any{p + "running_until": until}
	if scheduled {
		if minutes < 1 || minutes > MaxCheckIntervalMinutes || next <= 0 || next > now {
			return false, nil
		}
		query = query.Where(map[string]any{p + "model": name, p + "interval_minutes": minutes, p + "next_run_at": next})
		updates[p+"next_run_at"] = nextCheckRunAt(now, minutes)
	}
	result := query.Updates(updates)
	if result.RowsAffected == 1 && result.Error == nil {
		*runningUntil = until
		return true, nil
	}
	return false, result.Error
}

func (cols checkColumns) finish(id int, until int64, scheduled bool, result driver.Valuer) error {
	p := string(cols)
	column := p + "manual"
	if scheduled {
		column = p + "scheduled"
	}
	return DB.Table("channels").Where("id = ? AND "+p+"running_until = ?", id, until).
		Updates(map[string]any{column: result, p + "running_until": 0}).Error
}
