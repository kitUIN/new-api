package service

import (
	"net/http"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/routing"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/require"
)

func TestOAuthQuotaRefreshAndRecovery(t *testing.T) {
	f := setupResetFixture(t)
	ch := model.Channel{Id: 1, Type: constant.ChannelTypeCodex, OpenAIAccountID: f.id, Status: common.ChannelStatusEnabled, Group: "default", Models: "gpt-test"}
	manual := ch
	manual.Id, manual.Status = 2, common.ChannelStatusManuallyDisabled
	require.NoError(t, model.DB.Create(&ch).Error)
	require.NoError(t, model.DB.Create(&manual).Error)
	require.Equal(t, 100, f.account(t).QuotaPercent)
	require.Error(t, model.ConfigureOpenAIQuota(f.id, 101, 80))
	require.Error(t, model.ConfigureOpenAIQuota(f.id, 0, 0))
	require.Error(t, model.ConfigureOpenAIQuota(f.id, 90, 90))
	require.Error(t, model.ConfigureOpenAIQuota(f.id, 90, -1))
	require.NoError(t, model.ConfigureOpenAIQuota(f.id, 90, 80))
	ids, err := model.DueOpenAIQuotaAccounts(false, 0)
	require.NoError(t, err)
	require.Contains(t, ids, f.id, "account with no dashboard binding must refresh")
	f.five, f.week = 80, 50
	checkOpenAIQuota(f.id, false)
	checkOpenAIQuota(f.id, false)
	require.Equal(t, 1, f.probes)
	blocked, limit := model.OpenAIAccountRestriction(f.id, false)
	require.True(t, blocked)
	require.Equal(t, "5h", limit.Window)
	require.False(t, model.OpenAIAccountBlocked(f.id))
	_, _, err = OpenAIChannelKeyForSession(t.Context(), &ch, true)
	require.NoError(t, err)
	_, _, err = OpenAIChannelKey(t.Context(), &ch)
	var quota *OAuthQuotaError
	require.ErrorAs(t, err, &quota)
	f.week = 90
	require.NoError(t, model.DB.Model(&model.OpenAIAccount{}).Where("id = ?", f.id).UpdateColumn("usage_probe_after", 0).Error)
	checkOpenAIQuota(f.id, false)
	require.True(t, model.OpenAIAccountBlocked(f.id))
	model.AttachOpenAIQuotaStatus([]*model.Channel{&ch, &manual})
	require.Greater(t, ch.OAuthLimitedUntil, time.Now().Unix())
	require.Zero(t, manual.OAuthLimitedUntil)
	accounts, err := model.ListOpenAIAccounts()
	require.NoError(t, err)
	require.Equal(t, ch.OAuthLimitedUntil, accounts[0].LimitedUntil)
	require.NoError(t, model.ConfigureOpenAIQuota(f.id, 100, 0))
	require.False(t, model.OpenAIAccountBlocked(f.id), "editing the threshold applies to the last observation immediately")
	f.week = 100
	checkOpenAIQuota(f.id, false)
	require.True(t, model.OpenAIAccountBlocked(f.id))
	f.five, f.week = 0, 1
	require.NoError(t, model.DB.Model(&model.OpenAIAccount{}).Where("id = ?", f.id).UpdateColumn("usage_probe_after", 0).Error)
	checkOpenAIQuota(f.id, false)
	require.False(t, model.OpenAIAccountBlocked(f.id))
	require.GreaterOrEqual(t, f.account(t).UsageProbeAfter, time.Now().Unix()+290)
	require.NoError(t, model.DB.First(&manual, manual.Id).Error)
	require.Equal(t, common.ChannelStatusManuallyDisabled, manual.Status)
	require.Zero(t, f.posted)
}

func TestOAuthQuotaLockedSelection(t *testing.T) {
	setupRelaySessionTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.OpenAIAccount{}))
	account := model.OpenAIAccount{Identity: "test", QuotaPercent: 95, NewSessionPercent: 80}
	require.NoError(t, model.DB.Create(&account).Error)
	now := time.Now().Unix()
	setUsage := func(percent float64) {
		data, err := common.Marshal(model.UpstreamUsageData{FiveHour: &model.UpstreamUsageWindow{Utilization: &percent, ResetsAt: time.Unix(now+600, 0).UTC().Format(time.RFC3339)}})
		require.NoError(t, err)
		require.NoError(t, model.DB.Model(&account).UpdateColumn("usage_json", string(data)).Error)
	}
	require.NoError(t, model.DB.Create(&[]model.Channel{
		{Id: 1, Group: "group-a", Models: "gpt-test", Status: 1, OpenAIAccountID: account.ID},
		{Id: 2, Group: "group-b", Models: "gpt-test", Status: 1},
	}).Error)
	c := relaySessionTestContext(1, 11, "locked")
	_, err := PrepareRelaySession(c, "gpt-test")
	require.NoError(t, err)
	require.NoError(t, currentRelaySession(c).ClaimRoute("group-a", 1))
	stale := *currentRelaySession(c)
	setUsage(80)
	ch, _, err := PlanInitialRoute(c, "gpt-test", false)
	require.NoError(t, err)
	require.Equal(t, 1, ch.Id)
	other := relaySessionTestContext(1, 11, "new")
	_, err = PrepareRelaySession(other, "gpt-test")
	require.NoError(t, err)
	_, _, err = PlanInitialRoute(other, "gpt-test", false)
	var quota *OAuthQuotaError
	require.ErrorAs(t, err, &quota)
	setUsage(95)
	_, _, err = PlanInitialRoute(c, "gpt-test", false)
	require.ErrorAs(t, err, &quota)
	require.Equal(t, "5h", quota.Limit.Window)
	require.Equal(t, 1, currentRelaySession(c).LastChannelID)
	alt := model.Channel{Id: 3, Group: "group-a", Models: "gpt-test", Status: 1}
	require.NoError(t, model.DB.Create(&alt).Error)
	require.NoError(t, alt.AddAbilities(nil))
	for _, preview := range []bool{true, false} {
		ctx := relaySessionTestContext(1, 11, "locked")
		r := routing.Begin(ctx, "group-a", "group-a", "gpt-test")
		r.Preview = preview
		_, err = PrepareRelaySession(ctx, "gpt-test")
		require.NoError(t, err)
		ch, _, err = PlanInitialRoute(ctx, "gpt-test", false)
		require.NoError(t, err)
		require.Equal(t, 3, ch.Id)
		stored, err := model.GetRelaySessionForRouting(stale.ID)
		require.NoError(t, err)
		require.Equal(t, 1, stored.LastChannelID)
		if !preview {
			ctx.Set("channel_id", ch.Id)
			require.NoError(t, ClaimRelaySessionRoute(ctx))
		}
	}
	require.Error(t, stale.RotateQuotaChannel(4))
	stored, err := model.GetRelaySessionForRouting(stale.ID)
	require.NoError(t, err)
	require.Equal(t, 3, stored.LastChannelID)
	require.Equal(t, "group-a", stored.LastGroup)
	setUsage(2)
	ctx := relaySessionTestContext(1, 11, "locked")
	_, err = PrepareRelaySession(ctx, "gpt-test")
	require.NoError(t, err)
	ch, _, err = PlanInitialRoute(ctx, "gpt-test", false)
	require.NoError(t, err)
	require.Equal(t, 3, ch.Id)
}

func TestOAuthQuotaObserved429(t *testing.T) {
	f := setupResetFixture(t)
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{OpenAIAccountID: f.id}}
	RecordCodexFailure(info, http.StatusTooManyRequests, "", `{"error":{"type":"usage_limit_reached","resets_in_seconds":1500}}`)
	blocked, limit := model.OpenAIAccountRestriction(f.id, true)
	require.True(t, blocked)
	require.InDelta(t, time.Now().Unix()+1500, limit.Until, 2)
	f.five, f.week = 5, 15
	_, _, err := OpenAIAccountUsage(t.Context(), f.id)
	require.NoError(t, err)
	require.False(t, model.OpenAIAccountBlocked(f.id))
	RecordCodexFailure(info, 429, "", `{"error":{"type":"rate_limit_exceeded","resets_in_seconds":10}}`)
	blocked, limit = model.OpenAIAccountRestriction(f.id, true)
	require.True(t, blocked)
	require.Zero(t, limit.Until)
}

func TestOAuthQuotaStaleProbeCannotUndoRelayLimit(t *testing.T) {
	f := setupResetFixture(t)
	require.NoError(t, model.ConfigureOpenAIQuota(f.id, 95, 80))
	old := f.account(t)
	now := time.Now().Unix()
	observe := func(percent float64, source codexObservation) {
		saveCodexWindows(f.id, now, source, codexWindow{minutes: 300, after: 600, used: &percent})
	}
	observe(95, codexObservation{relay: true})
	observe(25, codexObservation{previous: old})
	a := f.account(t)
	require.Equal(t, "5h", a.QuotaLimit(now, true).Window)
	require.Zero(t, a.QuotaLimit(now+600, false).Until, "expired snapshots never hold a channel")
	observe(85, codexObservation{relay: true})
	require.False(t, model.OpenAIAccountBlocked(f.id))
	blocked, _ := model.OpenAIAccountRestriction(f.id, false)
	require.True(t, blocked)
	observe(79, codexObservation{relay: true})
	blocked, _ = model.OpenAIAccountRestriction(f.id, false)
	require.False(t, blocked)
}
