package model

import (
	"context"
	"slices"

	"github.com/QuantumNous/new-api/pkg/money"
)

// OpenAIWindowTotals measures account usage independently of the user's bill.
type OpenAIWindowTotals struct {
	Requests         int64
	Tokens           int64
	StandardCost     money.USD
	ContextSurcharge money.USD
}

func SumOpenAIWindowKeys(ctx context.Context, fiveHour, sevenDay []string) (map[string]OpenAIWindowTotals, error) {
	if LOG_DB == nil {
		return nil, nil
	}
	totals := make(map[string]OpenAIWindowTotals, len(fiveHour)+len(sevenDay))
	if err := sumOpenAIWindows(ctx, "upstream_window_key", sevenDay, totals); err != nil {
		return nil, err
	}
	// Keep weekly results available if the short-window query fails.
	err := sumOpenAIWindows(ctx, "upstream_five_hour_key", fiveHour, totals)
	return totals, err
}

func sumOpenAIWindows(ctx context.Context, column string, keys []string, totals map[string]OpenAIWindowTotals) error {
	for batch := range slices.Chunk(keys, 500) {
		var rows []struct {
			OpenAIWindowTotals
			WindowKey string
			Priced    int64
			Checked   int64
		}
		err := windowConsumption(ctx, "").Where(column+" IN ?", batch).
			Select(column + ` AS window_key, COUNT(*) AS requests,
				COALESCE(SUM(prompt_tokens), 0) + COALESCE(SUM(completion_tokens), 0) AS tokens,
				COUNT(upstream_standard_cost) AS priced, SUM(upstream_standard_cost) AS standard_cost,
				COUNT(upstream_context_surcharge) AS checked, SUM(upstream_context_surcharge) AS context_surcharge`).
			Group(column).Scan(&rows).Error
		if err != nil {
			return err
		}
		var legacy []string
		for _, row := range rows {
			if row.Priced < row.Requests || row.Checked < row.Requests {
				legacy = append(legacy, row.WindowKey)
			}
		}
		costs, err := legacyOpenAICosts(ctx, column, legacy)
		if err != nil {
			return err
		}
		for _, row := range rows {
			row.StandardCost += costs[row.WindowKey].StandardCost
			row.ContextSurcharge += costs[row.WindowKey].ContextSurcharge
			totals[row.WindowKey] = row.OpenAIWindowTotals
		}
	}
	return nil
}

// Only in-flight windows from before the upgrade need their log snapshots.
// Stream those rows to avoid holding a week's worth of log metadata in memory.
func legacyOpenAICosts(ctx context.Context, column string, keys []string) (map[string]OpenAIWindowTotals, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	// Logs from the previous version already have a 1x cost. Only read
	// their snapshots for possible long-context matches, without rewriting them.
	rows, err := windowConsumption(ctx, "").Where(column+" IN ?", keys).
		Where("upstream_standard_cost IS NULL OR (upstream_context_surcharge IS NULL AND other LIKE ?)", "%long_context%").
		Select(column + `, COALESCE(prompt_tokens, 0), COALESCE(completion_tokens, 0),
			COALESCE(cache_tokens, 0), COALESCE(cache_creation_tokens, 0), quota, COALESCE(other, ''),
			upstream_standard_cost, upstream_context_surcharge`).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	costs := make(map[string]OpenAIWindowTotals, len(keys))
	for rows.Next() {
		var key string
		var log Log
		var stored, checked *money.USD
		if err := rows.Scan(&key, &log.PromptTokens, &log.CompletionTokens, &log.CacheTokens, &log.CacheCreationTokens, &log.Quota, &log.Other, &stored, &checked); err != nil {
			return nil, err
		}
		cost, surcharge := log.openAIWindowCosts()
		missing := costs[key]
		if stored == nil {
			missing.StandardCost += cost
		}
		if checked == nil && (stored == nil || *stored == cost) {
			missing.ContextSurcharge += surcharge
		}
		costs[key] = missing
	}
	return costs, rows.Err()
}
