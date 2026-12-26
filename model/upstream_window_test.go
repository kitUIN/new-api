package model

import (
	"context"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/money"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/require"
)

func TestUpstreamWindowSettlement(t *testing.T) {
	for _, mode := range []string{"local", "redis"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "redis" {
				setupRelayRedis(t, `{"user_default":1}`)
			} else {
				truncateTables(t)
			}
			c, info := relayRequest(42, "default")
			info.ChannelMeta = &relaycommon.ChannelMeta{ChannelBaseUrl: "https://user:pass@Upstream.example:443/Tenant/?secret=token#frag"}
			require.Nil(t, BeginRequestLog(c, info, nil))
			h := http.Header{}
			h.Set("X-Sub2API-Account-ID", "7")
			h.Set("X-Sub2API-7d-Window-ID", "Opaque-123")
			info.CaptureUpstreamWindowHeaders(h)
			RecordConsumeLog(c, 42, RecordConsumeLogParams{Quota: 5, PromptTokens: 20, CompletionTokens: 3, RelayInfo: info})
			FinishRequestLog(c, info, nil)
			if mode == "redis" {
				require.NoError(t, flushRelayEvents(context.Background(), false))
			}
			var logs []Log
			require.NoError(t, LOG_DB.Find(&logs).Error)
			require.Len(t, logs, 1)
			require.Equal(t, NewUpstreamWindow("wss://upstream.example/Tenant", 7, "Opaque-123"), logs[0].UpstreamWindow)
			encoded, err := common.Marshal(logs)
			require.NoError(t, err)
			require.NotContains(t, string(encoded), "Opaque-123")
			require.NotContains(t, string(encoded), "upstream.example")
		})
	}
}

func TestOpenAIWindowSettlement(t *testing.T) {
	for _, mode := range []string{"local", "redis"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "redis" {
				setupRelayRedis(t, `{"user_default":1}`)
			} else {
				truncateTables(t)
			}
			c, info := relayRequest(42, "default")
			info.ChannelMeta = &relaycommon.ChannelMeta{OpenAIAccountID: 7}
			require.Nil(t, BeginRequestLog(c, info, nil))
			info.SetUpstreamWindows(relaycommon.UpstreamWindows{AccountID: 7, FiveHour: "short", SevenDay: "week"})
			RecordConsumeLog(c, 42, RecordConsumeLogParams{
				Quota: money.Dollar / 2, PromptTokens: 20, CompletionTokens: 3, RelayInfo: info,
				Other: map[string]any{"model_price": 2, "group_ratio": 0.25},
			})
			FinishRequestLog(c, info, nil)
			if mode == "redis" {
				require.NoError(t, flushRelayEvents(t.Context(), false))
			}
			var logs []Log
			require.NoError(t, LOG_DB.Find(&logs).Error)
			require.Len(t, logs, 1)
			want := LocalOpenAIWindow(7, "week")
			want.FiveHourKey = LocalOpenAIFiveHourKey(7, "short")
			want.StandardCost = common.GetPointer(2 * money.Dollar)
			want.ContextSurcharge = common.GetPointer(money.USD(0))
			require.Equal(t, want, logs[0].UpstreamWindow)
			require.Equal(t, money.Dollar/2, logs[0].Quota)
			encoded, err := common.Marshal(logs)
			require.NoError(t, err)
			require.NotContains(t, string(encoded), "standard_cost")
			require.NotContains(t, string(encoded), "context_surcharge")
			require.NotContains(t, string(encoded), want.FiveHourKey)
			require.NotContains(t, string(encoded), want.WindowKey)
			info.MarkUpstreamRequestStart()
			require.Empty(t, info.UpstreamWindows())
		})
	}
}

func TestLogUpstreamAccountResolution(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&UpstreamUsageProvider{}, &UpstreamUsageAccount{}))
	providers := []UpstreamUsageProvider{{BaseURL: "https://ONE.example:443/"}, {BaseURL: "https://one.example/Other"}}
	require.NoError(t, DB.Create(&providers).Error)
	t.Cleanup(func() {
		for _, p := range providers {
			DB.Where("provider_id = ?", p.ID).Delete(&UpstreamUsageAccount{})
			DB.Delete(&p)
		}
	})
	first := []UpstreamUsageAccount{{AccountID: 7, Name: "Aurora"}}
	require.NoError(t, SyncUpstreamUsageAccounts(providers[0].ID, first))
	require.NoError(t, SyncUpstreamUsageAccounts(providers[1].ID, []UpstreamUsageAccount{{AccountID: 7, Name: "private@example.org"}}))
	for _, raw := range []string{"wss://one.example", "https://one.example/Other", "https://unknown.example"} {
		c, info := relayRequest(42, "default")
		info.ChannelMeta = &relaycommon.ChannelMeta{ChannelBaseUrl: raw}
		h := http.Header{}
		h.Set("X-Sub2API-Account-ID", "7")
		if raw == "wss://one.example" {
			h.Set("X-Sub2API-7d-Window-ID", "private-window")
		}
		info.CaptureUpstreamWindowHeaders(h)
		RecordConsumeLog(c, 42, RecordConsumeLogParams{TokenId: 8, RelayInfo: info})
	}
	logs, _, err := GetAllLogs(0, 0, 0, "", "", 0, 10, 0, "", "", UsageLogFilter{})
	require.NoError(t, err)
	require.Len(t, logs, 3)
	require.Equal(t, &LogUpstreamAccount{AccountID: 7}, logs[0].UpstreamAccount)
	require.Equal(t, "pr***@example.org", logs[1].UpstreamAccount.Name)
	require.Equal(t, &LogUpstreamAccount{ID: first[0].ID, AccountID: 7, Name: "Aurora"}, logs[2].UpstreamAccount)
	encoded, err := common.Marshal(logs)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"upstream_account"`)
	for _, text := range []string{"private@example.org", "private-window", "one.example"} {
		require.NotContains(t, string(encoded), text)
	}
	windows, err := ActiveUpstreamWindows(t.Context(), 0, common.GetTimestamp(), "")
	require.NoError(t, err)
	totals, err := SumUpstreamWindows(t.Context(), windows, "")
	require.NoError(t, err)
	require.Len(t, totals, 1)
	require.EqualValues(t, 1, totals[0].Requests)

	id := logs[2].Id
	require.NoError(t, SyncUpstreamUsageAccounts(providers[0].ID, []UpstreamUsageAccount{{AccountID: 7, Name: "Renamed"}}))
	logs, err = GetLogsByIDs(0, []int{id})
	require.NoError(t, err)
	require.Equal(t, "Renamed", logs[0].UpstreamAccount.Name)
	checkPrivate := func(logs []*Log, err error) {
		require.NoError(t, err)
		require.NotEmpty(t, logs)
		for _, log := range logs {
			require.Nil(t, log.UpstreamAccount)
		}
	}
	checkPrivate(GetLogsByIDs(42, []int{id}))
	checkPrivate(GetLogByTokenId(8))
	logs, _, err = GetUserLogs(42, 0, 0, 0, "", "", 0, 10, "", "", UsageLogFilter{})
	checkPrivate(logs, err)
}

func TestUpstreamAccountFailureAndRetry(t *testing.T) {
	for _, scenario := range []string{"final failure", "retry before dispatch", "retry response"} {
		t.Run(scenario, func(t *testing.T) {
			truncateTables(t)
			c, info := relayRequest(42, "default")
			info.ChannelMeta = &relaycommon.ChannelMeta{ChannelId: 8, ChannelBaseUrl: "https://first.example"}
			require.Nil(t, BeginRequestLog(c, info, nil))
			info.CaptureUpstreamWindowHeaders(http.Header{"X-Sub2API-Account-ID": {"7"}})
			RecordErrorLog(c, 42, 8, "test-model", "", "status_code=503", 0, 1, false, "default", nil, info)
			want := NewUpstreamWindow("https://first.example", 7, "")
			if scenario != "final failure" {
				require.Nil(t, RebindRelayRoute(c, info, &Channel{Id: 9}))
				want = nil
			}
			if scenario == "retry response" {
				info.InitChannelMeta(c)
				info.ChannelId, info.ChannelBaseUrl = 9, "https://next.example"
				info.CaptureUpstreamWindowHeaders(http.Header{"X-Sub2API-Account-ID": {"11"}})
				want = NewUpstreamWindow("https://next.example", 11, "")
			}
			FinishRequestLog(c, info, nil)
			var log Log
			require.NoError(t, LOG_DB.First(&log).Error)
			require.Equal(t, want, log.UpstreamWindow)
		})
	}
}

func TestWindowOrderAndScope(t *testing.T) {
	truncateTables(t)
	first := NewUpstreamWindow("https://example.test", 1, "first")
	second := NewUpstreamWindow("https://example.test", 2, "second")
	require.NoError(t, LOG_DB.Create(&[]Log{
		{Type: LogTypeConsume, UpstreamWindow: first, CreatedAt: 10, Username: "alice", Quota: 1},
		{Type: LogTypeConsume, UpstreamWindow: second, CreatedAt: 11, Username: "alice"},
		{Type: LogTypeConsume, UpstreamWindow: first, CreatedAt: 20, Username: "alice", Quota: 2},
		{Type: LogTypeConsume, UpstreamWindow: second, CreatedAt: 30, Username: "bob"},
		{Type: LogTypeError, UpstreamWindow: second, CreatedAt: 40, Username: "alice"},
	}).Error)
	windows, err := ActiveUpstreamWindows(t.Context(), 10, 11, "alice")
	require.NoError(t, err)
	require.Equal(t, []UpstreamWindow{*first, *second}, windows)
	totals, err := SumUpstreamWindows(t.Context(), windows[:1], "alice")
	require.NoError(t, err)
	require.Equal(t, []UpstreamWindowTotals{{UpstreamWindow: *first, Requests: 2, FirstCall: 10, LastCall: 20, Quota: 3}}, totals)
	windows, err = ActiveUpstreamWindows(t.Context(), 10, 11, "")
	require.NoError(t, err)
	require.Equal(t, []UpstreamWindow{*second, *first}, windows)
	windows, err = ActiveUpstreamWindows(t.Context(), 10, 11, "bob")
	require.NoError(t, err)
	require.Empty(t, windows)
}
