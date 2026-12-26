package model

import (
	"context"
	"errors"

	"github.com/QuantumNous/new-api/pkg/money"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Exactly one terminal operation per formal task, including legacy rows whose
// public IDs are not unique. The credit delta and Done commit together.
type TaskSettlement struct {
	TaskPK        int64 `gorm:"primaryKey;autoIncrement:false"`
	Amount        money.USD
	Reason        string `gorm:"type:text"`
	DividendDelta money.USD
	Previous      money.USD
	LogPending    bool `gorm:"index"`
	Done          bool `gorm:"index"`
}

func QueueTaskSettlement(ctx context.Context, t *Task, from TaskStatus, amount money.USD, reason string) (bool, error) {
	if from == TaskStatusFailure || from == TaskStatusSuccess || (t.Status != TaskStatusFailure && t.Status != TaskStatusSuccess) || amount < 0 {
		return false, ErrSubmissionState
	}
	won := false
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := t.pollGuard(tx, from).Updates(t)
		if res.Error != nil || res.RowsAffected != 1 {
			return res.Error
		}
		if err := tx.Model(&Task{}).Where("id = ?", t.ID).UpdateColumns(map[string]any{"next_poll_at": -1, "poll_owner": ""}).Error; err != nil {
			return err
		}
		won = true
		if amount == t.Quota {
			return nil
		}
		return tx.Create(&TaskSettlement{TaskPK: t.ID, Amount: amount, Reason: reason}).Error
	})
	return won && err == nil, err
}

func PendingSettlements(ctx context.Context, after int64) ([]TaskSettlement, error) {
	var rows []TaskSettlement
	err := DB.WithContext(ctx).Where("done = ? AND task_pk > ?", false, after).Order("task_pk").Limit(100).Find(&rows).Error
	return rows, err
}

func ApplyTaskSettlement(ctx context.Context, id int64) (*Task, TaskSettlement, error) {
	var op TaskSettlement
	var task Task
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&TaskSettlement{}).Where("task_pk = ? AND done = ?", id, false).Update("done", true)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrSubmissionState
		}
		if err := tx.First(&op, id).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&task, id).Error; err != nil {
			return err
		}
		before := task.PrivateData.DividendCharged
		if err := adjustTaskBalance(tx, &task, task.Quota, op.Amount); err != nil {
			return err
		}
		op.DividendDelta = task.PrivateData.DividendCharged - before
		op.Previous = task.Quota
		if err := taskUsageDelta(tx, &task, op.Amount-task.Quota, op.DividendDelta, 0); err != nil {
			return err
		}
		op.LogPending = true
		if err := tx.Model(&op).Updates(map[string]any{"previous": op.Previous, "log_pending": true, "dividend_delta": op.DividendDelta}).Error; err != nil {
			return err
		}
		// Failure rows retain the originally billed amount for display.
		if task.Status == TaskStatusFailure {
			return nil
		}
		return tx.Model(&Task{}).Where("id = ?", task.ID).Updates(map[string]any{"quota": op.Amount, "private_data": task.PrivateData}).Error
	})
	if errors.Is(err, ErrSubmissionState) {
		return nil, op, nil
	}
	if err != nil {
		return nil, op, err
	}
	invalidateTaskBalances(&task)
	return &task, op, nil
}

// DeliverTaskLogs is deliberately separate from applying a settlement.
// Across databases a worker can crash after logging but before acknowledging.
// Lifecycle IDs make that redelivery harmless.
func DeliverTaskLogs(ctx context.Context, deliver func(*Task, TaskSettlement, bool) error) error {
	db := DB.WithContext(ctx)
	var failures []error
	var submissions []TaskSubmission
	var adjustments []TaskSettlement
	send := func(row any, id int64, op TaskSettlement, initial bool) error {
		var t Task
		if err := db.First(&t, id).Error; err != nil {
			return err
		}
		if err := deliver(&t, op, initial); err != nil {
			return err
		}
		return db.Model(row).Update("log_pending", false).Error
	}
	err := db.Where("log_pending = ?", true).FindInBatches(&submissions, 100, func(_ *gorm.DB, _ int) error {
		for _, s := range submissions {
			if e := send(&s, s.TaskPK, TaskSettlement{TaskPK: s.TaskPK, Amount: s.Charged, DividendDelta: s.Dividend, Reason: "恢复任务提交"}, true); e != nil {
				failures = append(failures, e)
			}
		}
		return ctx.Err()
	}).Error
	if err != nil {
		return err
	}
	err = db.Where("log_pending = ?", true).FindInBatches(&adjustments, 100, func(_ *gorm.DB, _ int) error {
		for _, op := range adjustments {
			if e := send(&op, op.TaskPK, op, false); e != nil {
				failures = append(failures, e)
			}
		}
		return ctx.Err()
	}).Error
	return errors.Join(append(failures, err)...)
}

func AcknowledgeTaskLog(ctx context.Context, id int64) error {
	return DB.WithContext(ctx).Model(&TaskSettlement{}).Where("task_pk = ?", id).Update("log_pending", false).Error
}
