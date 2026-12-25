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
	Reason        string    `gorm:"type:text"`
	DividendDelta money.USD `gorm:"-"`
	Done          bool      `gorm:"index"`
}

func QueueTaskSettlement(ctx context.Context, t *Task, from TaskStatus, amount money.USD, reason string) (bool, error) {
	if from == TaskStatusFailure || from == TaskStatusSuccess || (t.Status != TaskStatusFailure && t.Status != TaskStatusSuccess) || amount < 0 {
		return false, ErrSubmissionState
	}
	won := false
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(t).Where("status = ?", from).Select("*").Updates(t)
		if res.Error != nil || res.RowsAffected != 1 {
			return res.Error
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
