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

// Use actual window lengths, never assume the primary slot is the shorter one.
func saveCodexWindows(id int, now int64, windows ...codexWindow) string {
	if model.DB == nil || id <= 0 {
		return ""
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
		return ""
	}
	var windowID string
	err := model.UpdateOpenAIUsage(id, func(a *model.OpenAIAccount) (*model.UpstreamWindowSnapshot, error) {
		var data UpstreamUsageData
		if a.UsageJSON != "" {
			_ = common.UnmarshalJsonStr(a.UsageJSON, &data)
		}
		if a.FetchedAt > now {
			if a.WindowEnd > now {
				windowID = a.WindowID
			}
			return nil, nil
		}
		if fiveHour != nil {
			data.FiveHour = fiveHour
		}
		if week != nil {
			end := windowTimestamp(week.ResetsAt)
			// Relative reset counters can vary slightly across relay nodes.
			if a.WindowEnd > now && a.WindowEnd-end >= -60 && a.WindowEnd-end <= 60 {
				end = a.WindowEnd
				week.ResetsAt = time.Unix(end, 0).UTC().Format(time.RFC3339)
				week.RemainingSeconds = end - now
				if week.Utilization == nil && data.SevenDay != nil {
					week.Utilization = data.SevenDay.Utilization
					week.UtilizationUnknown = week.Utilization == nil
				}
			}
			week.WindowID = "codex-" + strconv.FormatInt(end, 10)
			a.WindowEnd, a.WindowID = end, week.WindowID
			data.SevenDay = week
		}
		if a.WindowEnd > now {
			windowID = a.WindowID
		}
		a.LimitedUntil = max(a.LimitedUntil, until)
		data.UpdatedAt = time.Unix(now, 0).UTC().Format(time.RFC3339)
		raw, err := common.Marshal(data)
		if err != nil {
			return nil, err
		}
		a.UsageJSON = string(raw)
		if week == nil {
			return nil, nil
		}
		a.FetchedAt = now
		key := model.LocalOpenAIWindow(id, windowID)
		return &model.UpstreamWindowSnapshot{WindowKey: key.WindowKey, LocalAccountID: id, FetchedAt: now, ResetsAt: a.WindowEnd, UsageJSON: a.UsageJSON}, nil
	})
	if err != nil {
		common.SysError("记录 OpenAI 账号额度窗口失败")
	}
	return windowID
}

func captureCodexUsage(id int, raw []byte, event bool) string {
	data := gjson.ParseBytes(raw)
	prefix := "rate_limit."
	if event {
		for _, key := range []string{"metered_limit_name", "limit_name"} {
			if name := strings.TrimSpace(data.Get(key).Str); name != "" && !strings.EqualFold(name, "codex") {
				return ""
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
	return saveCodexWindows(id, time.Now().Unix(), windows...)
}

func ObserveCodexRateEvent(info *relaycommon.RelayInfo, raw []byte) {
	if info == nil || info.ChannelMeta == nil || info.OpenAIAccountID <= 0 {
		return
	}
	if window := captureCodexUsage(info.OpenAIAccountID, raw, true); window != "" {
		info.SetLocalOpenAIWindow(window)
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
	if window := saveCodexWindows(info.OpenAIAccountID, now, windows...); window != "" {
		info.SetLocalOpenAIWindow(window)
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
			limitCodex(id, now+600)
		default:
			if gjson.Get(body, "error").IsObject() && code != "content_policy_violation" && code != "model_not_allowed" && code != "permission_denied" {
				limitCodex(id, now+60)
			}
		}
	case http.StatusTooManyRequests:
		detail := gjson.Get(body, "error")
		if !detail.Exists() {
			detail = gjson.Parse(body)
		}
		reset := codexWindow{reset: detail.Get("resets_at").Int(), after: detail.Get("resets_in_seconds").Int()}.end(now)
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
