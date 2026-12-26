package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/google/uuid"
)

const (
	resetManual    = "manual"
	resetAuto      = "auto"
	resetScheduled = "scheduled"
)

type OpenAIResetResult struct {
	Result  string `json:"result"`
	Windows int    `json:"windows"`
}

func ConfigureOpenAIReset(id int, config model.OpenAIReset) error {
	for _, threshold := range []float64{config.FiveHour, config.SevenDay} {
		if threshold != 0 && (math.IsNaN(threshold) || threshold < 0.1 || threshold > 100) {
			return errors.New("用量阈值须为 0.1% 到 100%，0 表示关闭")
		}
	}
	if config.ScheduledAt != 0 && (config.ScheduledAt <= time.Now().Unix() || config.ScheduledAt > 253402300799) {
		return errors.New("请选择将来的预约时间")
	}
	return model.ConfigureOpenAIReset(id, config)
}

func UseOpenAIResetCard(ctx context.Context, id int, version int64) (OpenAIResetResult, error) {
	a, err := model.GetOpenAIAccount(id)
	if err != nil {
		return OpenAIResetResult{}, err
	}
	if version != a.Reset.Version {
		return OpenAIResetResult{}, model.ErrOpenAIResetChanged
	}
	return runOpenAIReset(ctx, a, resetManual)
}

// Require a fresh, recognized general-purpose window to trigger. Rearming
// requires every selected window to be known and below its threshold.
func resetThresholds(config model.OpenAIReset, raw []byte, now int64) (hit, below bool) {
	thresholds := map[int64]float64{300: config.FiveHour, 10080: config.SevenDay}
	for _, w := range parseCodexWindows(raw, false) {
		threshold := thresholds[w.minutes]
		if threshold == 0 || w.used == nil || w.end(now) == 0 {
			continue
		}
		if *w.used >= threshold {
			return true, false
		}
		delete(thresholds, w.minutes)
	}
	return false, thresholds[300] == 0 && thresholds[10080] == 0
}

func runOpenAIReset(ctx context.Context, a *model.OpenAIAccount, source string) (OpenAIResetResult, error) {
	config := a.Reset
	var empty OpenAIResetResult
	now := time.Now().Unix()
	if config.BusyUntil > now {
		return empty, model.ErrOpenAIResetChanged
	}
	skip := func(reason string) (OpenAIResetResult, error) {
		result := OpenAIResetResult{Result: reason}
		if source == resetManual || (source == resetAuto && config.Source == source && config.Result == reason) {
			return result, nil
		}
		return result, model.SkipOpenAIReset(a.ID, config.Version, source, reason)
	}
	if source == resetScheduled {
		if config.ScheduledAt <= 0 || config.ScheduledAt > now {
			return empty, model.ErrOpenAIResetChanged
		}
		if now-config.ScheduledAt > 300 {
			return skip("missed")
		}
	}
	if source == resetAuto && config.FiveHour == 0 && config.SevenDay == 0 {
		return empty, nil
	}
	if config.AutoHold && config.Result == "unknown" && source != resetManual {
		if source == resetScheduled {
			return skip("unknown")
		}
		return empty, nil
	}

	status, raw, err := OpenAIAccountUsage(ctx, a.ID)
	if err != nil || status != 200 {
		if source == resetManual && err != nil {
			return empty, err
		}
		return skip("query_failed")
	}
	if source == resetAuto {
		hit, below := resetThresholds(config, raw, time.Now().Unix())
		if config.AutoHold {
			if below {
				return empty, model.RearmOpenAIReset(a.ID, config.Version)
			}
			return empty, nil
		}
		if !hit {
			return empty, nil
		}
	}
	cards := OpenAIAccountQuota(ctx, a.ID, raw).Cards
	if cards == nil {
		return skip("query_failed")
	}
	if cards.Available == 0 {
		return skip("no_credit")
	}
	// Only a manual request may let the upstream choose when details are missing.
	if source != resetManual && !cards.Targeted {
		return skip("incomplete")
	}
	if source == resetScheduled && time.Now().Unix()-config.ScheduledAt > 300 {
		return skip("missed")
	}
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}
	if err := model.BeginOpenAIReset(a.ID, config.Version, source); err != nil {
		return empty, err
	}
	// Do not let a disconnected browser interrupt recording a confirmed debit.
	postCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancel()
	result := consumeOpenAIReset(postCtx, a.ID, cards.firstID)
	if err := model.FinishOpenAIReset(a.ID, config.Version+1, result.Result, result.Windows); err != nil {
		common.SysError(fmt.Sprintf("保存 OpenAI 账号 #%d 重置结果失败", a.ID))
		if result.Result == "success" {
			result.Result = "refresh_failed"
		}
	}
	common.SysLog(fmt.Sprintf("OpenAI 账号 #%d 重置卡 %s: %s，重置 %d 个窗口", a.ID, source, result.Result, result.Windows))
	return result, nil
}

func consumeOpenAIReset(ctx context.Context, id int, cardID string) OpenAIResetResult {
	result := OpenAIResetResult{Result: "unknown"}
	account, key, err := currentOpenAIAccount(ctx, id)
	if err != nil {
		return OpenAIResetResult{Result: "query_failed"}
	}
	raw, err := resetCardRequest(ctx, account, key, true, cardID)
	var response struct {
		Code    string `json:"code"`
		Windows int    `json:"windows_reset"`
	}
	if err != nil || common.Unmarshal(raw, &response) != nil {
		return result
	}
	switch strings.ToLower(strings.TrimSpace(response.Code)) {
	case "no_credit":
		return OpenAIResetResult{Result: "no_credit"}
	case "ok", "success":
	case "":
		if response.Windows <= 0 {
			return result
		}
	default:
		return result
	}
	result = OpenAIResetResult{Result: "success", Windows: response.Windows}
	// One window could be 5h alone. Only a confirmed multi-window reset
	// receives a new weekly ID before the next snapshot arrives.
	if response.Windows >= 2 {
		err = model.UpdateOpenAIUsage(id, func(a *model.OpenAIAccount) (*model.UpstreamWindowSnapshot, error) {
			now := time.Now().Unix()
			a.WindowID = "codex-" + uuid.NewString()
			a.WindowPendingUntil = now + 7*86400
			a.WindowEnd, a.FetchedAt, a.UsageJSON = 0, now, ""
			a.QuotaRetryUntil = 0
			a.UsageProbeAfter = 0
			a.LimitedUntil = a.PolicyUntil
			return nil, nil
		})
	}
	status, usage, queryErr := openAIAccountUsage(ctx, id, true)
	if err != nil || queryErr != nil || status != 200 || !hasCodexObservation(usage) {
		result.Result = "refresh_failed"
	} else if cards := OpenAIAccountQuota(ctx, id, usage).Cards; cards == nil || cards.Available != len(cards.Expires) {
		result.Result = "refresh_failed"
	}
	return result
}

func hasCodexObservation(raw []byte) bool {
	for _, w := range parseCodexWindows(raw, false) {
		if (w.minutes == 300 || w.minutes == 10080) && w.used != nil && w.end(time.Now().Unix()) > 0 {
			return true
		}
	}
	return false
}
