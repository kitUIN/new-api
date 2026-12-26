package model

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Redis messages are wakeups. Ownership, the external side-effect fence,
// and a staged result all survive loss of the queue.
type DrawingDispatch struct {
	TaskID      string `gorm:"primaryKey;size:64;index:idx_drawing_due,priority:3"`
	State       string `gorm:"size:20;index:idx_drawing_due,priority:1;index:idx_drawing_stale,priority:1"`
	Owner       string `gorm:"size:64"`
	UpdatedAt   int64  `gorm:"index:idx_drawing_stale,priority:2"`
	AvailableAt int64  `gorm:"index:idx_drawing_due,priority:2"`
	Result      string `gorm:"type:text"`
	Failure     string `gorm:"type:text"`
	Reviewer    int
	Evidence    string `gorm:"type:text"`
}

func (DrawingDispatch) TableName() string { return "drawing_dispatches" }

func CreateDrawingTask(ctx context.Context, m *DrawingMessage, t *Task) error {
	if t.TaskID == "" || t.TaskID != m.TaskID || t.UserId != m.UserId || t.Platform != constant.TaskPlatformImage {
		return ErrSubmissionState
	}
	t.NextPollAt = -1
	row := *m
	if err := row.storeInput(false); err != nil {
		return err
	}
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if err := tx.Create(t).Error; err != nil {
			return err
		}
		return tx.Create(&DrawingDispatch{TaskID: t.TaskID, State: "pending"}).Error
	})
	if err == nil {
		*m = row
	}
	return err
}

func drawingUpdate(q *gorm.DB, patch map[string]any) error {
	result := q.Updates(patch)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrSubmissionState
	}
	return nil
}

func ClaimDrawing(ctx context.Context, id, owner string) error {
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := drawingUpdate(tx.Model(&DrawingDispatch{}).Where("task_id = ? AND state = ?", id, "pending"), map[string]any{"state": "claimed", "owner": owner}); err != nil {
			return err
		}
		if err := drawingUpdate(tx.Model(&Task{}).Where("task_id = ? AND platform = ? AND status = ?", id, constant.TaskPlatformImage, TaskStatusSubmitted), map[string]any{"status": TaskStatusInProgress, "progress": "50%"}); err != nil {
			return err
		}
		return drawingUpdate(tx.Model(&DrawingMessage{}).Where("task_id = ?", id), map[string]any{"status": "processing"})
	})
}

func StartDrawing(ctx context.Context, id, owner string) error {
	return drawingUpdate(DB.WithContext(ctx).Model(&DrawingDispatch{}).Where("task_id = ? AND owner = ? AND state = ?", id, owner, "claimed"), map[string]any{"state": "sending"})
}

func StageDrawing(ctx context.Context, id, owner string, result []byte, reason string) error {
	if len(result) == 0 && reason == "" {
		return errors.New("empty drawing result")
	}
	return drawingUpdate(DB.WithContext(ctx).Model(&DrawingDispatch{}).Where("task_id = ? AND owner = ? AND state IN ?", id, owner, []string{"claimed", "sending", "unknown"}), map[string]any{"state": "staged", "result": string(result), "failure": reason})
}

func finishDrawing(ctx context.Context, d DrawingDispatch) error {
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := drawingUpdate(tx.Model(&DrawingDispatch{}).Where("task_id = ? AND state = ?", d.TaskID, "staged"), map[string]any{"state": "done", "result": "", "owner": ""}); err != nil {
			return err
		}
		status := TaskStatusSuccess
		msg := map[string]any{"status": "success", "result_data": []byte(d.Result)}
		if d.Failure != "" {
			status = TaskStatusFailure
			msg = map[string]any{"status": "failure", "fail_reason": d.Failure}
		}
		if err := drawingUpdate(tx.Model(&Task{}).Where("task_id = ? AND status = ?", d.TaskID, TaskStatusInProgress), map[string]any{"status": status, "progress": "100%", "finish_time": common.GetTimestamp(), "fail_reason": d.Failure}); err != nil {
			return err
		}
		return drawingUpdate(tx.Model(&DrawingMessage{}).Where("task_id = ?", d.TaskID), msg)
	})
}

func FinishDrawing(ctx context.Context, id string) error {
	var d DrawingDispatch
	if err := DB.WithContext(ctx).First(&d, "task_id = ? AND state = ?", id, "staged").Error; err != nil {
		return err
	}
	return finishDrawing(ctx, d)
}

// No worker can pass StartDrawing after losing a claim. A stale sending
// record could already have generated an image and must be reconciled.
func RecoverDrawings(ctx context.Context, now time.Time) error {
	db := DB.WithContext(ctx)
	// Adopt old pending tasks in bounded batches after the old worker is drained.
	var legacy []string
	if err := db.Model(&Task{}).Where("platform = ? AND status = ?", constant.TaskPlatformImage, TaskStatusSubmitted).
		Where("NOT EXISTS (?)", db.Model(&DrawingDispatch{}).Select("1").Where("drawing_dispatches.task_id = tasks.task_id")).
		Where("EXISTS (?)", db.Model(&DrawingMessage{}).Select("1").Where("drawing_messages.task_id = tasks.task_id AND status = ?", "pending")).
		Limit(100).Pluck("task_id", &legacy).Error; err != nil {
		return err
	}
	for _, id := range legacy {
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&DrawingDispatch{TaskID: id, State: "pending"}).Error; err != nil {
			return err
		}
	}
	cutoff := now.Add(-30 * time.Minute).Unix()
	if err := db.Model(&DrawingDispatch{}).Where("state = ? AND updated_at < ?", "sending", cutoff).Update("state", "unknown").Error; err != nil {
		return err
	}
	var rows []DrawingDispatch
	var failures []error
	err := db.Where("state = ? OR (state = ? AND updated_at < ?)", "staged", "claimed", cutoff).FindInBatches(&rows, 100, func(_ *gorm.DB, _ int) error {
		for _, d := range rows {
			var err error
			if d.State == "staged" {
				err = finishDrawing(ctx, d)
			} else {
				err = requeueDrawing(db, d, nil)
			}
			if err != nil && !errors.Is(err, ErrSubmissionState) {
				failures = append(failures, err)
			}
		}
		return ctx.Err()
	}).Error
	return errors.Join(append(failures, err)...)
}

func DueDrawings(ctx context.Context, now int64) ([]string, error) {
	var ids []string
	err := DB.WithContext(ctx).Model(&DrawingDispatch{}).Where("state = ? AND available_at <= ?", "pending", now).Order("available_at,task_id").Limit(50).Pluck("task_id", &ids).Error
	return ids, err
}

func DeferDrawingDispatch(ctx context.Context, id string, until int64) error {
	return DB.WithContext(ctx).Model(&DrawingDispatch{}).Where("task_id = ? AND state = ?", id, "pending").Update("available_at", until).Error
}

func requeueDrawing(db *gorm.DB, d DrawingDispatch, patch map[string]any) error {
	if patch == nil {
		patch = make(map[string]any)
	}
	patch["state"], patch["owner"], patch["available_at"] = "pending", "", 0
	return db.Transaction(func(tx *gorm.DB) error {
		if err := drawingUpdate(tx.Model(&DrawingDispatch{}).Where("task_id = ? AND state = ? AND owner = ?", d.TaskID, d.State, d.Owner), patch); err != nil {
			return err
		}
		if err := drawingUpdate(tx.Model(&Task{}).Where("task_id = ? AND status = ?", d.TaskID, TaskStatusInProgress), map[string]any{"status": TaskStatusSubmitted, "progress": "0%"}); err != nil {
			return err
		}
		return drawingUpdate(tx.Model(&DrawingMessage{}).Where("task_id = ?", d.TaskID), map[string]any{"status": "pending"})
	})
}

// UnknownDrawings returns only review metadata. A dispatch owner is private
// and the evidence field can include sensitive operator notes.
type UnknownDrawing struct {
	TaskID    string `json:"task_id"`
	UpdatedAt int64  `json:"updated_at"`
}

func UnknownDrawings(ctx context.Context, after string) ([]UnknownDrawing, error) {
	var rows []UnknownDrawing
	err := DB.WithContext(ctx).Model(&DrawingDispatch{}).Select("task_id", "updated_at").Where("state = ? AND task_id > ?", "unknown", after).Order("task_id").Limit(100).Find(&rows).Error
	return rows, err
}

// A positive decision requires confirmation that the original worker stopped
// before any external effects. Other outcomes must never enqueue another job.
func ReconcileDrawing(ctx context.Context, id, evidence string, actor int, unsubmitted bool, reason string) error {
	if actor <= 0 || strings.TrimSpace(evidence) == "" || unsubmitted == (strings.TrimSpace(reason) != "") {
		return errors.New("provide evidence and exactly one of unsubmitted or failure")
	}
	db := DB.WithContext(ctx)
	var d DrawingDispatch
	if err := db.First(&d, "task_id = ? AND state = ?", id, "unknown").Error; err != nil {
		return err
	}
	patch := map[string]any{"evidence": evidence, "reviewer": actor}
	if unsubmitted {
		return requeueDrawing(db, d, patch)
	}
	patch["state"], patch["failure"] = "staged", reason
	if err := drawingUpdate(db.Model(&DrawingDispatch{}).Where("task_id = ? AND state = ? AND owner = ?", id, "unknown", d.Owner), patch); err != nil {
		return err
	}
	return FinishDrawing(ctx, id)
}
