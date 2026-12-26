package service

import (
	"github.com/QuantumNous/new-api/pkg/money"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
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
