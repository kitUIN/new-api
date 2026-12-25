package service

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const testResetCards = `{"available_count":"2","credits":[
{"id":"long","expires_at":"2099-01-01T00:00:00Z"},
{"creditId":"soon","expiresAt":"2098-01-01T00:00:00Z","status":"available","resetType":"codex_rate_limits"},
{"id":"expired","expires_at":"2001-01-01T00:00:00Z"},
{"id":"other","reset_type":"other","expires_at":"2097-01-01T00:00:00Z"},
{"id":"used","status":"redeemed","expires_at":"2097-01-01T00:00:00Z"}]}`

func TestOpenAIResetCards(t *testing.T) {
	now := time.Now().Unix()
	for _, raw := range []string{testResetCards, gjson.Get(testResetCards, "credits").Raw} {
		cards := parseResetCards(gjson.Parse(raw), now)
		require.Equal(t, 2, cards.Available)
		require.True(t, cards.Targeted)
		require.Equal(t, "soon", cards.firstID)
		require.Len(t, cards.Expires, 2)
		require.Less(t, cards.Expires[0], cards.Expires[1])
		safe, err := common.Marshal(cards)
		require.NoError(t, err)
		require.NotContains(t, string(safe), "soon")
	}
	for _, raw := range []string{
		`{"available_count":2,"credits":[{"id":"single","expires_at":"2097-01-01T00:00:00Z"}]}`,
		`{"availableCount":1}`, `[{"id":"missing"}]`, `[{"expires_at":"2098-01-01T00:00:00Z"}]`,
	} {
		cards := parseResetCards(gjson.Parse(raw), now)
		require.Positive(t, cards.Available)
		require.False(t, cards.Targeted)
		require.Empty(t, cards.firstID)
	}
	require.Nil(t, parseResetCards(gjson.Parse(`{}`), now))
}

type resetFixture struct {
	id              int
	cards, response string
	five, week      int
	posted, probes  int
	cardID          string
	failAfter       bool
	onConsume       func()
}

func setupResetFixture(t *testing.T) *resetFixture {
	t.Helper()
	setupLocalOpenAI(t)
	a := model.OpenAIAccount{}
	tokens := mockOAuthTokens("reset", "refresh", time.Hour)
	require.NoError(t, applyOpenAIAccountTokens(&a, tokens, ""))
	require.NoError(t, model.SaveOpenAIAccount(&a))
	f := &resetFixture{id: a.ID, cards: testResetCards, response: `{"code":"ok","windows_reset":2}`, five: 85, week: 100}
	httpClient = &http.Client{Transport: localOAuthRoundTrip(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "chatgpt.com", req.URL.Host)
		require.Equal(t, "workspace", req.Header.Get("chatgpt-account-id"))
		require.Equal(t, "Bearer "+tokens.AccessToken, req.Header.Get("Authorization"))
		code, body := 200, ""
		switch req.URL.Path {
		case "/backend-api/wham/usage":
			f.probes++
			if f.failAfter && f.posted > 0 {
				return nil, errors.New("offline")
			}
			body = fmt.Sprintf(`{"credits":{"balance":"12.50"},"rate_limit_reset_credits":{"available_count":1},"rate_limit":{"primary_window":{"limit_window_seconds":604800,"reset_after_seconds":36000,"used_percent":%d},"secondary_window":{"limit_window_seconds":18000,"reset_after_seconds":1800,"used_percent":%d}}}`, f.week, f.five)
		case "/backend-api/wham/rate-limit-reset-credits":
			require.Equal(t, "GET", req.Method)
			body = f.cards
			if body == "" {
				code = 503
			}
		case "/backend-api/wham/rate-limit-reset-credits/consume":
			require.Equal(t, "POST", req.Method)
			raw, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			require.NoError(t, uuid.Validate(gjson.GetBytes(raw, "redeem_request_id").Str))
			f.cardID = gjson.GetBytes(raw, "credit_id").Str
			f.posted++
			if f.onConsume != nil {
				f.onConsume()
			}
			if f.response == "" {
				return nil, errors.New("timeout")
			}
			body = f.response
		default:
			t.Fatalf("unexpected %s", req.URL)
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	return f
}

func (f *resetFixture) account(t *testing.T) *model.OpenAIAccount {
	t.Helper()
	a, err := model.GetOpenAIAccount(f.id)
	require.NoError(t, err)
	return a
}

func TestOpenAIResetManualAndWeeklyAccounting(t *testing.T) {
	f := setupResetFixture(t)
	_, _, err := OpenAIAccountUsage(t.Context(), f.id)
	require.NoError(t, err)
	old := model.LocalOpenAIWindowID(f.id)
	require.NotEmpty(t, old)
	oldShort := gjson.Get(f.account(t).UsageJSON, "five_hour.window_id").Str
	require.NotEmpty(t, oldShort)
	require.True(t, model.OpenAIAccountBlocked(f.id))
	f.onConsume = func() {
		require.ErrorIs(t, model.BeginOpenAIReset(f.id, 0, resetAuto), model.ErrOpenAIResetChanged)
		require.ErrorIs(t, model.DeleteOpenAIAccount(f.id), model.ErrAccountBusy)
		f.week, f.five = 0, 0
	}
	result, err := UseOpenAIResetCard(t.Context(), f.id, 0)
	require.NoError(t, err)
	require.Equal(t, "success", result.Result)
	require.Equal(t, "soon", f.cardID)
	current := model.LocalOpenAIWindowID(f.id)
	require.NotEmpty(t, current)
	require.NotEqual(t, old, current)
	require.NotEqual(t, oldShort, gjson.Get(f.account(t).UsageJSON, "five_hour.window_id").Str)
	stale := int64(0)
	saveCodexWindows(f.id, time.Now().Unix(), codexObservation{version: &stale}, codexWindow{minutes: 10080, after: 36000, used: codexPercent("100")})
	require.False(t, model.OpenAIAccountBlocked(f.id))
	_, err = UseOpenAIResetCard(t.Context(), f.id, 0)
	require.ErrorIs(t, err, model.ErrOpenAIResetChanged)
	require.Equal(t, 1, f.posted)
	f.week = 15
	_, _, err = OpenAIAccountUsage(t.Context(), f.id)
	require.NoError(t, err)
	require.Equal(t, current, model.LocalOpenAIWindowID(f.id))
	f.week = 9
	_, _, err = OpenAIAccountUsage(t.Context(), f.id)
	require.NoError(t, err)
	require.NotEqual(t, current, model.LocalOpenAIWindowID(f.id))
	var rows int64
	require.NoError(t, model.DB.Model(&model.UpstreamWindowSnapshot{}).Count(&rows).Error)
	require.EqualValues(t, 3, rows)
}

func TestOpenAIResetSingleWindowAndIncompleteDetails(t *testing.T) {
	f := setupResetFixture(t)
	f.cards = ""
	f.response = `{"code":"success","windows_reset":1}`
	f.week, f.five = 40, 100
	_, body, err := OpenAIAccountUsage(t.Context(), f.id)
	require.NoError(t, err)
	quota := OpenAIAccountQuota(t.Context(), f.id, body)
	require.Equal(t, "12.50", *quota.Balance)
	require.False(t, quota.Cards.Targeted)
	old := model.LocalOpenAIWindowID(f.id)
	oldShort := gjson.Get(f.account(t).UsageJSON, "five_hour.window_id").Str
	f.onConsume = func() { f.five = 0; f.cards = "[]" }
	result, err := UseOpenAIResetCard(t.Context(), f.id, 0)
	require.NoError(t, err)
	require.Equal(t, "success", result.Result)
	require.Empty(t, f.cardID)
	accounts, err := model.ListOpenAIAccounts()
	require.NoError(t, err)
	require.NotNil(t, accounts[0].Reset.Snapshot)
	require.Empty(t, accounts[0].Reset.Snapshot.Expires)
	require.Equal(t, old, model.LocalOpenAIWindowID(f.id))
	require.NotEmpty(t, accounts[0].Usage.FiveHour.WindowID)
	require.NotEqual(t, oldShort, accounts[0].Usage.FiveHour.WindowID)
	require.False(t, model.OpenAIAccountBlocked(f.id))
}

func TestOpenAIResetAutoUsesOnlyLiveSelectedWindows(t *testing.T) {
	f := setupResetFixture(t)
	checkOpenAIQuota(f.id, false)
	require.Zero(t, f.probes)
	require.NoError(t, ConfigureOpenAIReset(f.id, model.OpenAIReset{FiveHour: 90.5}))
	ids, err := model.DueOpenAIQuotaAccounts(false, 0)
	require.NoError(t, err)
	require.Equal(t, []int{f.id}, ids)
	checkOpenAIQuota(f.id, false)
	require.Zero(t, f.posted)
	f.five = 91
	f.cards = `{"available_count":1}`
	checkOpenAIQuota(f.id, false)
	require.Zero(t, f.posted)
	require.Equal(t, "incomplete", f.account(t).Reset.Result)
	f.cards = testResetCards
	checkOpenAIQuota(f.id, false)
	checkOpenAIQuota(f.id, false)
	require.Equal(t, 1, f.posted, "unchanged high usage must not spend a second card")
	f.five = 1
	checkOpenAIQuota(f.id, false)
	require.False(t, f.account(t).Reset.AutoHold)
	f.five = 99
	f.response = ""
	checkOpenAIQuota(f.id, false)
	require.Equal(t, "unknown", f.account(t).Reset.Result)
	f.five = 0
	checkOpenAIQuota(f.id, false)
	f.five = 100
	checkOpenAIQuota(f.id, false)
	require.Equal(t, 2, f.posted)
}

func TestOpenAIResetSchedules(t *testing.T) {
	f := setupResetFixture(t)
	now := time.Now().Unix()
	require.Error(t, ConfigureOpenAIReset(f.id, model.OpenAIReset{ScheduledAt: now - 1}))
	require.NoError(t, ConfigureOpenAIReset(f.id, model.OpenAIReset{ScheduledAt: now + 600}))
	require.ErrorIs(t, ConfigureOpenAIReset(f.id, model.OpenAIReset{}), model.ErrOpenAIResetChanged)
	require.NoError(t, ConfigureOpenAIReset(f.id, model.OpenAIReset{Version: 1}))
	require.Zero(t, f.account(t).Reset.ScheduledAt)
	setDue := func(at int64) {
		require.NoError(t, model.DB.Model(&model.OpenAIAccount{}).Where("id = ?", f.id).UpdateColumn("reset_scheduled_at", at).Error)
	}
	setDue(now - 301)
	checkOpenAIQuota(f.id, true)
	require.Equal(t, "missed", f.account(t).Reset.Result)
	require.Zero(t, f.probes)
	setDue(now - 1)
	f.cards = "[]"
	checkOpenAIQuota(f.id, true)
	require.Equal(t, "no_credit", f.account(t).Reset.Result)
	require.Zero(t, f.posted)
	setDue(now - 1)
	ids, err := model.DueOpenAIQuotaAccounts(true, 4)
	require.NoError(t, err)
	require.Equal(t, []int{f.id}, ids)
	f.cards = testResetCards
	f.week, f.five = 1, 1
	f.failAfter = true
	checkOpenAIQuota(f.id, true)
	checkOpenAIQuota(f.id, true)
	require.Equal(t, 1, f.posted)
	a := f.account(t)
	require.Zero(t, a.Reset.ScheduledAt)
	require.Equal(t, "refresh_failed", a.Reset.Result)
	require.NotEmpty(t, model.LocalOpenAIWindowID(f.id))
	f.failAfter = false
	_, _, err = OpenAIAccountUsage(t.Context(), f.id)
	require.NoError(t, err)
	require.Equal(t, a.WindowID, model.LocalOpenAIWindowID(f.id))
}
