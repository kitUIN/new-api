package service

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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
	next := captureCodexUsage(a.ID, []byte(`{"rate_limit":{"primary_window":{"limit_window_seconds":604800,"reset_after_seconds":600000,"used_percent":1}}}`), false)
	require.NotEmpty(t, next)
	require.NotEqual(t, window, next)
	snapshots, err := model.LoadUpstreamWindowSnapshots(t.Context(), []string{w.WindowKey, model.LocalOpenAIWindow(a.ID, next).WindowKey}, false)
	require.NoError(t, err)
	require.Len(t, snapshots, 2)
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
