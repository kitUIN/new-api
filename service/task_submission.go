package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
)

func BeginTaskAttempt(ctx context.Context, task *model.Task, info *relaycommon.RelayInfo) *dto.TaskError {
	if !info.TaskReserved {
		pref := common.NormalizeBillingPreference(info.UserSetting.BillingPreference)
		sub, err := model.ReserveTask(ctx, task, pref, info.PriceData.FreeModel && info.TrafficFee == nil)
		if err != nil {
			if errors.Is(err, model.ErrInsufficientWalletQuota) || errors.Is(err, model.ErrNoSubscription) || errors.Is(err, model.ErrSubscriptionQuota) {
				return TaskErrorWrapperLocal(err, string(types.ErrorCodeInsufficientUserQuota), http.StatusForbidden)
			}
			if errors.Is(err, model.ErrTaskTokenQuota) {
				return TaskErrorWrapperLocal(err, string(types.ErrorCodePreConsumeTokenQuotaFailed), http.StatusForbidden)
			}
			common.SysError("task reserve: " + err.Error())
			return TaskErrorWrapperLocal(errors.New("task reservation failed"), "reserve_task_failed", 500)
		}
		info.TaskReserved = true
		info.BillingSource = task.PrivateData.BillingSource
		info.DividendCharged = task.PrivateData.DividendCharged
		info.TemporaryDebits = task.PrivateData.TemporaryDebits
		info.FinalPreConsumedQuota = task.Quota
		if sub != nil {
			info.SubscriptionId = sub.UserSubscriptionId
			info.SubscriptionPreConsumed = sub.PreConsumed
			info.SubscriptionAmountTotal = sub.AmountTotal
			info.SubscriptionAmountUsedAfterPreConsume = sub.AmountUsedAfter
			if plan, err := model.GetSubscriptionPlanInfoByUserSubscriptionId(sub.UserSubscriptionId); err == nil && plan != nil {
				info.SubscriptionPlanId = plan.PlanId
				info.SubscriptionPlanTitle = plan.PlanTitle
			}
		} else if info.BillingSource == BillingSourceWallet {
			if remaining, e := model.GetUserQuota(info.UserId, false); e == nil {
				info.UserQuota = remaining + task.Quota
			}
		}
	}
	info.TaskDispatched = false
	if err := model.StartTaskAttempt(ctx, task); err != nil {
		return TaskErrorWrapperLocal(errors.New("task preparation failed"), "start_task_failed", 500)
	}
	return nil
}

func pendingTask(info *relaycommon.RelayInfo) *dto.TaskError {
	return TaskErrorWrapperLocal(fmt.Errorf("task %s pending reconciliation", info.PublicTaskID), "task_result_unknown", http.StatusBadGateway)
}

func FailTaskAttempt(info *relaycommon.RelayInfo, taskErr *dto.TaskError, rejected bool) *dto.TaskError {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := model.EndTaskAttempt(ctx, info.PublicTaskID, rejected); err != nil {
		common.SysError("record task failure: " + err.Error())
		return pendingTask(info)
	}
	if !rejected {
		return pendingTask(info)
	}
	if taskErr.StatusCode < 400 {
		taskErr.StatusCode = 400
	}
	return taskErr
}

func CancelUnsentTask(info *relaycommon.RelayInfo) {
	if !info.TaskReserved {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := model.FinalizeSubmission(ctx, info.PublicTaskID, true); err != nil && !errors.Is(err, model.ErrSubmissionState) {
		common.SysError("cancel unsent task: " + err.Error())
	}
}

func CommitTask(task *model.Task, info *relaycommon.RelayInfo) *dto.TaskError {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := model.AcceptTask(ctx, task); err != nil {
		common.SysError(fmt.Sprintf("task %s acceptance needs reconciliation: %v", task.TaskID, err))
		fallback, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if saveErr := model.PreserveTaskMapping(fallback, task.TaskID, task.PrivateData.UpstreamTaskID); saveErr != nil {
			common.SysError(fmt.Sprintf("task %s could not persist mapping: %v", task.TaskID, saveErr))
		}
		return pendingTask(info)
	}
	saved, err := model.FinalizeSubmission(ctx, task.TaskID, false)
	if errors.Is(err, model.ErrSubmissionState) {
		saved, _, err = model.GetByTaskId(task.UserId, task.TaskID)
	}
	if err != nil || saved == nil {
		common.SysError(fmt.Sprintf("finalize task %s: %v", task.TaskID, err))
		return pendingTask(info)
	}
	info.TaskReserved = false
	info.DividendCharged = saved.PrivateData.DividendCharged
	info.TemporaryDebits = saved.PrivateData.TemporaryDebits
	if saved.Quota != 0 {
		if info.BillingSource == BillingSourceSubscription {
			info.SubscriptionPostDelta = saved.Quota - info.FinalPreConsumedQuota
			checkAndSendSubscriptionQuotaNotify(info)
		} else {
			checkAndSendQuotaNotify(info, saved.Quota-info.FinalPreConsumedQuota, info.FinalPreConsumedQuota)
		}
	}
	return nil
}
