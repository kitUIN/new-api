package model

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/internal/billing"
	"github.com/QuantumNous/new-api/pkg/money"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrSubmissionState = errors.New("task submission changed")
var ErrTaskTokenQuota = errors.New("token quota is not enough")

// Task.PrivateData is intentionally excluded from public JSON. Store it
// explicitly and only in the main database until the formal task takes over.
type submissionSnapshot struct {
	Task    Task
	Private TaskPrivateData
}

func snapshotTask(t *Task) (string, error) {
	b, err := common.Marshal(submissionSnapshot{*t, t.PrivateData})
	return string(b), err
}

func (s TaskSubmission) task() (*Task, error) {
	var data submissionSnapshot
	if err := common.UnmarshalJsonStr(s.Snapshot, &data); err != nil {
		return nil, err
	}
	if data.Task.TaskID != s.ID || data.Task.UserId != s.UserID {
		return nil, ErrSubmissionState
	}
	data.Task.PrivateData = data.Private
	return &data.Task, nil
}

func invalidateTaskBalances(t *Task) {
	if t.PrivateData.SubscriptionId == 0 {
		clearWalletCache(t.UserId)
	}
	if common.RedisEnabled && t.PrivateData.TokenId > 0 {
		var token Token
		if err := DB.Unscoped().Select(commonKeyCol).First(&token, t.PrivateData.TokenId).Error; err == nil {
			if err = cacheDeleteToken(token.Key); err != nil {
				common.SysError(err.Error())
			}
		}
	}
}

// All three ledgers use the caller's transaction. There is no intermediate
// state in which funding committed and the token still needs to be adjusted.
func adjustTaskToken(tx *gorm.DB, t *Task, delta money.USD, reserve bool) error {
	if delta == 0 || t.PrivateData.TokenId == 0 {
		return nil
	}
	q := tx.Model(&Token{}).Where("id = ? AND user_id = ?", t.PrivateData.TokenId, t.UserId)
	if reserve {
		q = q.Where("(unlimited_quota = ? OR remain_quota >= ?)", true, delta)
	} else {
		q = q.Unscoped()
	}
	result := q.Updates(map[string]any{"remain_quota": gorm.Expr("remain_quota - ?", delta), "used_quota": gorm.Expr("used_quota + ?", delta), "accessed_time": common.GetTimestamp()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskTokenQuota
	}
	return nil
}

func adjustTaskBalance(tx *gorm.DB, t *Task, old, amount money.USD) error {
	p := &t.PrivateData
	delta := amount - old
	if delta == 0 {
		return nil
	}
	if p.BillingSource == billing.Subscription {
		if err := adjustSubscription(tx, p.SubscriptionId, delta); err != nil {
			return err
		}
	} else {
		change, err := adjustWalletInTx(tx, t.UserId, delta, old, p.DividendCharged, &p.TemporaryDebits, false)
		if err != nil {
			return err
		}
		p.DividendCharged += change
	}
	return adjustTaskToken(tx, t, delta, false)
}

func ReserveTask(ctx context.Context, t *Task, preference string, free bool) (*SubscriptionPreConsumeResult, error) {
	if t.Quota < 0 || t.TaskID == "" {
		return nil, ErrSubmissionState
	}
	var sub *SubscriptionPreConsumeResult
	now := common.GetTimestamp()
	if !free && preference != "wallet_only" {
		now = GetDBTimestamp()
	}
	row := TaskSubmission{ID: t.TaskID, UserID: t.UserId, ChannelID: t.ChannelId, State: SubmissionReady}
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		p := &t.PrivateData
		if !free {
			var err error
			for _, source := range billing.Sources(preference) {
				p.BillingSource = source
				if source == billing.Subscription {
					sub, err = reserveSubscription(tx, t.TaskID, t.UserId, max(1, t.Quota), now)
					if err == nil {
						p.SubscriptionId = sub.UserSubscriptionId
						t.Quota = sub.PreConsumed
					}
				} else {
					p.DividendCharged, err = adjustWalletInTx(tx, t.UserId, t.Quota, 0, 0, &p.TemporaryDebits, true)
				}
				if err == nil {
					break
				}
				if !errors.Is(err, ErrInsufficientWalletQuota) && !errors.Is(err, ErrNoSubscription) && !errors.Is(err, ErrSubscriptionQuota) {
					return err
				}
			}
			if err != nil {
				return err
			}
			if err = adjustTaskToken(tx, t, t.Quota, true); err != nil {
				return err
			}
		}
		data, err := snapshotTask(t)
		if err != nil {
			return err
		}
		return tx.Model(&row).Updates(map[string]any{"reserved": t.Quota, "snapshot": data}).Error
	})
	if err == nil {
		invalidateTaskBalances(t)
	}
	return sub, err
}

func transitionSubmission(db *gorm.DB, id string, from []string, to string, patch map[string]any) error {
	patch["state"] = to
	res := db.Model(&TaskSubmission{}).Where("id = ? AND state IN ?", id, from).Updates(patch)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrSubmissionState
	}
	return nil
}

func StartTaskAttempt(ctx context.Context, t *Task) error {
	data, err := snapshotTask(t)
	if err != nil {
		return err
	}
	return transitionSubmission(DB.WithContext(ctx), t.TaskID, []string{SubmissionReady}, SubmissionSending, map[string]any{"channel_id": t.ChannelId, "snapshot": data})
}

func EndTaskAttempt(ctx context.Context, id string, rejected bool) error {
	next := SubmissionUnknown
	if rejected {
		next = SubmissionReady
	}
	return transitionSubmission(DB.WithContext(ctx), id, []string{SubmissionSending}, next, map[string]any{})
}

// Persist acceptance separately so even a failed task INSERT is repairable.
func AcceptTask(ctx context.Context, t *Task) error {
	if strings.TrimSpace(t.PrivateData.UpstreamTaskID) == "" {
		return ErrSubmissionState
	}
	data, err := snapshotTask(t)
	if err != nil {
		return err
	}
	return transitionSubmission(DB.WithContext(ctx), t.TaskID, []string{SubmissionSending, SubmissionUnknown}, SubmissionAccepted, map[string]any{"snapshot": data, "upstream_id": t.PrivateData.UpstreamTaskID})
}

// FinalizeSubmission is safe to race with recovery. The state change, funding,
// token and task INSERT commit together. Never cancel sending/unknown records.
func FinalizeSubmission(ctx context.Context, id string, cancel bool) (*Task, error) {
	var task *Task
	from, to := SubmissionAccepted, SubmissionComplete
	if cancel {
		from, to = SubmissionReady, SubmissionCancelled
	}
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row TaskSubmission
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "id = ?", id).Error; err != nil {
			return err
		}
		if row.State != from {
			return ErrSubmissionState
		}
		var err error
		task, err = row.task()
		if err != nil {
			return err
		}
		if err = transitionSubmission(tx, id, []string{from}, to, map[string]any{"snapshot": ""}); err != nil {
			return err
		}
		if cancel {
			task.Quota = 0
		}
		if err = adjustTaskBalance(tx, task, row.Reserved, task.Quota); err != nil {
			return err
		}
		if cancel {
			if task.PrivateData.SubscriptionId != 0 {
				return tx.Model(&SubscriptionPreConsumeRecord{}).Where("request_id = ?", id).Update("status", "refunded").Error
			}
			return nil
		}
		if row.UpstreamID == "" {
			return ErrSubmissionState
		}
		task.PrivateData.UpstreamTaskID = row.UpstreamID
		return tx.Create(task).Error
	})
	if err != nil {
		return nil, err
	}
	invalidateTaskBalances(task)
	return task, nil
}

// ReconcileSubmission requires independent evidence. It never resubmits.
func ReconcileSubmission(ctx context.Context, id, upstream, evidence string, actor int, rejected bool) error {
	upstream = strings.TrimSpace(upstream)
	if actor <= 0 || strings.TrimSpace(evidence) == "" || rejected != (upstream == "") {
		return errors.New("provide evidence and either rejection or an upstream id")
	}
	next := SubmissionAccepted
	if rejected {
		next = SubmissionReady
	}
	if err := transitionSubmission(DB.WithContext(ctx), id, []string{SubmissionUnknown}, next, map[string]any{"upstream_id": upstream, "evidence": fmt.Sprintf("%d: %s", actor, evidence)}); err != nil {
		return err
	}
	_, err := FinalizeSubmission(ctx, id, rejected)
	return err
}

func RecoverSubmissions(ctx context.Context, cutoff int64) error {
	db := DB.WithContext(ctx)
	if err := db.Model(&TaskSubmission{}).Where("state = ? AND updated_at < ?", SubmissionSending, cutoff).Update("state", SubmissionUnknown).Error; err != nil {
		return err
	}
	var rows []TaskSubmission
	var failures []error
	err := db.Select("id", "state").Where("state = ? OR (state = ? AND updated_at < ?)", SubmissionAccepted, SubmissionReady, cutoff).FindInBatches(&rows, 100, func(_ *gorm.DB, _ int) error {
		for _, row := range rows {
			if _, err := FinalizeSubmission(ctx, row.ID, row.State == SubmissionReady); err != nil && !errors.Is(err, ErrSubmissionState) {
				failures = append(failures, fmt.Errorf("%s: %w", row.ID, err))
			}
		}
		return ctx.Err()
	}).Error
	return errors.Join(append(failures, err)...)
}
