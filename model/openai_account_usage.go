package model

import (
	"context"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (a *OpenAIAccount) usageSnapshot() *UpstreamUsageData {
	var usage UpstreamUsageData
	if a.UsageJSON == "" || common.UnmarshalJsonStr(a.UsageJSON, &usage) != nil {
		return nil
	}
	if usage.FiveHour == nil && usage.SevenDay == nil {
		return nil
	}
	if usage.SevenDay != nil && a.WindowID != "" {
		usage.SevenDay.WindowID = a.WindowID
	}
	// A 5h-only observation can update the snapshot without advancing FetchedAt.
	if usage.UpdatedAt == "" && a.FetchedAt > 0 {
		usage.UpdatedAt = time.Unix(a.FetchedAt, 0).UTC().Format(time.RFC3339)
	}
	return &usage
}

// Only read the windows needed to aggregate logs. Channel occupancy, credentials
// and reset card details belong to the separate inventory request.
func OpenAIUsageSnapshots(ctx context.Context) (map[int]*UpstreamUsageData, error) {
	var rows []OpenAIAccount
	if err := DB.WithContext(ctx).Select("id", "usage_json", "window_id", "fetched_at").
		Where("usage_json <> ''").Find(&rows).Error; err != nil {
		return nil, err
	}
	snapshots := make(map[int]*UpstreamUsageData, len(rows))
	for i := range rows {
		if usage := rows[i].usageSnapshot(); usage != nil {
			snapshots[rows[i].ID] = usage
		}
	}
	return snapshots, nil
}

func LimitOpenAIAccount(id int, until int64) error {
	if id <= 0 || DB == nil || until <= time.Now().Unix() {
		return nil
	}
	return DB.Model(&OpenAIAccount{}).Where("id = ? AND limited_until < ?", id, until).UpdateColumn("limited_until", until).Error
}

// Serialize header, event and usage-probe observations without taking the
// credential refresh lease or changing the retry timestamp.
func UpdateOpenAIUsage(id int, observe func(*OpenAIAccount) (*UpstreamWindowSnapshot, error)) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var a OpenAIAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "usage_json", "window_id", "window_end", "window_pending_until", "fetched_at", "limited_until", "policy_until", "quota_retry_until", "usage_probe_after", "quota_percent", "new_session_percent",
			"reset_five_hour", "reset_seven_day", "reset_auto_hold", "reset_last_at", "reset_version", "reset_busy_until").First(&a, "id = ?", id).Error; err != nil {
			return err
		}
		snapshot, err := observe(&a)
		if err != nil {
			return err
		}
		if snapshot != nil {
			if err = snapshot.save(tx); err != nil {
				return err
			}
		}
		return tx.Model(&a).UpdateColumns(map[string]any{"usage_json": a.UsageJSON, "window_id": a.WindowID, "window_end": a.WindowEnd,
			"window_pending_until": a.WindowPendingUntil, "fetched_at": a.FetchedAt, "limited_until": a.LimitedUntil, "policy_until": a.PolicyUntil, "quota_retry_until": a.QuotaRetryUntil, "usage_probe_after": a.UsageProbeAfter}).Error
	})
}

func OpenAIWindowAccounts(ids []int64) ([]UpstreamUsageAccount, error) {
	var result []UpstreamUsageAccount
	slices.Sort(ids)
	for batch := range slices.Chunk(slices.Compact(ids), 500) {
		var rows []OpenAIAccount
		if err := DB.Select("id", "name", "email", "usage_json", "fetched_at").Where("id IN ?", batch).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, a := range rows {
			result = append(result, UpstreamUsageAccount{ID: a.ID, AccountID: int64(a.ID), Name: a.Name, Email: a.Email, UsageJSON: a.UsageJSON, FetchedAt: a.FetchedAt})
		}
	}
	return result, nil
}

func SetOpenAIConcurrency(id int, limit int) error {
	if id <= 0 || limit < -1 || limit > 100000000 {
		return gorm.ErrInvalidData
	}
	r := DB.Model(&OpenAIAccount{}).Where("id = ?", id).UpdateColumn("concurrency_limit", limit)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		var n int64
		if err := DB.Model(&OpenAIAccount{}).Where("id = ?", id).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return gorm.ErrRecordNotFound
		}
	}
	return nil
}

// Older snapshots only have an explicit reset time for the short window.
// Use it for new calls until the next observation persists the identifier.
func OpenAIFiveHourID(w *UpstreamUsageWindow) string {
	if w.WindowID != "" {
		return w.WindowID
	}
	return w.ResetsAt
}

func (a *OpenAIAccount) ActiveWindows(usage *UpstreamUsageData, now int64) relaycommon.UpstreamWindows {
	windows := relaycommon.UpstreamWindows{AccountID: int64(a.ID)}
	if max(a.WindowEnd, a.WindowPendingUntil) > now {
		windows.SevenDay = a.WindowID
	}
	if usage != nil && usage.FiveHour != nil {
		end, err := time.Parse(time.RFC3339, usage.FiveHour.ResetsAt)
		if err == nil && end.Unix() > now {
			windows.FiveHour = OpenAIFiveHourID(usage.FiveHour)
		}
	}
	return windows
}

func localOpenAIWindows(id int) relaycommon.UpstreamWindows {
	var a OpenAIAccount
	if DB == nil {
		return relaycommon.UpstreamWindows{}
	}
	err := DB.Select("id", "usage_json", "window_id", "window_end", "window_pending_until").First(&a, "id = ?", id).Error
	if err != nil {
		common.SysError("读取 OpenAI 账号额度窗口失败")
		return relaycommon.UpstreamWindows{}
	}
	return a.ActiveWindows(a.usageSnapshot(), time.Now().Unix())
}

func LocalOpenAIWindowID(id int) string {
	return localOpenAIWindows(id).SevenDay
}

// Group visibility is explicitly opted into, independent of routing. Local IDs
// are negative in this combined view to keep remote account row keys unique.
func BoundOpenAIUsage(role int) (UpstreamUsageProvider, error) {
	p := UpstreamUsageProvider{IntervalMinutes: 5}
	columns := []string{"id", "groups_json", "usage_json", "fetched_at", "quota_percent"}
	if role >= common.RoleCommonUser {
		columns = append(columns, "name", "plan_type")
	}
	if role >= common.RoleAdminUser {
		columns = append(columns, "email", "subscription_expires_at", "limited_until", "quota_retry_until", "retry_after", "reauth_required")
	}
	var rows []OpenAIAccount
	err := DB.Select(columns).Where("groups_json <> '' AND groups_json <> ?", "[]").Order("id").Find(&rows).Error
	for _, a := range rows {
		status := ""
		if role >= common.RoleAdminUser {
			a.applyQuotaStatus(time.Now().Unix())
			status = "active"
			if a.ReauthRequired {
				status = "error"
			} else if max(a.LimitedUntil, a.RetryAfter) > time.Now().Unix() {
				status = "rate_limited"
			}
		}
		p.Accounts = append(p.Accounts, UpstreamUsageAccount{
			ID: -a.ID, AccountID: int64(a.ID), Name: a.Name, Email: a.Email, Status: status,
			SubscriptionTier: a.PlanType, SubscriptionExpiresAt: a.SubscriptionExpiresAt,
			GroupsJSON: a.GroupsJSON, UsageJSON: a.UsageJSON, FetchedAt: a.FetchedAt,
			QuotaPercent: a.QuotaPercent,
		})
	}
	return p, err
}

func SetOpenAIUsageGroups(id int, groups []string) error {
	raw, err := common.Marshal(groups)
	if err != nil {
		return err
	}
	var a OpenAIAccount
	if err := DB.Select("id").First(&a, "id = ?", id).Error; err != nil {
		return err
	}
	return DB.Model(&a).UpdateColumn("groups_json", string(raw)).Error
}
