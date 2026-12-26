package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/stretchr/testify/require"
)

func TestOpenAIStandardCost(t *testing.T) {
	for _, tc := range []struct {
		name, other, want string
	}{
		{"free group", `{"group_ratio":0,"token_prices":{"input":2,"output":10,"cache_read":0.5}}`, "2.7"},
		{"migrated token price", `{"model_price":-1,"token_prices":{"input":2,"output":10,"cache_read":0}}`, "2.6"},
		{"free price", `{"model_price":0,"group_ratio":2,"traffic_fee":{"quota":1}}`, "0"},
		{"tiered with tools", `{"tiered_actual_quota_before_group":1.25,"estimated_quota_before_group":4,
			"web_search_price":10,"web_search_call_count":2,"file_search_price":5,"file_search_call_count":1,
			"image_generation_call_price":0.2,"image_generation_call_count":2,"tool_surcharges":[{"price":4,"count":3}]}`, "1.487"},
		{"standalone search", `{"group_ratio":0,"web_search_price":10,"web_search_call_count":1}`, "0.01"},
		{"legacy ratio", `{"group_ratio":0.25,"traffic_fee":{"quota":0.1}}`, "3.6"},
		{"no pricing", `{}`, "0"},
		{"invalid snapshot", `{`, "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := Log{PromptTokens: 1000000, CacheTokens: 200000, CompletionTokens: 100000, Quota: money.Dollar, Other: tc.other}
			require.Equal(t, tc.want, log.openAIStandardCost().String())
		})
	}
}

func TestOpenAIWindowsAcrossPriceSnapshotUpgrade(t *testing.T) {
	truncateTables(t)
	legacy := LocalOpenAIWindow(7, "week")
	legacy.FiveHourKey = LocalOpenAIFiveHourKey(7, "short")
	current := *legacy
	current.StandardCost = common.GetPointer(2 * money.Dollar)
	free := *legacy
	free.StandardCost = common.GetPointer(money.USD(0))
	require.NoError(t, LOG_DB.Create(&[]Log{
		{Type: LogTypeConsume, UpstreamWindow: legacy, PromptTokens: 1000000, Other: `{"group_ratio":0,"token_prices":{"input":3,"output":5}}`},
		{Type: LogTypeConsume, UpstreamWindow: &current, CompletionTokens: 45, Quota: money.Dollar / 2},
		{Type: LogTypeConsume, UpstreamWindow: &free, PromptTokens: 5, Other: `{"model_price":99}`},
		{Type: LogTypeConsume, UpstreamWindow: LocalOpenAIWindow(7, "week"), PromptTokens: 12, Other: `{"model_price":0.5}`},
		{Type: LogTypeError, UpstreamWindow: &current, CompletionTokens: 10},
		{Type: LogTypeConsume, UpstreamWindow: LocalOpenAIWindow(8, "week"), PromptTokens: 50},
	}).Error)
	rows, err := SumOpenAIWindowKeys(t.Context(), []string{legacy.FiveHourKey}, []string{legacy.WindowKey})
	require.NoError(t, err)
	require.Equal(t, OpenAIWindowTotals{Requests: 3, Tokens: 1000050, StandardCost: 5 * money.Dollar}, rows[legacy.FiveHourKey])
	require.Equal(t, OpenAIWindowTotals{Requests: 4, Tokens: 1000062, StandardCost: 11 * money.Dollar / 2}, rows[legacy.WindowKey])
}
