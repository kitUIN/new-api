package model

import (
	"errors"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Quota is a live routing restriction. It never changes a channel's configured
// status or its abilities, even when several channels share the same account.
type OpenAIQuotaLimit struct {
	Until  int64
	Window string
}

func (a *OpenAIAccount) QuotaLimit(now int64, existing bool) OpenAIQuotaLimit {
	return a.quotaLimit(a.usageSnapshot(), now, existing)
}

func (a *OpenAIAccount) quotaLimit(usage *UpstreamUsageData, now int64, existing bool) OpenAIQuotaLimit {
	var limit OpenAIQuotaLimit
	if a.QuotaRetryUntil > now {
		limit = OpenAIQuotaLimit{a.QuotaRetryUntil, "5h/7d"}
	}
	if usage == nil {
		return limit
	}
	percent := a.QuotaPercent
	if percent <= 0 {
		percent = 100
	}
	if !existing && a.NewSessionPercent > 0 {
		percent = min(percent, a.NewSessionPercent)
	}
	check := func(w *UpstreamUsageWindow, window string) {
		if w == nil || w.Utilization == nil || w.UtilizationUnknown || *w.Utilization < float64(percent) {
			return
		}
		reset, err := time.Parse(time.RFC3339, w.ResetsAt)
		if err != nil || reset.Unix() <= now {
			return
		}
		// All exhausted windows must recover before this account can be used.
		if limit.Window == "5h" && window == "7d" {
			window = "5h/7d"
		}
		limit = OpenAIQuotaLimit{Until: max(limit.Until, reset.Unix()), Window: window}
	}
	check(usage.FiveHour, "5h")
	check(usage.SevenDay, "7d")
	return limit
}

// A partial relay observation must not postpone refreshing a missing window.
// Accounts already limited receive a probe even without any new traffic.
func (a *OpenAIAccount) ScheduleUsageProbe(usage *UpstreamUsageData, now int64, complete bool) {
	if a.quotaLimit(usage, now, false).Until > now || a.LimitedUntil > now {
		a.UsageProbeAfter = min(a.UsageProbeAfter, now+60)
	} else if complete {
		a.UsageProbeAfter = now + 300
	}
}

// Apply only to read models. Runtime cooldowns and threshold settings remain
// independent, so changing a threshold takes effect on the next draw.
func (a *OpenAIAccount) applyQuotaStatus(now int64) {
	usage := a.Usage
	if usage == nil {
		usage = a.usageSnapshot()
	}
	a.LimitedUntil = max(a.LimitedUntil, a.quotaLimit(usage, now, true).Until)
	if a.NewSessionPercent > 0 {
		a.NewSessionsBlockedUntil = a.quotaLimit(usage, now, false).Until
	}
}

func OpenAIAccountRestriction(id int, existing bool) (bool, OpenAIQuotaLimit) {
	var a OpenAIAccount
	err := DB.Select("retry_after", "reauth_required", "limited_until", "policy_until", "refresh_failed", "expires_at", "updated_at", "proxy_id", "quota_percent", "new_session_percent", "usage_json", "quota_retry_until").First(&a, "id = ?", id).Error
	now := time.Now().Unix()
	if err != nil || a.ReauthRequired || a.RetryAfter > now || a.PolicyUntil > now || (a.RefreshFailed && (a.ExpiresAt <= now || a.RetryAfter > 0) && now-a.UpdatedAt < 60) {
		return true, OpenAIQuotaLimit{}
	}
	if a.ProxyID > 0 {
		var p UpstreamProxy
		if DB.Select("enabled").First(&p, "id = ?", a.ProxyID).Error != nil || !p.Enabled {
			return true, OpenAIQuotaLimit{}
		}
	}
	limit := a.QuotaLimit(now, existing)
	if limit.Until > 0 {
		limit.Until = max(limit.Until, a.LimitedUntil)
	}
	return limit.Until > 0 || a.LimitedUntil > now, limit
}

func ConfigureOpenAIQuota(id, percent, newSessionPercent int) error {
	if id <= 0 || percent < 1 || percent > 100 || newSessionPercent < 0 || newSessionPercent >= percent {
		return errors.New("限流阈值须为 1–100 的整数，禁止新会话阈值须低于限流阈值，0 表示关闭")
	}
	result := DB.Model(&OpenAIAccount{}).Where("id = ?", id).UpdateColumns(map[string]any{
		"quota_percent": percent, "new_session_percent": newSessionPercent, "usage_probe_after": 0,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		var a OpenAIAccount
		return DB.Select("id").First(&a, "id = ?", id).Error
	}
	return nil
}

// The dashboard group binding is optional. Relay-only accounts must also
// recover when there is no traffic to supply new response headers.
func openAIProbeTargets() *gorm.DB {
	linked := DB.Model(&Channel{}).Select("openai_account_id").Where("status = ? AND openai_account_id > 0", common.ChannelStatusEnabled)
	return DB.Where("(groups_json <> '' AND groups_json <> ?) OR id IN (?)", "[]", linked)
}

// Reserve a short retry interval before the network call, including failures.
// A successful snapshot sets the normal refresh interval.
func ClaimOpenAIUsageProbe(id int) (bool, error) {
	now := time.Now().Unix()
	result := DB.Model(&OpenAIAccount{}).Where("id = ? AND usage_probe_after <= ? AND reset_busy_until <= ? AND reauth_required = ? AND retry_after <= ?", id, now, now, false, now).
		Where(openAIProbeTargets()).UpdateColumn("usage_probe_after", now+60)
	return result.RowsAffected == 1, result.Error
}

func AttachOpenAIQuotaStatus(channels []*Channel) {
	byID := make(map[int][]*Channel)
	var ids []int
	for _, ch := range channels {
		if ch == nil {
			continue
		}
		ch.OAuthLimitedUntil, ch.OAuthNewSessionsBlockedUntil = 0, 0
		if ch.OpenAIAccountID <= 0 || ch.Status != common.ChannelStatusEnabled {
			continue
		}
		if _, ok := byID[ch.OpenAIAccountID]; !ok {
			ids = append(ids, ch.OpenAIAccountID)
		}
		byID[ch.OpenAIAccountID] = append(byID[ch.OpenAIAccountID], ch)
	}
	now := time.Now().Unix()
	for batch := range slices.Chunk(ids, 500) {
		var accounts []OpenAIAccount
		if err := DB.Select("id", "limited_until", "usage_json", "quota_percent", "new_session_percent", "quota_retry_until").Where("id IN ?", batch).Find(&accounts).Error; err != nil {
			common.SysError("读取 OAuth 渠道用量限制失败: " + err.Error())
			return
		}
		for _, a := range accounts {
			a.applyQuotaStatus(now)
			for _, ch := range byID[a.ID] {
				if a.LimitedUntil > now {
					ch.OAuthLimitedUntil = a.LimitedUntil
				}
				ch.OAuthNewSessionsBlockedUntil = a.NewSessionsBlockedUntil
			}
		}
	}
}
