package service

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/money"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOpenAIAccountUsageWindows(t *testing.T) {
	setupLocalOpenAI(t)
	a := &model.OpenAIAccount{Name: "local", Identity: "u1", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	require.NoError(t, model.SaveOpenAIAccount(a))
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: a.ID}}
	h := http.Header{}
	h.Set("X-Codex-Primary-Window-Minutes", "10080")
	h.Set("X-Codex-Primary-Used-Percent", "32.5")
	h.Set("X-Codex-Primary-Reset-After-Seconds", "70000")
	h.Set("X-Codex-Secondary-Window-Minutes", "300")
	h.Set("X-Codex-Secondary-Used-Percent", "100")
	h.Set("X-Codex-Secondary-Reset-After-Seconds", "400")
	now := time.Now().Unix()
	ObserveCodexHeaders(info, h, 429)
	id, window := info.UpstreamWindow()
	require.EqualValues(t, a.ID, id)
	require.NotEmpty(t, window)
	require.True(t, model.OpenAIAccountBlocked(a.ID))
	stored, err := model.GetOpenAIAccount(a.ID)
	require.NoError(t, err)
	require.InDelta(t, now+400, stored.LimitedUntil, 3)
	require.Zero(t, stored.RetryAfter)
	require.NoError(t, model.ClaimOpenAIRefresh(stored))
	require.NoError(t, model.FinishOpenAIRefresh(stored, true))
	require.True(t, model.OpenAIAccountBlocked(a.ID))
	RecordCodexFailure(info, 429, "rate_limit_exceeded", `{"error":{"resets_in_seconds":10}}`)
	ObserveCodexRateEvent(info, []byte(`{"rate_limits":{"secondary":{"window_minutes":10080,"used_percent":45,"reset_after_seconds":70001}}}`))
	require.Equal(t, window, model.LocalOpenAIWindowID(a.ID))
	w := model.LocalOpenAIWindow(a.ID, window)
	require.NotEqual(t, w.WindowKey, model.NewUpstreamWindow("https://chatgpt.com", id, window).WindowKey)
	index, err := loadWindowIndex(t.Context(), []model.UpstreamWindow{*w}, false)
	require.NoError(t, err)
	stat, view := index.identity(*w)
	require.Equal(t, "OpenAI OAuth", stat.ProviderName)
	require.Equal(t, "local", stat.AccountName)
	require.True(t, view.Available)
	require.NotNil(t, view.Usage.SevenDay)
	require.Equal(t, 45.0, *view.Usage.SevenDay.Utilization)
	require.Equal(t, 100.0, *view.Usage.FiveHour.Utilization)
	require.Contains(t, index.snapshots, w.WindowKey)
	require.Empty(t, captureCodexUsage(a.ID, []byte(`{"limit_name":"other","rate_limits":{"primary":{"window_minutes":10080,"reset_after_seconds":5000}}}`), true))
	next := captureCodexUsage(a.ID, []byte(`{"rate_limit":{"primary_window":{"limit_window_seconds":604800,"reset_after_seconds":600000,"used_percent":1}}}`), false).SevenDay
	require.NotEmpty(t, next)
	require.NotEqual(t, window, next)
	snapshots, err := model.LoadUpstreamWindowSnapshots(t.Context(), []string{w.WindowKey, model.LocalOpenAIWindow(a.ID, next).WindowKey}, false)
	require.NoError(t, err)
	require.Len(t, snapshots, 2)
}

func TestOpenAIUsageTotalsAcrossResets(t *testing.T) {
	setupLocalOpenAI(t)
	logs := setupWindowLogDB(t)
	a := &model.OpenAIAccount{Identity: "totals"}
	require.NoError(t, model.SaveOpenAIAccount(a))
	require.NoError(t, model.SetOpenAIUsageGroups(a.ID, []string{"default"}))
	oldLogging := common.LogConsumeEnabled
	common.LogConsumeEnabled = true
	t.Cleanup(func() { common.LogConsumeEnabled = oldLogging })
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: a.ID}, IsChannelTest: true}
	record := func(price, ratio float64, charged money.USD) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
		model.RecordConsumeLog(c, 1, model.RecordConsumeLogParams{
			RelayInfo: info, PromptTokens: 9, CompletionTokens: 3, Quota: charged,
			Other: map[string]any{"model_price": price, "group_ratio": ratio},
		})
	}
	read := func() *UpstreamUsageData {
		accounts, err := ListOpenAIAccounts(t.Context(), true)
		require.NoError(t, err)
		require.Len(t, accounts, 1)
		stats, err := OpenAIAccountWindowStats(t.Context())
		require.NoError(t, err)
		require.Equal(t, accounts[0].Usage, stats[a.ID])
		return accounts[0].Usage
	}
	ObserveCodexHeaders(info, http.Header{
		"X-Codex-Primary-Window-Minutes": {"300"}, "X-Codex-Primary-Used-Percent": {"20"},
		"X-Codex-Primary-Reset-After-Seconds": {"1000"},
		"X-Codex-Secondary-Window-Minutes":    {"10080"}, "X-Codex-Secondary-Used-Percent": {"40"},
		"X-Codex-Secondary-Reset-After-Seconds": {"60000"},
	}, http.StatusOK)
	initial := info.UpstreamWindows()
	require.NotEmpty(t, initial.FiveHour)
	require.NotEmpty(t, initial.SevenDay)
	require.Nil(t, read().FiveHour.WindowStats)
	record(1, 0.25, money.Dollar/4)
	ObserveCodexRateEvent(info, []byte(`{"rate_limits":{"secondary":{"window_minutes":300,"used_percent":22,"reset_after_seconds":1005}}}`))
	require.Equal(t, initial, info.UpstreamWindows())
	groups, err := ListGroupUpstreamUsage(t.Context(), common.RoleGuestUser)
	require.NoError(t, err)
	require.Equal(t, 1.0, groups[0].Accounts[0].Usage.FiveHour.WindowStats.Cost)

	// A separate probe observes a 5h-only reset before this attempt settles.
	reset := captureCodexUsage(a.ID, []byte(`{"rate_limit":{"primary_window":{"limit_window_seconds":18000,"reset_after_seconds":1000,"used_percent":0}}}`), false)
	require.NotEqual(t, initial.FiveHour, reset.FiveHour)
	require.Equal(t, initial.SevenDay, reset.SevenDay)
	record(2, 0, 0)
	usage := read()
	require.Nil(t, usage.FiveHour.WindowStats)
	require.EqualValues(t, 2, *usage.SevenDay.WindowStats.Requests)
	require.EqualValues(t, 24, usage.SevenDay.WindowStats.Tokens)
	require.Equal(t, 3.0, usage.SevenDay.WindowStats.Cost)
	require.Equal(t, 3.0, usage.SevenDay.WindowStats.StandardCost)
	week := model.LocalOpenAIWindow(a.ID, initial.SevenDay)
	audit, err := model.SumUpstreamWindows(t.Context(), []model.UpstreamWindow{*week}, "")
	require.NoError(t, err)
	require.Len(t, audit, 1)
	require.Equal(t, money.Dollar/4, audit[0].Quota)
	groups, err = ListGroupUpstreamUsage(t.Context(), common.RoleGuestUser)
	require.NoError(t, err)
	require.Nil(t, groups[0].Accounts[0].Usage.FiveHour.WindowStats)

	// No headers on the next round. The account snapshot still identifies
	// both periods. A recorded zero charge must survive aggregation.
	info.MarkUpstreamRequestStart()
	record(0, 2, 0)
	usage = read()
	require.EqualValues(t, 1, *usage.FiveHour.WindowStats.Requests)
	require.Zero(t, usage.FiveHour.WindowStats.Cost)
	require.EqualValues(t, 12, usage.FiveHour.WindowStats.Tokens)
	require.EqualValues(t, 3, *usage.SevenDay.WindowStats.Requests)
	ObserveCodexRateEvent(info, []byte(`{"rate_limits":{"primary":{"window_minutes":10080,"used_percent":1,"reset_after_seconds":550000}}}`))
	require.Equal(t, reset.FiveHour, info.UpstreamWindows().FiveHour)
	require.NotEqual(t, reset.SevenDay, info.UpstreamWindows().SevenDay)
	usage = read()
	require.Nil(t, usage.SevenDay.WindowStats)
	require.EqualValues(t, 1, *usage.FiveHour.WindowStats.Requests)
	stored, err := model.GetOpenAIAccount(a.ID)
	require.NoError(t, err)
	require.NotContains(t, stored.UsageJSON, `"requests"`)
	require.NoError(t, logs.Migrator().DropTable(&model.Log{}))
	usage = read()
	require.Nil(t, usage.FiveHour.WindowStats)
	require.Equal(t, 1.0, *usage.SevenDay.Utilization)
}

func TestOpenAIContextPricingInAccountAndGroupDetails(t *testing.T) {
	setupLocalOpenAI(t)
	logs := setupWindowLogDB(t)
	a := &model.OpenAIAccount{Identity: "context-pricing"}
	require.NoError(t, model.SaveOpenAIAccount(a))
	require.NoError(t, model.SetOpenAIUsageGroups(a.ID, []string{"default"}))
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: a.ID}, IsChannelTest: true}
	ObserveCodexHeaders(info, http.Header{
		"X-Codex-Primary-Window-Minutes": {"300"}, "X-Codex-Primary-Used-Percent": {"50"},
		"X-Codex-Primary-Reset-After-Seconds": {"1500"},
		"X-Codex-Secondary-Window-Minutes":    {"10080"}, "X-Codex-Secondary-Used-Percent": {"25"},
		"X-Codex-Secondary-Reset-After-Seconds": {"500000"},
	}, http.StatusOK)
	const expr = `len <= 272000 ? tier("standard", p * 8 + c * 40 + cr * 0.4 + cc * 10 + ai * 8) : tier("long_context", p * 16 + c * 80 + cr * 0.8 + cc * 20 + ai * 16)`
	oldLogging := common.LogConsumeEnabled
	common.LogConsumeEnabled = true
	t.Cleanup(func() { common.LogConsumeEnabled = oldLogging })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	model.RecordConsumeLog(c, 1, model.RecordConsumeLogParams{
		RelayInfo: info, PromptTokens: 300000, CacheTokens: 280000, CompletionTokens: 1000, Quota: 634 * money.Dollar / 10000,
		Other: map[string]any{
			"matched_tier": "long_context", "expr_b64": base64.StdEncoding.EncodeToString([]byte(expr)),
			"tiered_actual_quota_before_group": 0.624, "group_ratio": 0.1,
			"web_search_price": 10, "web_search_call_count": 1,
		},
	})
	var stored model.Log
	require.NoError(t, logs.First(&stored).Error)
	require.Equal(t, "0.634", stored.UpstreamWindow.StandardCost.String())
	require.Equal(t, "0.312", stored.UpstreamWindow.ContextSurcharge.String())
	stats, err := OpenAIAccountWindowStats(t.Context())
	require.NoError(t, err)
	groups, err := ListGroupUpstreamUsage(t.Context(), common.RoleGuestUser)
	require.NoError(t, err)
	for _, usage := range []*UpstreamUsageData{stats[a.ID], groups[0].Accounts[0].Usage} {
		require.Equal(t, 50.0, *usage.FiveHour.Utilization)
		require.Equal(t, 25.0, *usage.SevenDay.Utilization)
		for _, window := range []*UpstreamUsageWindow{usage.FiveHour, usage.SevenDay} {
			row := window.WindowStats
			require.NotNil(t, row)
			require.EqualValues(t, 1, *row.Requests)
			require.EqualValues(t, 301000, row.Tokens)
			require.Equal(t, 0.634, row.Cost)
			require.Equal(t, 0.634, row.StandardCost)
			require.NotNil(t, row.CostWithoutLongContext)
			require.Equal(t, 0.322, *row.CostWithoutLongContext)
		}
	}
	audit, err := model.SumUpstreamWindows(t.Context(), []model.UpstreamWindow{*stored.UpstreamWindow}, "")
	require.NoError(t, err)
	require.Equal(t, "0.0634", audit[0].Quota.String())
}

func TestOpenAIShortWindowWithoutWeeklyUsage(t *testing.T) {
	setupLocalOpenAI(t)
	logs := setupWindowLogDB(t)
	now := time.Now().Unix()
	// An existing installation has the reset time but no short ID or old
	// 5h keys. New settlements before the first probe must still match it.
	end := time.Unix(now+1000, 0).UTC().Format(time.RFC3339)
	a := &model.OpenAIAccount{Identity: "legacy", UsageJSON: `{"five_hour":{"utilization":10,"resets_at":"` + end + `"}}`}
	require.NoError(t, model.SaveOpenAIAccount(a))
	active := a.ActiveWindows(&model.UpstreamUsageData{FiveHour: &model.UpstreamUsageWindow{ResetsAt: end}}, now)
	require.Empty(t, active.SevenDay)
	require.NotEmpty(t, active.FiveHour)
	require.Empty(t, a.ActiveWindows(&model.UpstreamUsageData{FiveHour: &model.UpstreamUsageWindow{ResetsAt: end}}, now+1000).FiveHour)
	ref := model.LocalOpenAIWindow(a.ID, "")
	ref.FiveHourKey = model.LocalOpenAIFiveHourKey(a.ID, active.FiveHour)
	other := model.LocalOpenAIWindow(a.ID+1, "")
	other.FiveHourKey = model.LocalOpenAIFiveHourKey(a.ID+1, active.FiveHour)
	require.NoError(t, logs.Create(&[]model.Log{
		{Type: model.LogTypeConsume, UpstreamWindow: ref, PromptTokens: 10},
		{Type: model.LogTypeConsume, UpstreamWindow: other, PromptTokens: 500},
		{Type: model.LogTypeConsume, UpstreamWindow: model.LocalOpenAIWindow(a.ID, ""), PromptTokens: 1000},
	}).Error)
	observe := func(after int64) relaycommon.UpstreamWindows {
		return saveCodexWindows(a.ID, now, codexObservation{}, codexWindow{minutes: 300, after: after, used: codexPercent("15")})
	}
	require.Equal(t, active, observe(1060))
	accounts, err := ListOpenAIAccounts(t.Context(), true)
	require.NoError(t, err)
	require.Nil(t, accounts[0].Usage.SevenDay)
	require.EqualValues(t, 10, accounts[0].Usage.FiveHour.WindowStats.Tokens)
	require.NotEqual(t, active.FiveHour, observe(17000).FiveHour)
	accounts, err = ListOpenAIAccounts(t.Context(), true)
	require.NoError(t, err)
	require.Nil(t, accounts[0].Usage.FiveHour.WindowStats)
}

func TestOpenAIAccountFailureClassification(t *testing.T) {
	setupLocalOpenAI(t)
	a := &model.OpenAIAccount{Identity: "u", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	require.NoError(t, model.SaveOpenAIAccount(a))
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: a.ID}}
	RecordCodexFailure(info, 403, "", "<html>403</html>")
	RecordCodexFailure(info, 403, "content_policy_violation", `{"error":{}}`)
	require.False(t, model.OpenAIAccountBlocked(a.ID))
	ObserveCodexHeaders(info, http.Header{"Retry-After": {"10"}}, 429)
	RecordCodexFailure(info, 429, "", "")
	stored, err := model.GetOpenAIAccount(a.ID)
	require.NoError(t, err)
	require.InDelta(t, time.Now().Unix()+10, stored.LimitedUntil, 2)
	RecordCodexFailure(info, 403, "account_deactivated", "")
	stored, err = model.GetOpenAIAccount(a.ID)
	require.NoError(t, err)
	require.InDelta(t, time.Now().Unix()+600, stored.LimitedUntil, 2)
}

func TestCodexResponseOwnerScope(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("id", 42)
	c.Set("token_id", 9)
	c.Set("codex_previous_response", "resp_a")
	info := &relaycommon.RelayInfo{UserId: 42, TokenId: 9, UsingGroup: "group", OriginModelName: "gpt-5", ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: 1, ChannelId: 17}}
	BindCodexResponse(info, "resp_a")
	require.Equal(t, 17, preferredCodexChannel(c, "group", "gpt-5"))
	require.Zero(t, preferredCodexChannel(c, "other", "gpt-5"))
	c.Set("token_id", 10)
	require.Zero(t, preferredCodexChannel(c, "group", "gpt-5"))
}
