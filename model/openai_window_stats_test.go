package model

import (
	"encoding/base64"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/stretchr/testify/require"
)

const contextPriceExpr = `len <= 272000 ? tier("standard", p * 8 + c * 40 + cr * 0.4) : tier("long_context", p * 16 + c * 60 + cr * 0.8)`

func TestOpenAIContextSurcharge(t *testing.T) {
	for _, tc := range []struct {
		name, tier, expr, want string
	}{
		{"nonuniform rates with fast service", "long_context", contextPriceExpr, "0.584"},
		{"normal tier", "standard", contextPriceExpr, "0"},
		{"no snapshot", "long_context", "", "0"},
		{"invalid expression", "long_context", "bad(", "0"},
		{"unrelated tier", "long_context", `len <= 272000 ? tier("promo", p * 2) : tier("long_context", p * 16 + c * 60 + cr * 0.8)`, "0"},
		{"inconsistent price", "long_context", `len <= 272000 ? tier("standard", p * 2) : tier("long_context", p * 10)`, "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := common.Marshal(map[string]any{
				"matched_tier": tc.tier, "expr_b64": base64.StdEncoding.EncodeToString([]byte(tc.expr)),
				"tiered_actual_quota_before_group": 1.208, "service_tier_multiplier": 2,
				"group_ratio": 0, "cache_tokens": 280000, "web_search_price": 10, "web_search_call_count": 1,
			})
			require.NoError(t, err)
			log := Log{PromptTokens: 300000, CompletionTokens: 1000, Other: string(data)}
			cost, surcharge := log.openAIWindowCosts()
			require.Equal(t, "1.218", cost.String())
			require.Equal(t, tc.want, surcharge.String())
		})
	}
}

func TestOpenAIContextSurchargeAcrossLogVersions(t *testing.T) {
	truncateTables(t)
	legacy := LocalOpenAIWindow(7, "week")
	legacy.FiveHourKey = LocalOpenAIFiveHourKey(7, "short")
	old := *legacy
	old.StandardCost = common.GetPointer(money.Dollar * 604 / 1000)
	current := old
	current.ContextSurcharge = common.GetPointer(money.Dollar * 292 / 1000)
	data, err := common.Marshal(map[string]any{
		"matched_tier": "long_context", "expr_b64": base64.StdEncoding.EncodeToString([]byte(contextPriceExpr)),
		"tiered_actual_quota_before_group": 0.604, "group_ratio": 0.1,
	})
	require.NoError(t, err)
	for _, ref := range []*UpstreamWindow{legacy, &old, &current} {
		log := Log{Type: LogTypeConsume, UpstreamWindow: ref, PromptTokens: 300000, CompletionTokens: 1000, CacheTokens: 280000, Other: string(data)}
		require.NoError(t, LOG_DB.Create(&log).Error)
	}
	other := *LocalOpenAIWindow(8, "other")
	require.NoError(t, LOG_DB.Create(&Log{Type: LogTypeConsume, UpstreamWindow: &other, PromptTokens: 300000, CompletionTokens: 1000, CacheTokens: 280000, Other: string(data)}).Error)
	rows, err := SumOpenAIWindowKeys(t.Context(), []string{legacy.FiveHourKey}, []string{legacy.WindowKey})
	require.NoError(t, err)
	for _, key := range []string{legacy.FiveHourKey, legacy.WindowKey} {
		row := rows[key]
		require.EqualValues(t, 3, row.Requests)
		require.EqualValues(t, 903000, row.Tokens)
		require.Equal(t, "1.812", row.StandardCost.String())
		require.Equal(t, "0.936", (row.StandardCost - row.ContextSurcharge).String())
	}
	var count int64
	require.NoError(t, LOG_DB.Model(&Log{}).Where("upstream_context_surcharge IS NOT NULL").Count(&count).Error)
	require.EqualValues(t, 1, count)
}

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
			cost, surcharge := log.openAIWindowCosts()
			require.Equal(t, tc.want, cost.String())
			require.Zero(t, surcharge)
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
