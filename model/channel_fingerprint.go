package model

import (
	"database/sql/driver"
	"errors"

	"github.com/QuantumNous/new-api/common"
)

// The columns belong to the detector. Ordinary channel creates, copies and
// saves (including stale cached channels) must never write them.
type ChannelFingerprint struct {
	Model           string                                `json:"model" gorm:"->;type:varchar(255);default:''"`
	IntervalMinutes int                                   `json:"interval_minutes" gorm:"->;default:0"`
	NextRunAt       int64                                 `json:"next_run_at" gorm:"->;default:0;index"`
	RunningUntil    int64                                 `json:"running_until" gorm:"->;default:0"`
	Stream          *bool                                 `json:"stream,omitempty" gorm:"->"`
	Manual          *FingerprintResult                    `json:"manual" gorm:"->;type:text"`
	Scheduled       *FingerprintResult                    `json:"scheduled" gorm:"->;type:text"`
	History         []CheckHistoryItem[FingerprintResult] `json:"history,omitempty" gorm:"-"`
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

func (ch *Channel) SetFingerprintSchedule(name string, minutes int, now int64, stream ...bool) error {
	useStream := ch.Fingerprint.IsStream()
	if len(stream) > 0 {
		useStream = stream[0]
	}
	return fingerprintColumns.setSchedule(ch.Id, name, minutes, now, useStream)
}

func DueFingerprintChannelIDs(now int64) ([]int, error) {
	return fingerprintColumns.dueIDs(now)
}

func (ch *Channel) ClaimFingerprint(scheduled bool, now int64) (bool, error) {
	f := &ch.Fingerprint
	return fingerprintColumns.claim(ch.Id, scheduled, now, f.Model, f.IntervalMinutes, f.NextRunAt, &f.RunningUntil)
}

func (ch *Channel) FinishFingerprint(scheduled bool, result FingerprintResult) error {
	return fingerprintColumns.finish(ch.Id, ch.Fingerprint.RunningUntil, scheduled, result)
}

func (f ChannelFingerprint) IsStream() bool {
	return f.Stream == nil || *f.Stream
}
