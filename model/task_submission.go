package model

import (
	"context"

	"github.com/QuantumNous/new-api/pkg/money"
)

// The public ID is generated locally once, before the first attempt. A submission
// is never visible to polling or task fetch until its Task has been committed.
type TaskSubmission struct {
	TaskPK     int64     `json:"-"`
	LogPending bool      `gorm:"index" json:"-"`
	Charged    money.USD `json:"charged"`
	Dividend   money.USD `json:"temporary"`
	ID         string    `gorm:"primaryKey;size:64" json:"task_id"`
	UserID     int       `json:"user_id"`
	ChannelID  int       `json:"channel_id"`
	State      string    `gorm:"size:24;index:idx_submission_recovery,priority:1" json:"state"`
	UpstreamID string    `gorm:"type:text" json:"upstream_id,omitempty"`
	Reserved   money.USD `json:"reserved"`
	Snapshot   string    `gorm:"type:text" json:"-"` // includes private billing and provider data
	Evidence   string    `gorm:"type:text" json:"evidence,omitempty"`
	CreatedAt  int64     `json:"created_at"`
	UpdatedAt  int64     `gorm:"index:idx_submission_recovery,priority:2" json:"updated_at"`
}

const (
	SubmissionReady     = "ready"
	SubmissionSending   = "sending"
	SubmissionUnknown   = "unknown"
	SubmissionAccepted  = "accepted"
	SubmissionComplete  = "complete"
	SubmissionCancelled = "cancelled"
)

// PendingSubmissions is also available on nodes that do not run the poller.
// Keyset pagination avoids starving later entries behind unresolved cases.
func PendingSubmissions(ctx context.Context, after string) ([]TaskSubmission, error) {
	var rows []TaskSubmission
	err := DB.WithContext(ctx).Omit("Snapshot").Where("id > ? AND state IN ?", after, []string{
		SubmissionReady, SubmissionSending, SubmissionUnknown, SubmissionAccepted,
	}).Order("id").Limit(100).Find(&rows).Error
	return rows, err
}
