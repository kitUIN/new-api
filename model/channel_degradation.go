package model

import (
	"database/sql/driver"
	"errors"

	"github.com/QuantumNous/new-api/common"
)

// GORM tracks create/update permissions by Go field name, even on embedded
// structs. Keep these names distinct from ChannelFingerprint and Channel.
type ChannelDegradation struct {
	ModelName       string                                `json:"model" gorm:"column:model;->;type:varchar(255);default:''"`
	EveryMinutes    int                                   `json:"interval_minutes" gorm:"column:interval_minutes;->;default:0"`
	NextCheckAt     int64                                 `json:"next_run_at" gorm:"column:next_run_at;->;default:0;index:idx_channels_degradation_next_run_at"`
	LeaseUntil      int64                                 `json:"running_until" gorm:"column:running_until;->;default:0"`
	Streaming       *bool                                 `json:"stream,omitempty" gorm:"column:stream;->"`
	ManualResult    *DegradationResult                    `json:"manual" gorm:"column:manual;->;type:text"`
	ScheduledResult *DegradationResult                    `json:"scheduled" gorm:"column:scheduled;->;type:text"`
	History         []CheckHistoryItem[DegradationResult] `json:"history,omitempty" gorm:"-"`
}

type DegradationResult struct {
	Model    string             `json:"model"`
	TestedAt int64              `json:"tested_at"`
	Decision string             `json:"decision"`
	Checks   []DegradationCheck `json:"checks,omitempty"`
}

// DegradationCheck stores bounded text from completed replies, never upstream errors.
type DegradationCheck struct {
	Prompt    string `json:"prompt"`
	Expected  string `json:"expected"`
	Status    string `json:"status"`
	Reply     string `json:"reply,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

func (r DegradationResult) Value() (driver.Value, error) {
	data, err := common.Marshal(r)
	return string(data), err
}

func (r *DegradationResult) Scan(value any) error {
	switch data := value.(type) {
	case []byte:
		return common.Unmarshal(data, r)
	case string:
		return common.UnmarshalJsonStr(data, r)
	default:
		return errors.New("invalid channel degradation result")
	}
}

func (d ChannelDegradation) IsStream() bool {
	return d.Streaming == nil || *d.Streaming
}

func (ch *Channel) SetDegradationSchedule(name string, minutes int, now int64, stream bool) error {
	return degradationColumns.setSchedule(ch.Id, name, minutes, now, stream)
}

func DueDegradationChannelIDs(now int64) ([]int, error) {
	return degradationColumns.dueIDs(now)
}

func (ch *Channel) ClaimDegradation(scheduled bool, now int64) (bool, error) {
	d := &ch.Degradation
	return degradationColumns.claim(ch.Id, scheduled, now, d.ModelName, d.EveryMinutes, d.NextCheckAt, &d.LeaseUntil)
}

func (ch *Channel) FinishDegradation(scheduled bool, result DegradationResult) error {
	return degradationColumns.finish(ch.Id, ch.Degradation.LeaseUntil, scheduled, result)
}
