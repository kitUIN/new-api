package service

import (
	"context"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/money"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

func FinishProviderTask(ctx context.Context, a TaskPollingAdaptor, t *model.Task, from model.TaskStatus, result *relaycommon.TaskInfo) (bool, error) {
	amount, reason := t.Quota, t.FailReason
	bc := t.PrivateData.BillingContext
	if t.Status == model.TaskStatusFailure {
		amount = 0
	} else if bc == nil || !bc.PerCallBilling {
		cost := a.AdjustBillingOnComplete(t, result)
		reason = "adaptor计费调整"
		if cost <= 0 {
			cost, reason = taskTokenCost(t, result.TotalTokens)
		}
		if cost > 0 {
			amount = cost
			if bc != nil {
				amount += bc.TrafficFeeQuota
			}
		}
	}
	return FinishPolledTask(ctx, t, from, amount, reason)
}

func FinishPolledTask(ctx context.Context, t *model.Task, from model.TaskStatus, amount money.USD, reason string) (bool, error) {
	won, err := model.QueueTaskSettlement(ctx, t, from, amount, reason)
	if err != nil || !won || amount == t.Quota {
		return won, err
	}
	return true, applyTaskSettlement(ctx, t.ID)
}

func applyTaskSettlement(ctx context.Context, id int64) error {
	t, op, err := model.ApplyTaskSettlement(ctx, id)
	if err != nil || t == nil {
		return err
	}
	if err := deliverTaskLog(t, op, false); err != nil {
		return err
	}
	return model.AcknowledgeTaskLog(ctx, id)
}

func deliverTaskLog(t *model.Task, op model.TaskSettlement, initial bool) error {
	delta := op.Amount - op.Previous
	logType := model.LogTypeConsume
	if delta < 0 {
		logType = model.LogTypeRefund
		delta = -delta
	}
	lifecycle := fmt.Sprintf("task:%d:terminal", op.TaskPK)
	if initial {
		lifecycle = fmt.Sprintf("task:%d:submit", op.TaskPK)
	}
	other := taskBillingOther(t)
	other["task_id"] = t.TaskID
	other["reason"] = op.Reason
	other["pre_consumed_quota"] = op.Previous
	other["actual_quota"] = op.Amount
	return model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		LifecycleID: &lifecycle, UserId: t.UserId, LogType: logType,
		DividendQuota: op.DividendDelta, Content: op.Reason, ChannelId: t.ChannelId,
		ModelName: taskModelName(t), Quota: delta, TokenId: t.PrivateData.TokenId, Group: t.Group, Other: other,
	})
}

func RecoverTaskLedger(ctx context.Context, now time.Time) {
	if err := model.RecoverSubmissions(ctx, now.Add(-30*time.Minute).Unix()); err != nil {
		common.SysError("recover submissions: " + err.Error())
	}
	if err := model.DeliverTaskLogs(ctx, deliverTaskLog); err != nil {
		common.SysError("recover task log: " + err.Error())
	}
	var cursor int64
	for ctx.Err() == nil {
		rows, err := model.PendingSettlements(ctx, cursor)
		if err != nil {
			common.SysError(err.Error())
			return
		}
		for _, op := range rows {
			cursor = op.TaskPK
			if err := applyTaskSettlement(ctx, cursor); err != nil {
				common.SysError("recover task settlement: " + err.Error())
			}
		}
		if len(rows) < 100 {
			return
		}
	}
}
