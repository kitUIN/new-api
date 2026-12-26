package model

import (
	"context"
	"github.com/QuantumNous/new-api/constant"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// A negative due time excludes historical terminal rows from the due index.
// Long-poll/adaptor I/O must never hold a database transaction.
func pollable(db *gorm.DB) *gorm.DB {
	return db.Where("platform NOT IN ? AND progress <> ? AND status NOT IN ?", []constant.TaskPlatform{constant.TaskPlatformImage, constant.TaskPlatformMidjourney}, "100%", []TaskStatus{TaskStatusFailure, TaskStatusSuccess})
}

func DuePollTasks(ctx context.Context, now int64, limit int) ([]*Task, error) {
	var rows []*Task
	if limit <= 0 {
		return nil, nil
	}
	err := pollable(DB.WithContext(ctx)).Select("id", "platform", "channel_id").Where("next_poll_at BETWEEN 0 AND ?", now).Order("next_poll_at, id").Limit(limit).Find(&rows).Error
	return rows, err
}

func ClaimPollTasks(ctx context.Context, ids []int64, now int64) ([]*Task, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	owner := uuid.NewString()
	var rows []*Task
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := pollable(tx.Model(&Task{})).Where("id IN ? AND next_poll_at BETWEEN 0 AND ?", ids, now).UpdateColumns(map[string]any{"poll_owner": owner, "last_poll_at": now, "next_poll_at": now + 180})
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		return tx.Where("id IN ? AND poll_owner = ?", ids, owner).Order("id").Find(&rows).Error
	})
	for _, row := range rows {
		row.claimedPoll = owner
	}
	return rows, err
}

func (t *Task) pollGuard(tx *gorm.DB, from TaskStatus) *gorm.DB {
	q := tx.Model(t).Where("status = ?", from).Select("*").Omit("LastPollAt", "PollFailures", "PollOwner", "NextPollAt")
	if t.claimedPoll != "" {
		q = q.Where("poll_owner = ? AND next_poll_at > ?", t.claimedPoll, time.Now().Unix())
	}
	return q
}

func (t *Task) ReleasePoll(ctx context.Context, failed bool) error {
	if t.claimedPoll == "" {
		return nil
	}
	attempts := 0
	if failed {
		attempts = min(t.PollFailures+1, 5)
	}
	next := time.Now().Unix() + int64(15<<attempts)
	return DB.WithContext(ctx).Model(&Task{}).Where("id = ? AND poll_owner = ?", t.ID, t.claimedPoll).UpdateColumns(map[string]any{"poll_owner": "", "poll_failures": attempts, "next_poll_at": next}).Error
}

func dropCompletedPolls(_ int) error {
	for {
		var ids []int64
		if err := DB.Model(&Task{}).Where("next_poll_at = 0 AND (platform IN ? OR status IN ? OR progress = ?)", []constant.TaskPlatform{constant.TaskPlatformImage, constant.TaskPlatformMidjourney}, []TaskStatus{TaskStatusSuccess, TaskStatusFailure}, "100%").Order("id").Limit(500).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		if err := DB.Model(&Task{}).Where("id IN ? AND next_poll_at = 0", ids).UpdateColumn("next_poll_at", -1).Error; err != nil {
			return err
		}
		if len(ids) < 500 {
			return nil
		}
	}
}
