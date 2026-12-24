package model

import (
	"database/sql/driver"
	"errors"
	"math/rand"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// The columns belong to the detector. Ordinary channel creates, copies and
// saves (including stale cached channels) must never write them.
type ChannelFingerprint struct {
	Model           string             `json:"model" gorm:"->;type:varchar(255);default:''"`
	IntervalMinutes int                `json:"interval_minutes" gorm:"->;default:0"`
	NextRunAt       int64              `json:"next_run_at" gorm:"->;default:0;index"`
	RunningUntil    int64              `json:"running_until" gorm:"->;default:0"`
	Stream          *bool              `json:"stream,omitempty" gorm:"->"`
	Manual          *FingerprintResult `json:"manual" gorm:"->;type:text"`
	Scheduled       *FingerprintResult `json:"scheduled" gorm:"->;type:text"`
}

// Only persist the summary. The replies and upstream errors can contain
// sensitive data and must not be copied into channel responses.
type FingerprintResult struct {
	Model       string   `json:"model"`
	TestedAt    int64    `json:"tested_at"`
	Decision    string   `json:"decision"`
	Prediction  string   `json:"prediction,omitempty"`
	Probability *float64 `json:"probability,omitempty"`
	UsedOutputs int      `json:"used_outputs"`
}

func (r FingerprintResult) Value() (driver.Value, error) {
	data, err := common.Marshal(r)
	return string(data), err
}

func (r *FingerprintResult) Scan(value any) error {
	switch data := value.(type) {
	case []byte:
		return common.Unmarshal(data, r)
	case string:
		return common.UnmarshalJsonStr(data, r)
	default:
		return errors.New("invalid channel fingerprint result")
	}
}

const MaxFingerprintIntervalMinutes = 7 * 24 * 60

const (
	fingerprintScheduleJitterMinSeconds = 60
	fingerprintScheduleJitterMaxSeconds = 120
)

func (f ChannelFingerprint) IsStream() bool {
	return f.Stream == nil || *f.Stream
}

func fingerprintScheduleJitterSeconds() int64 {
	return int64(rand.Intn(fingerprintScheduleJitterMaxSeconds-fingerprintScheduleJitterMinSeconds+1) + fingerprintScheduleJitterMinSeconds)
}

func nextFingerprintRunAt(now int64, minutes int) int64 {
	return now + int64(minutes)*60 + fingerprintScheduleJitterSeconds()
}

func (ch *Channel) SetFingerprintSchedule(name string, minutes int, now int64, stream ...bool) error {
	var next int64
	useStream := ch.Fingerprint.IsStream()
	if len(stream) > 0 {
		useStream = stream[0]
	}
	if minutes == 0 {
		name = ""
	} else {
		if name == "" || minutes < 1 || minutes > MaxFingerprintIntervalMinutes {
			return errors.New("invalid fingerprint schedule")
		}
		next = nextFingerprintRunAt(now, minutes)
	}
	return DB.Table("channels").Where("id = ?", ch.Id).Updates(map[string]any{
		"fingerprint_model":            name,
		"fingerprint_interval_minutes": minutes,
		"fingerprint_next_run_at":      next,
		"fingerprint_stream":           useStream,
	}).Error
}

func DueFingerprintChannelIDs(now int64) ([]int, error) {
	var ids []int
	err := DB.Model(&Channel{}).
		Where("status = ? AND fingerprint_next_run_at > 0 AND fingerprint_next_run_at <= ? AND fingerprint_running_until <= ?", common.ChannelStatusEnabled, now, now).
		Order("fingerprint_next_run_at ASC").Pluck("id", &ids).Error
	return ids, err
}

const FingerprintTimeout = 8 * time.Minute

// Claim a round atomically across manual requests and scheduler instances.
// Expire abandoned claims after a restart. Only scheduled attempts advance
// the schedule, including on failure, to avoid a retry loop.
func (ch *Channel) ClaimFingerprint(scheduled bool, now int64) (bool, error) {
	until := now + int64(FingerprintTimeout/time.Second) + 60
	query := DB.Table("channels").Where("id = ? AND status = ? AND fingerprint_running_until <= ?", ch.Id, common.ChannelStatusEnabled, now)
	updates := map[string]any{"fingerprint_running_until": until}
	if scheduled {
		f := ch.Fingerprint
		if f.IntervalMinutes < 1 || f.IntervalMinutes > MaxFingerprintIntervalMinutes || f.NextRunAt <= 0 || f.NextRunAt > now {
			return false, nil
		}
		query = query.Where("fingerprint_model = ? AND fingerprint_interval_minutes = ? AND fingerprint_next_run_at = ?", f.Model, f.IntervalMinutes, f.NextRunAt)
		updates["fingerprint_next_run_at"] = nextFingerprintRunAt(now, f.IntervalMinutes)
	}
	result := query.Updates(updates)
	if result.RowsAffected == 1 && result.Error == nil {
		ch.Fingerprint.RunningUntil = until
		return true, nil
	}
	return false, result.Error
}

func (ch *Channel) FinishFingerprint(scheduled bool, result FingerprintResult) error {
	column := "fingerprint_manual"
	if scheduled {
		column = "fingerprint_scheduled"
	}
	return DB.Table("channels").Where("id = ? AND fingerprint_running_until = ?", ch.Id, ch.Fingerprint.RunningUntil).
		Updates(map[string]any{column: result, "fingerprint_running_until": 0}).Error
}
