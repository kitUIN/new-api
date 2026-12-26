package service

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

const maxCodexResetSeconds = 8 * 86400

type codexWindow struct {
	minutes, reset, after int64
	used                  *float64
}

func codexPercent(value string) *float64 {
	n, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(n) || n < 0 || n > 100 {
		return nil
	}
	return &n
}

func (w codexWindow) end(now int64) int64 {
	if w.reset > 1e12 {
		w.reset /= 1000
	}
	if w.reset > now && w.reset-now <= maxCodexResetSeconds {
		return w.reset
	}
	if w.after > 0 && w.after <= maxCodexResetSeconds {
		return now + w.after
	}
	return 0
}

type codexObservation struct {
	relay      bool
	version    *int64
	afterReset bool
	previous   *model.OpenAIAccount
}

// Relative reset counters can vary slightly across relay nodes. Normalize
// them independently. A card can reset one window without moving its end.
func matchCodexWindow(now, previousEnd int64, old, fresh *UpstreamUsageWindow) (sameEnd, reset bool) {
	diff := previousEnd - windowTimestamp(fresh.ResetsAt)
	if previousEnd <= now || diff < -60 || diff > 60 {
		return false, false
	}
	fresh.ResetsAt = time.Unix(previousEnd, 0).UTC().Format(time.RFC3339)
	fresh.RemainingSeconds = previousEnd - now
	if old == nil || old.Utilization == nil {
		return true, false
	}
	if fresh.Utilization == nil {
		fresh.Utilization, fresh.UtilizationUnknown = old.Utilization, false
	}
	before, after := *old.Utilization, *fresh.Utilization
	return true, (before > 0 && after == 0) || before-after >= 5
}

// Use actual window lengths, never assume the primary slot is the shorter one.
func saveCodexWindows(id int, now int64, source codexObservation, windows ...codexWindow) relaycommon.UpstreamWindows {
	var active relaycommon.UpstreamWindows
	if model.DB == nil || id <= 0 {
		return active
	}
	var fiveHour, week *UpstreamUsageWindow
	var until int64
	for _, w := range windows {
		end := w.end(now)
		if end == 0 || (w.minutes != 300 && w.minutes != 10080) {
			continue
		}
		v := &UpstreamUsageWindow{Utilization: w.used, UtilizationUnknown: w.used == nil, ResetsAt: time.Unix(end, 0).UTC().Format(time.RFC3339), RemainingSeconds: end - now}
		if w.minutes == 300 {
			fiveHour = v
		} else {
			week = v
		}
		if w.used != nil && *w.used >= 100 {
			until = max(until, end)
		}
	}
	if fiveHour == nil && week == nil {
		return active
	}
	var notify bool
	err := model.UpdateOpenAIUsage(id, func(a *model.OpenAIAccount) (*model.UpstreamWindowSnapshot, error) {
		var data UpstreamUsageData
		if a.UsageJSON != "" {
			_ = common.UnmarshalJsonStr(a.UsageJSON, &data)
		}
		// Don't let a slow management probe undo a newer relay observation,
		// an explicit quota error, or a reset performed by another node.
		stale := source.previous != nil && !source.afterReset &&
			(source.previous.UsageJSON != a.UsageJSON || source.previous.QuotaRetryUntil != a.QuotaRetryUntil)
		if a.FetchedAt > now || stale || (source.version != nil && *source.version != a.Reset.Version) ||
			(!source.afterReset && a.Reset.BusyUntil > now && !source.relay) {
			active = a.ActiveWindows(&data, now)
			return nil, nil
		}
		recovered := func(old, fresh *UpstreamUsageWindow) bool {
			return old != nil && old.Utilization != nil && *old.Utilization >= 100 &&
				fresh != nil && fresh.Utilization != nil && *fresh.Utilization < 100
		}
		if a.WindowPendingUntil > now && week != nil && week.Utilization == nil {
			week = nil
		}
		released := recovered(data.FiveHour, fiveHour) || recovered(data.SevenDay, week)
		if source.afterReset && ((week != nil && week.Utilization != nil) || (fiveHour != nil && fiveHour.Utilization != nil)) {
			released = true
		}
		reached := func(w *UpstreamUsageWindow, threshold float64) bool {
			return threshold > 0 && w != nil && w.Utilization != nil && *w.Utilization >= threshold
		}
		notify = source.relay && !a.Reset.AutoHold && now-a.Reset.LastAt >= 60 &&
			(reached(fiveHour, a.Reset.FiveHour) || reached(week, a.Reset.SevenDay))
		if fiveHour != nil {
			if old := data.FiveHour; old != nil {
				if same, reset := matchCodexWindow(now, windowTimestamp(old.ResetsAt), old, fiveHour); same && !reset {
					fiveHour.WindowID = model.OpenAIFiveHourID(old)
				}
			}
			if fiveHour.WindowID == "" {
				fiveHour.WindowID = "codex-5h-" + uuid.NewString()
			}
			data.FiveHour = fiveHour
		}
		if week != nil {
			sameEnd, reset := matchCodexWindow(now, a.WindowEnd, data.SevenDay, week)
			end := windowTimestamp(week.ResetsAt)
			switch {
			case a.WindowPendingUntil > now:
				// A confirmed two-window redemption already started this week.
				week.WindowID = a.WindowID
			case sameEnd && a.WindowID != "":
				week.WindowID = a.WindowID
				if reset {
					week.WindowID = "codex-" + uuid.NewString()
				}
			default:
				week.WindowID = "codex-" + strconv.FormatInt(end, 10)
			}
			a.WindowPendingUntil = 0
			a.WindowEnd, a.WindowID = end, week.WindowID
			data.SevenDay = week
		}
		active = a.ActiveWindows(&data, now)
		if a.QuotaRetryUntil > 0 && !source.relay && fiveHour != nil && fiveHour.Utilization != nil && week != nil && week.Utilization != nil &&
			*fiveHour.Utilization < 100 && *week.Utilization < 100 {
			released = true
		}
		if released {
			a.QuotaRetryUntil = 0
			a.LimitedUntil = a.PolicyUntil
			for _, w := range []*UpstreamUsageWindow{data.FiveHour, data.SevenDay} {
				if w != nil && w.Utilization != nil && *w.Utilization >= 100 {
					a.LimitedUntil = max(a.LimitedUntil, windowTimestamp(w.ResetsAt))
				}
			}
		}
		a.LimitedUntil = max(a.LimitedUntil, until)
		data.UpdatedAt = time.Unix(now, 0).UTC().Format(time.RFC3339)
		raw, err := common.Marshal(data)
		if err != nil {
			return nil, err
		}
		a.UsageJSON = string(raw)
		complete := fiveHour != nil && fiveHour.Utilization != nil && week != nil && week.Utilization != nil
		a.ScheduleUsageProbe(&data, now, !source.relay || complete)
		if week == nil {
			return nil, nil
		}
		a.FetchedAt = now
		key := model.LocalOpenAIWindow(id, week.WindowID)
		return &model.UpstreamWindowSnapshot{WindowKey: key.WindowKey, LocalAccountID: id, FetchedAt: now, ResetsAt: a.WindowEnd, UsageJSON: a.UsageJSON}, nil
	})
	if err != nil {
		common.SysError("记录 OpenAI 账号额度窗口失败")
		return relaycommon.UpstreamWindows{}
	} else if notify {
		notifyOpenAIQuota(id)
	}
	return active
}

func parseCodexWindows(raw []byte, event bool) []codexWindow {
	data := gjson.ParseBytes(raw)
	prefix := "rate_limit."
	if event {
		for _, key := range []string{"metered_limit_name", "limit_name"} {
			if name := strings.TrimSpace(data.Get(key).Str); name != "" && !strings.EqualFold(name, "codex") {
				return nil
			}
		}
		prefix = "rate_limits."
	}
	var windows []codexWindow
	for _, key := range []string{"primary", "secondary"} {
		if !event {
			key += "_window"
		}
		v := data.Get(prefix + key)
		minutes := v.Get("window_minutes").Int()
		if seconds := v.Get("limit_window_seconds").Int(); seconds > 0 {
			minutes = seconds / 60
		}
		windows = append(windows, codexWindow{minutes: minutes, reset: v.Get("reset_at").Int(), after: v.Get("reset_after_seconds").Int(), used: codexPercent(v.Get("used_percent").String())})
	}
	return windows
}

func captureCodexUsage(id int, raw []byte, event bool) relaycommon.UpstreamWindows {
	return saveCodexWindows(id, time.Now().Unix(), codexObservation{relay: event}, parseCodexWindows(raw, event)...)
}

func ObserveCodexRateEvent(info *relaycommon.RelayInfo, raw []byte) {
	if info == nil || info.ChannelMeta == nil || info.OpenAIAccountID <= 0 {
		return
	}
	if windows := captureCodexUsage(info.OpenAIAccountID, raw, true); windows.AccountID > 0 {
		info.SetUpstreamWindows(windows)
	}
}

// Consume account-private limits before filtering the client-facing headers.
func ObserveCodexHeaders(info *relaycommon.RelayInfo, h http.Header, status int) {
	if info == nil || info.ChannelMeta == nil || info.OpenAIAccountID <= 0 {
		return
	}
	now := time.Now().Unix()
	number := func(name string) int64 { n, _ := strconv.ParseInt(h.Get(name), 10, 64); return n }
	var windows []codexWindow
	for _, p := range []string{"X-Codex-Primary-", "X-Codex-Secondary-"} {
		windows = append(windows, codexWindow{minutes: number(p + "Window-Minutes"), reset: number(p + "Reset-At"), after: number(p + "Reset-After-Seconds"), used: codexPercent(h.Get(p + "Used-Percent"))})
	}
	if active := saveCodexWindows(info.OpenAIAccountID, now, codexObservation{relay: true}, windows...); active.AccountID > 0 {
		info.SetUpstreamWindows(active)
	}
	if status == 429 {
		delay := number("Retry-After")
		if date, err := http.ParseTime(h.Get("Retry-After")); err == nil {
			delay = date.Unix() - now
		}
		if delay > 0 && delay <= maxCodexResetSeconds {
			limitCodex(info.OpenAIAccountID, now+delay)
		}
	}
}

func limitCodex(id int, until int64) {
	if err := model.LimitOpenAIAccount(id, until); err != nil {
		common.SysError("保存 OpenAI 账号限流状态失败")
	}
}

// Authorization, transient capacity and exhausted quota are independent.
// Never consider a CDN HTML error or a policy refusal proof of revocation.
func RecordCodexFailure(info *relaycommon.RelayInfo, status int, code, body string) {
	if info == nil || info.ChannelMeta == nil || info.OpenAIAccountID <= 0 || model.DB == nil {
		return
	}
	id := info.OpenAIAccountID
	now := time.Now().Unix()
	switch status {
	case http.StatusUnauthorized:
		RejectOpenAIAccountToken(id, info.ApiKey, code)
	case http.StatusForbidden:
		switch code {
		case "token_revoked", "token_invalidated":
			RejectOpenAIAccountToken(id, info.ApiKey, code)
		case "account_deactivated", "account_suspended", "workspace_deactivated", "organization_deactivated":
			limitCodexPolicy(id, now+600)
		default:
			if gjson.Get(body, "error").IsObject() && code != "content_policy_violation" && code != "model_not_allowed" && code != "permission_denied" {
				limitCodexPolicy(id, now+60)
			}
		}
	case http.StatusTooManyRequests:
		detail := gjson.Get(body, "error")
		if !detail.Exists() {
			detail = gjson.Parse(body)
		}
		reset := codexWindow{reset: detail.Get("resets_at").Int(), after: detail.Get("resets_in_seconds").Int()}.end(now)
		if reset > 0 && (code == "usage_limit_reached" || detail.Get("type").String() == "usage_limit_reached" || detail.Get("code").String() == "usage_limit_reached") {
			if err := model.UpdateOpenAIUsage(id, func(a *model.OpenAIAccount) (*model.UpstreamWindowSnapshot, error) {
				a.QuotaRetryUntil = max(a.QuotaRetryUntil, reset)
				a.LimitedUntil = max(a.LimitedUntil, reset)
				a.UsageProbeAfter = min(a.UsageProbeAfter, now+60)
				return nil, nil
			}); err != nil {
				common.SysError("保存 OpenAI 账号用量限制失败")
			}
			return
		}
		if reset == 0 {
			// Do not extend an explicit short Retry-After with a fallback.
			if model.OpenAIAccountBlocked(id) {
				return
			}
			reset = now + 60
		}
		limitCodex(id, reset)
	}
}

func limitCodexPolicy(id int, until int64) {
	err := model.UpdateOpenAIUsage(id, func(a *model.OpenAIAccount) (*model.UpstreamWindowSnapshot, error) {
		a.PolicyUntil = max(a.PolicyUntil, until)
		a.LimitedUntil = max(a.LimitedUntil, until)
		return nil, nil
	})
	if err != nil {
		common.SysError("保存 OpenAI 账号限制失败")
	}
}
